// Package nativeapp runs store apps natively, each in its own sandbox: the program and its
// own runtime under /srv/apps/<id>/app (nothing installed into the system), its data next to
// it, a system user of its own, and a systemd service that may write only its own folders
// and the folders the person granted it. Folders keep their real paths: a media library at
// /data/影片 is /data/影片 inside too.
package nativeapp

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/sysexec"
)

// Root holds every app: /srv/apps/<id>/{app,data,config,cache,logs}
var Root = "/srv/apps"

// Folders every app gets; app/ is the program (root-owned, replaced on upgrade)
var Folders = []string{"data", "config", "cache", "logs"}

// Source: one official download, pinned by its SHA-256. Registry layers are addressed by
// their digest, so the image is not needed (nor Docker).
type Source struct {
	URL      string   `json:"url,omitempty"`      // an https download
	Registry string   `json:"registry,omitempty"` // or an OCI registry layer: registry-1.docker.io
	Repo     string   `json:"repo,omitempty"`     // vaultwarden/server
	SHA256   string   `json:"sha256"`             // of the download (the layer digest)
	Format   string   `json:"format"`             // tar.gz | tar.xz | tar | file
	Paths    []string `json:"paths,omitempty"`    // members to keep ("" = all); a trailing / keeps a folder
	Strip    int      `json:"strip,omitempty"`    // leading path parts to drop
	As       string   `json:"as,omitempty"`       // format file: the name under app/
}

// Grant: a folder outside the app the person allowed it to use
type Grant struct {
	Path  string `json:"path"`
	Write bool   `json:"write"`
}

// File: a configuration file the app needs (written once, or every time with Replace); Patch
// rewrites parts of it on every change (the port lives there for some apps)
type File struct {
	Path    string  `json:"path"` // absolute, inside the app's own folder
	Content string  `json:"content"`
	Replace bool    `json:"replace,omitempty"`
	Patch   []Patch `json:"patch,omitempty"`
}

type Patch struct {
	Regex string `json:"regex"`
	With  string `json:"with"`
}

