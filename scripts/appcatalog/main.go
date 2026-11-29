// appcatalog builds Berth's signed app update catalog.
//
// For every built-in store app whose downloads say where newer official versions come from
// (`track:` in internal/nativeapp/apps/*.yaml), it finds the newest official release,
// downloads its files, works out their SHA-256 (comparing with the project's own checksum
// file when there is one) and checks that the program is in them, then writes catalog.json
// and its signature. The real test is the agent's installer: it starts the new version
// beside the old one and puts the old one back if the health check fails. With -publish it uploads both
// to the public repository's `app-catalog` release, where every Berth looks every few hours.
//
//	go run ./scripts/appcatalog -key ~/.config/berth/catalog-signing.seed -out dist-catalog
//	BERTH_CATALOG_SEED=… GITHUB_TOKEN=… go run ./scripts/appcatalog -publish
//
// The serial number only grows; the catalog is only republished when something changed.
package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/nativeapp"
	"github.com/wangsirco/berth/internal/trust"
)

const (
	repo       = "wangsirco/berth"
	releaseTag = "app-catalog"
)

// Catalog is what Berth panels fetch (see internal/panel/appcatalog.go).
type Catalog struct {
	Serial    int64                         `json:"serial"`
	Generated int64                         `json:"generated"`
	Apps      map[string]nativeapp.Override `json:"apps"`
}

var client = &http.Client{Timeout: 10 * time.Minute}

func main() {
	keyFile := flag.String("key", "", "catalog signing key file (or BERTH_CATALOG_SEED)")
	out := flag.String("out", "dist-catalog", "where to write catalog.json and catalog.json.sig")
	publish := flag.Bool("publish", false, "upload to the app-catalog release (needs GITHUB_TOKEN)")
	only := flag.String("only", "", "only this app")
	show := flag.Bool("show", false, "print what each app resolves to (checking the tracking)")
	flag.Parse()
	seed := os.Getenv("BERTH_CATALOG_SEED")
	if *keyFile != "" {
		b, err := os.ReadFile(*keyFile)
		if err != nil {
			log.Fatal(err)
		}
		seed = string(b)
	}
	if seed == "" {
		log.Fatal("no signing key: -key FILE or BERTH_CATALOG_SEED")
	}
	// check the key on every run, not only when there is something new to sign
	if _, pub, err := trust.Sign([]byte("check"), seed); err != nil || pub != trust.OfficialCatalogKey {
		log.Fatal("the signing key is not the Berth catalog key")
	}
	log.Print("catalog key OK (" + trust.Fingerprint(trust.OfficialCatalogKey) + ")")
	ctx := context.Background()
	prev, err := published(ctx)
	if err != nil {
		log.Printf("no published catalog yet (%v): starting at serial 1", err)
		prev = &Catalog{Apps: map[string]nativeapp.Override{}}
	}
	next := Catalog{Serial: prev.Serial, Apps: map[string]nativeapp.Override{}}
	for k, v := range prev.Apps {
		next.Apps[k] = v
	}
	changed := false
	for _, m := range nativeapp.Catalog() {
		if m.ThirdParty || (*only != "" && m.ID != *only) {
			continue
		}
		if len(m.Sources) == 0 || m.Sources[0].Track == nil {
			continue
		}
		o, err := build(ctx, m)
		if err != nil {
			log.Printf("%s: %v (keeping what was published)", m.ID, err)
			continue
		}
		if *show {
			for i, s := range o.Sources {
				log.Printf("%s %s download %d: %s %s", m.ID, o.Version, i, firstOf(s.URL, s.Repo), s.SHA256)
			}
		}
		cur := m.Version
		if p, ok := prev.Apps[m.ID]; ok && nativeapp.Newer(p.Version, cur) {
			cur = p.Version
		}
		if !nativeapp.Newer(o.Version, cur) {
			log.Printf("%s: %s is the newest (built in or published)", m.ID, cur)
			continue
		}
		log.Printf("%s: %s → %s", m.ID, cur, o.Version)
		next.Apps[m.ID] = *o
		changed = true
	}
	if !changed && prev.Serial > 0 {
		log.Print("nothing new; catalog unchanged")
		return
	}
	next.Serial++
	next.Generated = time.Now().Unix()
	body, _ := json.MarshalIndent(next, "", "  ")
	sig, pub, err := trust.Sign(body, seed)
	if err != nil {
		log.Fatal(err)
	}
	if pub != trust.OfficialCatalogKey {
		log.Fatal("this is not the Berth catalog key")
	}
	os.MkdirAll(*out, 0o755)
	os.WriteFile(filepath.Join(*out, "catalog.json"), body, 0o644)
	os.WriteFile(filepath.Join(*out, "catalog.json.sig"), []byte(sig+"\n"), 0o644)
	log.Printf("catalog serial %d written to %s", next.Serial, *out)
	if *publish {
		if err := upload(ctx, filepath.Join(*out, "catalog.json"), filepath.Join(*out, "catalog.json.sig")); err != nil {
			log.Fatal(err)
		}
		log.Print("published")
	}
}