// Spec: what the panel sends to install or change an app (templates already filled in)
type Spec struct {
	ID       string            `json:"id"`
	Version  string            `json:"version"`
	Sources  []Source          `json:"sources,omitempty"` // empty: keep the installed program (a settings change)
	Exec     string            `json:"exec"`              // relative to app/
	Args     []string          `json:"args,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	Secrets  map[string]string `json:"secrets,omitempty"` // env too, but in a root-only file, not in the unit
	Port     int               `json:"port"`
	LAN      bool              `json:"lan,omitempty"`    // may listen beyond 127.0.0.1 (device discovery)
	Grants   []Grant           `json:"grants,omitempty"` // folders outside its own
	MemoryMB int               `json:"memory_mb,omitempty"`
	Health   string            `json:"health,omitempty"` // a path answered on 127.0.0.1:port once it is up
	Files    []File            `json:"files,omitempty"`
	Packages struct {
		DNF []string `json:"dnf,omitempty"`
		APT []string `json:"apt,omitempty"`
	} `json:"packages"` // system libraries it needs (compatibility libraries only)
}

// Status of one installed app
type Status struct {
	ID       string `json:"id"`
	Version  string `json:"version"`
	Active   string `json:"active"` // active | inactive | failed | activating
	MemBytes int64  `json:"mem_bytes"`
	Previous string `json:"previous,omitempty"` // a version it can go back to
	DataSize int64  `json:"data_size"`
}

var idRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,30}$`)
var envKeyRe = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,63}$`)

func Unit(id string) string     { return "berth-native-" + id + ".service" }
func User(id string) string     { return "app-" + id }
func Dir(id string) string      { return filepath.Join(Root, id) }
func unitPath(id string) string { return "/etc/systemd/system/" + Unit(id) }

func (s Spec) validate() error {
	if !idRe.MatchString(s.ID) {
		return errors.New("bad app id")
	}
	if s.Port < 1 || s.Port > 65535 {
		return errors.New("bad port")
	}
	if s.Exec == "" || strings.Contains(s.Exec, "..") || filepath.IsAbs(s.Exec) {
		return errors.New("bad exec")
	}
	for k, v := range s.Secrets {
		if !envKeyRe.MatchString(k) || strings.ContainsAny(v, "\n\r") {
			return fmt.Errorf("bad secret %s", k)
		}
	}
	for k, v := range s.Env {
		if !envKeyRe.MatchString(k) || strings.ContainsAny(v, "\n\r\"\\") {
			return fmt.Errorf("bad environment variable %s", k)
		}
	}
	for _, a := range s.Args {
		if strings.ContainsAny(a, "\n\r\"\\") {
			return errors.New("bad argument")
		}
	}
	for _, g := range s.Grants {
		if err := checkGrant(g.Path); err != nil {
			return err
		}
	}
	for _, src := range s.Sources {
		if len(src.SHA256) != 64 {
			return errors.New("every download needs its SHA-256")
		}
		if src.URL == "" && (src.Registry == "" || src.Repo == "") {
			return errors.New("a download needs a URL or a registry layer")
		}
		if src.URL != "" && !strings.HasPrefix(src.URL, "https://") {
			return errors.New("downloads must use https")
		}
	}
	return nil
}

// checkGrant: an existing folder, not the system's own nor another app's
func checkGrant(p string) error {
	if !filepath.IsAbs(p) || filepath.Clean(p) != p {
		return errors.New("a folder must be an absolute path: " + p)
	}
	for _, bad := range []string{"/", "/srv", "/var", "/home", "/mnt", "/media", "/opt"} {
		if p == bad {
			return errors.New("too broad a folder to give an app: " + p)
		}
	}
	for _, sys := range []string{"/etc", "/usr", "/boot", "/bin", "/sbin", "/lib", "/lib64", "/proc", "/sys", "/dev", "/run", "/root", "/tmp",
		"/var/lib", "/var/log", "/var/cache", "/var/spool", "/var/run", "/var/tmp", Root} {
		if p == sys || strings.HasPrefix(p, sys+"/") {
			return errors.New("not a folder an app may be given: " + p)
		}
	}
	if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
		return errors.New("no such folder: " + p)
	}
	return nil
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	n, a := sysexec.Scoped(name, args...)
	out, err := exec.CommandContext(ctx, n, a...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func has(bin string) bool { _, err := exec.LookPath(bin); return err == nil }

// Install puts the program in place (when Sources are given), writes the service and starts
// it; a failed start brings the previous program back.
func Install(ctx context.Context, s Spec, log func(string)) error {
	if err := s.validate(); err != nil {
		return err
	}
	dir := Dir(s.ID)
	if err := ensurePackages(ctx, s, log); err != nil {
		return err
	}
	if err := ensureUser(ctx, s.ID, log); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, f := range Folders {
		p := filepath.Join(dir, f)
		os.MkdirAll(p, 0o750)
		run(ctx, "chown", "-R", User(s.ID)+":"+User(s.ID), p)
	}
	swapped := false
	if len(s.Sources) > 0 {
		staging := filepath.Join(dir, "app.new")
		os.RemoveAll(staging)
		os.MkdirAll(staging, 0o755)
		for i, src := range s.Sources {
			log(fmt.Sprintf("::step %d download", i))
			if err := fetch(ctx, src, staging, log); err != nil {
				os.RemoveAll(staging)
				return err
			}
		}
		if _, err := os.Stat(filepath.Join(staging, s.Exec)); err != nil {
			os.RemoveAll(staging)
			return errors.New("the download has no " + s.Exec)
		}
		run(ctx, "chown", "-R", "root:root", staging)
		run(ctx, "chmod", "-R", "go-w", staging)
		os.WriteFile(filepath.Join(staging, ".version"), []byte(s.Version), 0o644)
		// app → app.prev, app.new → app (the previous one stays for going back)
		os.RemoveAll(filepath.Join(dir, "app.prev"))
		if _, err := os.Stat(filepath.Join(dir, "app")); err == nil {
			os.Rename(filepath.Join(dir, "app"), filepath.Join(dir, "app.prev"))
			swapped = true
		}
		if err := os.Rename(staging, filepath.Join(dir, "app")); err != nil {
			return err
		}
		label(ctx, dir)
	} else if _, err := os.Stat(filepath.Join(dir, "app", s.Exec)); err != nil {
		return errors.New("the app is not installed")
	}
	if err := applyGrants(ctx, s.ID, s.Grants, log); err != nil {
		return err
	}
	if err := writeFiles(ctx, s); err != nil {
		return err
	}
	log("::step 8 service")
	var sec strings.Builder
	for k, v := range s.Secrets {
		fmt.Fprintf(&sec, "%s=%s\n", k, v)
	}
	if err := os.WriteFile(secretsPath(s.ID), []byte(sec.String()), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(unitPath(s.ID), []byte(s.unit()), 0o644); err != nil {
		return err
	}
	keep := s
	keep.Secrets = nil
	os.WriteFile(filepath.Join(dir, ".spec.json"), mustJSON(keep), 0o600)
	run(ctx, "systemctl", "daemon-reload")
	run(ctx, "systemctl", "enable", Unit(s.ID))
	if out, err := run(ctx, "systemctl", "restart", Unit(s.ID)); err != nil {
		log(out)
	}
	log("::step 9 health")
	if err := waitHealthy(ctx, s, log); err != nil {
		if swapped {
			log("did not start: going back to the previous version")
			os.RemoveAll(filepath.Join(dir, "app.failed"))
			os.Rename(filepath.Join(dir, "app"), filepath.Join(dir, "app.failed"))
			os.Rename(filepath.Join(dir, "app.prev"), filepath.Join(dir, "app"))
			run(ctx, "systemctl", "restart", Unit(s.ID))
		}
		return err
	}
	return nil
}

func secretsPath(id string) string { return filepath.Join(Dir(id), ".secrets.env") }

func mustJSON(v any) []byte { b, _ := json.MarshalIndent(v, "", " "); return b }

// ensureUser: a system user of the app's own, without a login
func ensureUser(ctx context.Context, id string, log func(string)) error {
	if _, err := run(ctx, "id", "-u", User(id)); err == nil {
		return nil
	}
	log("useradd --system " + User(id))
	if out, err := run(ctx, "useradd", "--system", "--no-create-home", "--home-dir", Dir(id), "--shell", "/sbin/nologin", "--user-group", User(id)); err != nil {
		return errors.New("useradd: " + out)
	}
	return nil
}

// label: SELinux lets systemd start programs under /srv/apps/*/app (they would be var_t)
func label(ctx context.Context, dir string) {
	if _, err := os.Stat("/sys/fs/selinux/enforce"); err != nil || !has("semanage") {
		return
	}
	pat := Root + "/[^/]+/app(/.*)?"
	if out, _ := run(ctx, "semanage", "fcontext", "-l", "-C"); !strings.Contains(out, pat) {
		run(ctx, "semanage", "fcontext", "-a", "-t", "bin_t", pat)
	}
	run(ctx, "restorecon", "-R", filepath.Join(dir, "app"))
}

// applyGrants: ACLs for the granted folders (their owner stays), and withdrawn ones removed
func applyGrants(ctx context.Context, id string, grants []Grant, log func(string)) error {
	prev := readGrants(id)
	want := map[string]bool{}
	for _, g := range grants {
		want[g.Path] = true
		perm := "rX"
		if g.Write {
			perm = "rwX"
		}
		log("setfacl " + perm + " " + g.Path)
		if out, err := run(ctx, "setfacl", "-R", "-m", "u:"+User(id)+":"+perm, g.Path); err != nil {
			return errors.New("setfacl: " + out)
		}
		run(ctx, "setfacl", "-R", "-d", "-m", "u:"+User(id)+":"+perm, g.Path) // new files too
		// the way down to it
		for p := filepath.Dir(g.Path); p != "/" && p != "."; p = filepath.Dir(p) {
			run(ctx, "setfacl", "-m", "u:"+User(id)+":x", p)
		}
	}
	for _, g := range prev {
		if !want[g.Path] {
			log("setfacl -x " + g.Path)
			run(ctx, "setfacl", "-R", "-x", "u:"+User(id), g.Path)
			run(ctx, "setfacl", "-R", "-d", "-x", "u:"+User(id), g.Path)
		}
	}
	return nil
}

func readGrants(id string) []Grant {
	var s Spec
	b, err := os.ReadFile(filepath.Join(Dir(id), ".spec.json"))
	if err == nil {
		json.Unmarshal(b, &s)
	}
	return s.Grants
}

// unit: the sandbox. Read-only system, no home folders, no new privileges, its own /tmp,
// only its own folders and the granted ones writable, only its own port to listen on.
func (s Spec) unit() string {
	dir := Dir(s.ID)
	var b strings.Builder
	fmt.Fprintf(&b, "# Managed by Berth (应用商店 → %s). Edits here show up as an external change.\n[Unit]\nDescription=Berth app %s %s\nAfter=network-online.target\nWants=network-online.target\n\n[Service]\n", s.ID, s.ID, s.Version)
	fmt.Fprintf(&b, "User=%s\nGroup=%s\nWorkingDirectory=%s\n", User(s.ID), User(s.ID), dir)
	keys := make([]string, 0, len(s.Env))
	for k := range s.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "Environment=\"%s=%s\"\n", k, s.Env[k])
	}
	cmd := strconv.Quote(filepath.Join(dir, "app", s.Exec))
	for _, a := range s.Args {
		cmd += " " + strconv.Quote(a)
	}
	fmt.Fprintf(&b, "EnvironmentFile=-%s\n", secretsPath(s.ID))
	fmt.Fprintf(&b, "ExecStart=%s\nRestart=on-failure\nRestartSec=3\n", cmd)
	b.WriteString("UMask=0027\nNoNewPrivileges=yes\nProtectSystem=strict\nProtectHome=tmpfs\nPrivateTmp=yes\nPrivateDevices=yes\n" +
		"ProtectKernelTunables=yes\nProtectKernelModules=yes\nProtectKernelLogs=yes\nProtectControlGroups=yes\nProtectClock=yes\nProtectHostname=yes\n" +
		"RestrictSUIDSGID=yes\nRestrictRealtime=yes\nRestrictNamespaces=yes\nLockPersonality=yes\nSystemCallArchitectures=native\n" +
		"CapabilityBoundingSet=\nAmbientCapabilities=\nRestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK\n")
	for _, f := range Folders {
		fmt.Fprintf(&b, "ReadWritePaths=%s\n", filepath.Join(dir, f))
	}
	for _, g := range s.Grants {
		if g.Write {
			fmt.Fprintf(&b, "BindPaths=%s\n", g.Path)
		} else {
			fmt.Fprintf(&b, "BindReadOnlyPaths=%s\n", g.Path)
		}
	}
	if !s.LAN {
		fmt.Fprintf(&b, "SocketBindAllow=tcp:%d\nSocketBindDeny=any\n", s.Port)
	}
	if s.MemoryMB > 0 {
		fmt.Fprintf(&b, "MemoryMax=%dM\n", s.MemoryMB)
	}
	b.WriteString("\n[Install]\nWantedBy=multi-user.target\n")
	return b.String()
}

func waitHealthy(ctx context.Context, s Spec, log func(string)) error {
	url := "http://127.0.0.1:" + strconv.Itoa(s.Port) + s.Health
	hc := &http.Client{Timeout: 3 * time.Second}
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if out, _ := run(ctx, "systemctl", "is-active", Unit(s.ID)); out == "failed" {
			break
		}
		if resp, err := hc.Get(url); err == nil {
			resp.Body.Close()
			if resp.StatusCode < 500 {
				log("answers on " + url)
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	out, _ := run(ctx, "journalctl", "-u", Unit(s.ID), "-n", "15", "--no-pager", "-o", "cat")
	for _, l := range strings.Split(out, "\n") {
		log(l)
	}
	return errors.New("the app did not start (see the log above)")
}

// Remove stops and removes the app. keepData leaves data/ and config/ where they are.
func Remove(ctx context.Context, id string, keepData bool, log func(string)) error {
	if !idRe.MatchString(id) {
		return errors.New("bad app id")
	}
	dir := Dir(id)
	run(ctx, "systemctl", "disable", "--now", Unit(id))
	os.Remove(unitPath(id))
	run(ctx, "systemctl", "daemon-reload")
	applyGrants(ctx, id, nil, log) // withdraw every grant (the folders themselves stay)
	for _, p := range []string{"app", "app.prev", "app.new", "app.failed", "cache", "logs"} {
		os.RemoveAll(filepath.Join(dir, p))
	}
	if keepData {
		log("kept: " + filepath.Join(dir, "data") + ", " + filepath.Join(dir, "config"))
		return nil
	}
	os.RemoveAll(dir)
	run(ctx, "userdel", User(id))
	return nil
}

// Rollback brings the previous program back
func Rollback(ctx context.Context, id string, log func(string)) error {
	dir := Dir(id)
	if _, err := os.Stat(filepath.Join(dir, "app.prev")); err != nil {
		return errors.New("no previous version")
	}
	os.RemoveAll(filepath.Join(dir, "app.failed"))
	os.Rename(filepath.Join(dir, "app"), filepath.Join(dir, "app.failed"))
	if err := os.Rename(filepath.Join(dir, "app.prev"), filepath.Join(dir, "app")); err != nil {
		return err
	}
	os.Rename(filepath.Join(dir, "app.failed"), filepath.Join(dir, "app.prev"))
	_, err := run(ctx, "systemctl", "restart", Unit(id))
	return err
}

// List: the apps installed here
func List(ctx context.Context) []Status {
	out := []Status{}
	ents, _ := os.ReadDir(Root)
	for _, e := range ents {
		if !e.IsDir() || !idRe.MatchString(e.Name()) {
			continue
		}
		id := e.Name()
		if _, err := os.Stat(unitPath(id)); err != nil {
			continue
		}
		st := Status{ID: id}
		if b, err := os.ReadFile(filepath.Join(Dir(id), "app", ".version")); err == nil {
			st.Version = strings.TrimSpace(string(b))
		}
		if b, err := os.ReadFile(filepath.Join(Dir(id), "app.prev", ".version")); err == nil {
			st.Previous = strings.TrimSpace(string(b))
		}
		st.Active, _ = run(ctx, "systemctl", "is-active", Unit(id))
		if v, _ := run(ctx, "systemctl", "show", "-p", "MemoryCurrent", "--value", Unit(id)); v != "" {
			st.MemBytes, _ = strconv.ParseInt(v, 10, 64)
		}
		st.DataSize = duSize(filepath.Join(Dir(id), "data"))
		out = append(out, st)
	}
	return out
}

func duSize(p string) int64 {
	var n int64
	filepath.Walk(p, func(_ string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			n += fi.Size()
		}
		return nil
	})
	return n
}

// ---- downloads ----

func fetch(ctx context.Context, src Source, into string, log func(string)) error {
	url := src.URL
	if url == "" {
		url = "https://" + src.Registry + "/v2/" + src.Repo + "/blobs/sha256:" + src.SHA256
	}
	log("download " + url)
	tmp, err := os.CreateTemp(sysexec.DiskTemp(), "berth-app-*") // on disk, not in /tmp: see sysexec.DiskTemp
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := download(ctx, url, src, tmp); err != nil {
		return err
	}
	tmp.Seek(0, 0)
	h := sha256.New()
	if _, err := io.Copy(h, tmp); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != src.SHA256 {
		return fmt.Errorf("checksum mismatch: got %s, want %s", got, src.SHA256)
	}
	log("sha256 ok")
	tmp.Seek(0, 0)
	switch src.Format {
	case "file":
		name := src.As
		if name == "" || strings.Contains(name, "/") {
			return errors.New("a file download needs a name")
		}
		f, err := os.OpenFile(filepath.Join(into, name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(f, tmp)
		return err
	case "tar.gz":
		zr, err := gzip.NewReader(tmp)
		if err != nil {
			return err
		}
		return untar(zr, src, into)
	case "tar":
		return untar(tmp, src, into)
	case "tar.xz":
		cmd := exec.CommandContext(ctx, "xz", "-dc")
		cmd.Stdin = tmp
		out, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		if err := cmd.Start(); err != nil {
			return errors.New("xz is needed to unpack this download")
		}
		if err := untar(out, src, into); err != nil {
			cmd.Process.Kill()
			cmd.Wait()
			return err
		}
		return cmd.Wait()
	}
	return errors.New("unknown format " + src.Format)
}

// download: plain https, or a registry blob (anonymous pull token when the registry asks)
func download(ctx context.Context, url string, src Source, w io.Writer) error {
	hc := &http.Client{Timeout: 30 * time.Minute}
	get := func(token string) (*http.Response, error) {
		req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
		req.Header.Set("User-Agent", "berth-agent")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		return hc.Do(req)
	}
	resp, err := get("")
	if err != nil {
		return err
	}
	if resp.StatusCode == 401 && src.Registry != "" {
		resp.Body.Close()
		tok, err := registryToken(ctx, resp.Header.Get("Www-Authenticate"), src.Repo)
		if err != nil {
			return err
		}
		if resp, err = get(tok); err != nil {
			return err
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download: HTTP %d", resp.StatusCode)
	}
	_, err = io.Copy(w, resp.Body)
	return err
}

var authParam = regexp.MustCompile(`(\w+)="([^"]*)"`)

func registryToken(ctx context.Context, challenge, repo string) (string, error) {
	p := map[string]string{}
	for _, m := range authParam.FindAllStringSubmatch(challenge, -1) {
		p[m[1]] = m[2]
	}
	if !strings.HasPrefix(p["realm"], "https://") {
		return "", errors.New("the registry asks for an unknown sign-in")
	}
	u := p["realm"] + "?service=" + p["service"] + "&scope=repository:" + repo + ":pull"
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var t struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	json.NewDecoder(resp.Body).Decode(&t)
	if t.Token == "" {
		t.Token = t.AccessToken
	}
	if t.Token == "" {
		return "", errors.New("no registry token")
	}
	return t.Token, nil
}

func untar(r io.Reader, src Source, into string) error {
	tr := tar.NewReader(r)
	n := 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(filepath.ToSlash(h.Name), "./")
		parts := strings.Split(name, "/")
		if src.Strip > 0 {
			if len(parts) <= src.Strip {
				continue
			}
			parts = parts[src.Strip:]
		}
		name = strings.Join(parts, "/")
		if name == "" || !wanted(name, src.Paths) {
			continue
		}
		dst := filepath.Join(into, name)
		if !strings.HasPrefix(dst, filepath.Clean(into)+string(os.PathSeparator)) {
			return errors.New("bad path in archive: " + h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			os.MkdirAll(dst, 0o755)
		case tar.TypeReg:
			os.MkdirAll(filepath.Dir(dst), 0o755)
			f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(h.Mode)&0o755|0o644)
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return err
			}
			f.Close()
			n++
		case tar.TypeSymlink:
			if filepath.IsAbs(h.Linkname) || strings.Contains(h.Linkname, "..") {
				continue // nothing pointing out of the app
			}
			os.MkdirAll(filepath.Dir(dst), 0o755)
			os.Symlink(h.Linkname, dst)
		}
	}
	if n == 0 {
		return errors.New("nothing to unpack from the download")
	}
	return nil
}