// published reads (and checks) the catalog that is out there now.
func published(ctx context.Context) (*Catalog, error) {
	base := "https://github.com/" + repo + "/releases/download/" + releaseTag + "/"
	body, err := get(ctx, base+"catalog.json", nil)
	if err != nil {
		return nil, err
	}
	sig, err := get(ctx, base+"catalog.json.sig", nil)
	if err != nil {
		return nil, err
	}
	if !trust.Verify(body, string(sig), trust.OfficialCatalogKey) {
		return nil, errors.New("published catalog has a bad signature")
	}
	var c Catalog
	if err := json.Unmarshal(body, &c); err != nil {
		return nil, err
	}
	if c.Apps == nil {
		c.Apps = map[string]nativeapp.Override{}
	}
	return &c, nil
}

// build finds the newest official release of one app and pins its downloads.
func build(ctx context.Context, m nativeapp.Manifest) (*nativeapp.Override, error) {
	o := &nativeapp.Override{}
	versions := make([]string, len(m.Sources))
	image := map[string]string{} // repo → tag already chosen (several layers of one image)
	for i, s := range m.Sources {
		if s.Track == nil {
			return nil, fmt.Errorf("download %d has no track", i)
		}
		ns := s
		ns.Track = nil
		switch {
		case s.Track.DockerTag != "":
			tag, v, err := newestTag(ctx, s.Registry, s.Repo, s.Track.DockerTag)
			if err != nil {
				return nil, err
			}
			if t, ok := image[s.Repo]; ok {
				tag = t
			}
			image[s.Repo] = tag
			versions[i] = v
			digest, err := layerWith(ctx, s.Registry, s.Repo, tag, s.Paths)
			if err != nil {
				return nil, err
			}
			ns.SHA256 = digest
		case s.Track.GitHub != "":
			v, err := newestRelease(ctx, s.Track.GitHub, s.Track.Tag)
			if err != nil {
				return nil, err
			}
			versions[i] = v
			ns.URL = strings.ReplaceAll(s.Track.URL, "{version}", v)
			sum, err := sha256Of(ctx, ns.URL)
			if err != nil {
				return nil, err
			}
			if s.Track.Sum {
				if b, err := get(ctx, ns.URL+".sha256sum", nil); err == nil {
					if f := strings.Fields(string(b)); len(f) > 0 && !strings.EqualFold(f[0], sum) {
						return nil, fmt.Errorf("%s: checksum %s, the project says %s", ns.URL, sum, f[0])
					}
				}
			}
			ns.SHA256 = sum
		default:
			return nil, fmt.Errorf("download %d: unknown track", i)
		}
		o.Sources = append(o.Sources, ns)
	}
	o.Version = versions[m.Update.VersionFrom]
	o.Origin = strings.ReplaceAll(m.Update.Origin, "{version}", o.Version)
	for i, v := range versions {
		o.Origin = strings.ReplaceAll(o.Origin, "{v"+strconv.Itoa(i)+"}", v)
	}
	if err := smoke(ctx, m, o); err != nil {
		return nil, err
	}
	return o, nil
}

// ---- Docker registry (anonymous pulls) ----

func registryToken(ctx context.Context, registry, repoName string) string {
	if registry != "registry-1.docker.io" {
		return ""
	}
	b, err := get(ctx, "https://auth.docker.io/token?service=registry.docker.io&scope=repository:"+repoName+":pull", nil)
	if err != nil {
		return ""
	}
	var t struct {
		Token string `json:"token"`
	}
	json.Unmarshal(b, &t)
	return t.Token
}