func wanted(name string, paths []string) bool {
	if len(paths) == 0 {
		return true
	}
	for _, p := range paths {
		if name == strings.TrimSuffix(p, "/") || (strings.HasSuffix(p, "/") && strings.HasPrefix(name, p)) {
			return true
		}
	}
	return false
}

// writeFiles: the app's configuration files, inside its own folder, owned by it
func writeFiles(ctx context.Context, s Spec) error {
	dir := Dir(s.ID) + "/"
	for _, f := range s.Files {
		p := filepath.Clean(f.Path)
		if !strings.HasPrefix(p, dir) || strings.HasPrefix(p, dir+"app/") {
			return errors.New("a file outside the app's folder: " + f.Path)
		}
		b, err := os.ReadFile(p)
		if err != nil || f.Replace {
			b = []byte(f.Content)
		}
		for _, pt := range f.Patch {
			re, err := regexp.Compile(pt.Regex)
			if err != nil {
				return err
			}
			b = re.ReplaceAll(b, []byte(pt.With))
		}
		os.MkdirAll(filepath.Dir(p), 0o750)
		if err := os.WriteFile(p, b, 0o640); err != nil {
			return err
		}
		run(ctx, "chown", User(s.ID)+":"+User(s.ID), p, filepath.Dir(p))
	}
	return nil
}

var pkgRe = regexp.MustCompile(`^[a-z0-9][a-z0-9+._-]{0,60}$`)

// ensurePackages: the system libraries the app declared (e.g. OpenSSL 3 for .NET on a system
// that moved to OpenSSL 4), from the system's own repositories, installed only when missing
func ensurePackages(ctx context.Context, s Spec, log func(string)) error {
	var missing []string
	switch {
	case has("dnf"):
		for _, p := range s.Packages.DNF {
			if !pkgRe.MatchString(p) {
				return errors.New("bad package name " + p)
			}
			if _, err := run(ctx, "rpm", "-q", p); err != nil {
				missing = append(missing, p)
			}
		}
		if len(missing) > 0 {
			log("dnf install " + strings.Join(missing, " "))
			if out, err := run(ctx, "dnf", append([]string{"-y", "-q", "install"}, missing...)...); err != nil {
				return errors.New(out)
			}
		}
	case has("apt-get"):
		for _, p := range s.Packages.APT {
			if !pkgRe.MatchString(p) {
				return errors.New("bad package name " + p)
			}
			if _, err := run(ctx, "dpkg", "-s", p); err != nil {
				missing = append(missing, p)
			}
		}
		if len(missing) > 0 {
			log("apt-get install " + strings.Join(missing, " "))
			if out, err := run(ctx, "sh", "-c", "DEBIAN_FRONTEND=noninteractive apt-get install -y -q "+strings.Join(missing, " ")); err != nil {
				return errors.New(out)
			}
		}
	}
	return nil
}