func newestTag(ctx context.Context, registry, repoName, pattern string) (tag, version string, err error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", "", err
	}
	tok := registryToken(ctx, registry, repoName)
	u := "https://" + registry + "/v2/" + repoName + "/tags/list?n=1000"
	for u != "" {
		req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := client.Do(req)
		if err != nil {
			return "", "", err
		}
		var l struct {
			Tags []string `json:"tags"`
		}
		json.NewDecoder(resp.Body).Decode(&l)
		resp.Body.Close()
		for _, t := range l.Tags {
			if g := re.FindStringSubmatch(t); len(g) > 1 && (version == "" || nativeapp.Newer(g[1], version)) {
				tag, version = t, g[1]
			}
		}
		u = ""
		if link := resp.Header.Get("Link"); strings.Contains(link, "rel=\"next\"") {
			if i, j := strings.Index(link, "<"), strings.Index(link, ">"); i >= 0 && j > i {
				u = "https://" + registry + link[i+1:j]
			}
		}
	}
	if tag == "" {
		return "", "", errors.New("no tag matches " + pattern)
	}
	return tag, version, nil
}

// layerWith returns the digest of the arm64 image layer that holds these paths.
func layerWith(ctx context.Context, registry, repoName, tag string, paths []string) (string, error) {
	tok := registryToken(ctx, registry, repoName)
	hdr := map[string]string{"Accept": "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"}
	if tok != "" {
		hdr["Authorization"] = "Bearer " + tok
	}
	b, err := get(ctx, "https://"+registry+"/v2/"+repoName+"/manifests/"+tag, hdr)
	if err != nil {
		return "", err
	}
	var idx struct {
		Manifests []struct {
			Digest   string `json:"digest"`
			Platform struct {
				Architecture string `json:"architecture"`
				OS           string `json:"os"`
			} `json:"platform"`
		} `json:"manifests"`
		Layers []struct {
			Digest string `json:"digest"`
		} `json:"layers"`
	}
	json.Unmarshal(b, &idx)
	for _, mm := range idx.Manifests {
		if mm.Platform.Architecture == "arm64" && mm.Platform.OS == "linux" {
			if b, err = get(ctx, "https://"+registry+"/v2/"+repoName+"/manifests/"+mm.Digest, hdr); err != nil {
				return "", err
			}
			idx.Layers = nil
			json.Unmarshal(b, &idx)
			break
		}
	}
	for i := len(idx.Layers) - 1; i >= 0; i-- { // the app's own files are in the top layers
		d := idx.Layers[i].Digest
		req, _ := http.NewRequestWithContext(ctx, "GET", "https://"+registry+"/v2/"+repoName+"/blobs/"+d, nil)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		h := sha256.New()
		found := tarHas(io.TeeReader(resp.Body, h), "tar.gz", paths, 0)
		io.Copy(h, resp.Body)
		resp.Body.Close()
		if got := "sha256:" + hex.EncodeToString(h.Sum(nil)); got != d {
			return "", fmt.Errorf("layer %s arrived as %s", d, got)
		}
		if found {
			return strings.TrimPrefix(d, "sha256:"), nil
		}
	}
	return "", fmt.Errorf("no arm64 layer of %s:%s holds %v", repoName, tag, paths)
}

// tarHas: does the archive hold every one of the paths (a path ending in / is a folder)?
func tarHas(r io.Reader, format string, paths []string, strip int) bool {
	var rd io.Reader
	switch format {
	case "tar.gz":
		gz, err := gzip.NewReader(r)
		if err != nil {
			return false
		}
		rd = gz
	case "tar.xz":
		cmd := exec.Command("xz", "-dc")
		cmd.Stdin = bufio.NewReader(r)
		out, err := cmd.StdoutPipe()
		if err != nil || cmd.Start() != nil {
			return false
		}
		defer cmd.Wait()
		defer io.Copy(io.Discard, out)
		rd = out
	default:
		rd = r
	}
	want := map[string]bool{}
	for _, p := range paths {
		want[strings.TrimPrefix(p, "/")] = false
	}
	tr := tar.NewReader(rd)
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		name := strings.TrimPrefix(path.Clean("/"+h.Name), "/")
		parts := strings.Split(name, "/")
		if len(parts) <= strip {
			continue
		}
		name = strings.Join(parts[strip:], "/")
		for p := range want {
			if name == strings.TrimSuffix(p, "/") || (strings.HasSuffix(p, "/") && strings.HasPrefix(name, p)) {
				want[p] = true
			}
		}
	}
	for _, ok := range want {
		if !ok {
			return false
		}
	}
	return len(want) > 0
}

// ---- GitHub releases ----

func newestRelease(ctx context.Context, repoName, pattern string) (string, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", err
	}
	hdr := map[string]string{"Accept": "application/vnd.github+json"}
	if t := os.Getenv("GITHUB_TOKEN"); t != "" {
		hdr["Authorization"] = "Bearer " + t
	}
	b, err := get(ctx, "https://api.github.com/repos/"+repoName+"/releases?per_page=40", hdr)
	if err != nil {
		return "", err
	}
	var rs []struct {
		Tag        string `json:"tag_name"`
		Prerelease bool   `json:"prerelease"`
		Draft      bool   `json:"draft"`
	}
	json.Unmarshal(b, &rs)
	best := ""
	for _, r := range rs {
		if r.Prerelease || r.Draft {
			continue
		}
		if g := re.FindStringSubmatch(r.Tag); len(g) > 1 && (best == "" || nativeapp.Newer(g[1], best)) {
			best = g[1]
		}
	}
	if best == "" {
		return "", errors.New("no release matches " + pattern)
	}
	return best, nil
}

// ---- checks ----

// smoke: the program must be in the new downloads.
func smoke(ctx context.Context, m nativeapp.Manifest, o *nativeapp.Override) error {
	dir, err := os.MkdirTemp("", "appcatalog-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	found := false
	for _, s := range o.Sources {
		if s.URL == "" {
			if contains(s.Paths, m.Exec) {
				found = true
			}
			continue
		}
		f := filepath.Join(dir, "dl")
		if err := download(ctx, s.URL, f); err != nil {
			return err
		}
		fh, _ := os.Open(f)
		ok := tarHas(fh, s.Format, []string{m.Exec}, s.Strip)
		fh.Close()
		found = found || ok
	}
	if !found {
		return fmt.Errorf("the program %q is not in the new downloads", m.Exec)
	}
	return nil
}

func contains(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

// ---- HTTP ----

func get(ctx context.Context, u string, hdr map[string]string) ([]byte, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	req.Header.Set("User-Agent", "berth-appcatalog")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("%s: HTTP %d", u, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

func download(ctx context.Context, u, to string) error {
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	req.Header.Set("User-Agent", "berth-appcatalog")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s: HTTP %d", u, resp.StatusCode)
	}
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}

func sha256Of(ctx context.Context, u string) (string, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	req.Header.Set("User-Agent", "berth-appcatalog")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("%s: HTTP %d", u, resp.StatusCode)
	}
	h := sha256.New()
	if _, err := io.Copy(h, resp.Body); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ---- publishing to the app-catalog release ----

func upload(ctx context.Context, files ...string) error {
	tok := os.Getenv("GITHUB_TOKEN")
	if tok == "" {
		return errors.New("GITHUB_TOKEN is needed to publish")
	}
	auth := map[string]string{"Authorization": "Bearer " + tok, "Accept": "application/vnd.github+json"}
	call := func(method, u string, body io.Reader, ctype string) ([]byte, int, error) {
		req, _ := http.NewRequestWithContext(ctx, method, u, body)
		for k, v := range auth {
			req.Header.Set(k, v)
		}
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, 0, err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return b, resp.StatusCode, nil
	}
	api := "https://api.github.com/repos/" + repo
	b, code, err := call("GET", api+"/releases/tags/"+releaseTag, nil, "")
	if err != nil {
		return err
	}
	if code == 404 {
		body, _ := json.Marshal(map[string]any{"tag_name": releaseTag, "name": "App update catalog", "make_latest": "false",
			"body": "Signed list of newer official versions of the apps in Berth's store. Berth checks it every few hours; nothing here is installed without a person's click."})
		if b, code, err = call("POST", api+"/releases", bytes.NewReader(body), "application/json"); err != nil || code >= 300 {
			return fmt.Errorf("creating the release: %d %s %v", code, b, err)
		}
	}
	var rel struct {
		ID     int64 `json:"id"`
		Assets []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"assets"`
	}
	json.Unmarshal(b, &rel)
	names := map[string]bool{}
	for _, f := range files {
		names[filepath.Base(f)] = true
	}
	for _, a := range rel.Assets {
		if names[a.Name] {
			call("DELETE", api+"/releases/assets/"+strconv.FormatInt(a.ID, 10), nil, "")
		}
	}
	sorted := append([]string{}, files...)
	sort.Strings(sorted) // catalog.json before its signature
	for _, f := range sorted {
		data, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		u := "https://uploads.github.com/repos/" + repo + "/releases/" + strconv.FormatInt(rel.ID, 10) + "/assets?name=" + filepath.Base(f)
		if b, code, err := call("POST", u, bytes.NewReader(data), "application/octet-stream"); err != nil || code >= 300 {
			return fmt.Errorf("uploading %s: %d %s %v", f, code, b, err)
		}
	}
	return nil
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
