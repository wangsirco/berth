package shares

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/net/webdav"
)

// DAVShare: a folder served over WebDAV by its own small process (berth webdav), as its own
// user, on 127.0.0.1; a site (HTTPS) gives it an address
type DAVShare struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Write    bool   `json:"write"`
	Port     int    `json:"port"`
	User     string `json:"user"`               // the account people sign in with
	Password string `json:"password,omitempty"` // set or change it (stored only as a bcrypt hash)
}

var davNameRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,24}$`)

func davUnit(n string) string { return "berth-webdav-" + n + ".service" }
func davSys(n string) string  { return "dav-" + n }
func davDir() string          { return "/etc/berth-webdav" } // each file root:dav-<name> 0640

// ApplyDAV starts (or updates) one share
func ApplyDAV(ctx context.Context, s DAVShare, log func(string)) error {
	if !davNameRe.MatchString(s.Name) || !userNameRe.MatchString(s.User) {
		return errors.New("bad share or account name")
	}
	if fi, err := os.Stat(s.Path); err != nil || !fi.IsDir() || !filepath.IsAbs(s.Path) {
		return fmt.Errorf("no such folder: %s", s.Path)
	}
	if s.Port < 1024 || s.Port > 65535 {
		return errors.New("bad port")
	}
	sys := davSys(s.Name)
	if _, err := user.Lookup(sys); err != nil {
		if out, err := run(ctx, "useradd", "--system", "--no-create-home", "--shell", "/sbin/nologin", sys); err != nil {
			return errors.New(out)
		}
	}
	os.MkdirAll(davDir(), 0o755)
	hashFile := filepath.Join(davDir(), s.Name+".passwd")
	if s.Password != "" {
		if len(s.Password) < 8 {
			return errors.New("the password needs at least 8 characters")
		}
		h, err := bcrypt.GenerateFromPassword([]byte(s.Password), 10)
		if err != nil {
			return err
		}
		if err := os.WriteFile(hashFile, []byte(s.User+":"+string(h)+"\n"), 0o640); err != nil {
			return err
		}
		run(ctx, "chgrp", sys, hashFile)
	} else if _, err := os.Stat(hashFile); err != nil {
		return errors.New("a password is needed")
	}
	perm := "rX"
	if s.Write {
		perm = "rwX"
	}
	run(ctx, "setfacl", "-R", "-m", "u:"+sys+":"+perm, s.Path)
	run(ctx, "setfacl", "-R", "-d", "-m", "u:"+sys+":"+perm, s.Path)
	for p := filepath.Dir(s.Path); p != "/" && p != "."; p = filepath.Dir(p) {
		run(ctx, "setfacl", "-m", "u:"+sys+":x", p)
	}
	ro := ""
	if !s.Write {
		ro = " --read-only"
	}
	unit := fmt.Sprintf(`# Managed by Berth (文件 → 连接 → WebDAV)
[Unit]
Description=Berth WebDAV %[1]s
After=network.target

[Service]
User=%[2]s
Group=%[2]s
ExecStart=/usr/local/bin/berth webdav --dir %[3]q --listen 127.0.0.1:%[4]d --passwd %[5]q%[6]s
Restart=on-failure
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=read-only
PrivateTmp=yes
ReadWritePaths=%[3]s
CapabilityBoundingSet=
SocketBindAllow=tcp:%[4]d
SocketBindDeny=any
MemoryMax=128M

[Install]
WantedBy=multi-user.target
`, s.Name, sys, s.Path, s.Port, hashFile, ro)
	if strings.HasPrefix(s.Path, "/home/") || s.Path == "/home" {
		unit = strings.Replace(unit, "ProtectHome=read-only", "ProtectHome=no", 1)
	}
	if !s.Write {
		unit = strings.Replace(unit, "ReadWritePaths="+s.Path+"\n", "", 1)
	}
	if err := os.WriteFile("/etc/systemd/system/"+davUnit(s.Name), []byte(unit), 0o644); err != nil {
		return err
	}
	run(ctx, "systemctl", "daemon-reload")
	run(ctx, "systemctl", "enable", davUnit(s.Name))
	if out, err := run(ctx, "systemctl", "restart", davUnit(s.Name)); err != nil {
		return errors.New(out)
	}
	return nil
}

// RemoveDAV stops a share (the folder stays)
func RemoveDAV(ctx context.Context, name, path string) error {
	if !davNameRe.MatchString(name) {
		return errors.New("bad name")
	}
	run(ctx, "systemctl", "disable", "--now", davUnit(name))
	os.Remove("/etc/systemd/system/" + davUnit(name))
	os.Remove(filepath.Join(davDir(), name+".passwd"))
	run(ctx, "systemctl", "daemon-reload")
	if path != "" {
		run(ctx, "setfacl", "-R", "-x", "u:"+davSys(name), path)
		run(ctx, "setfacl", "-R", "-d", "-x", "u:"+davSys(name), path)
	}
	run(ctx, "userdel", davSys(name))
	return nil
}

// ServeDAV: the process behind one share (berth webdav --dir … --listen … --passwd …)
func ServeDAV(args []string) error {
	var dir, listen, passwd string
	ro := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--dir":
			i++
			dir = args[i]
		case "--listen":
			i++
			listen = args[i]
		case "--passwd":
			i++
			passwd = args[i]
		case "--read-only":
			ro = true
		}
	}
	if dir == "" || listen == "" || passwd == "" {
		return errors.New("usage: berth webdav --dir DIR --listen 127.0.0.1:PORT --passwd FILE [--read-only]")
	}
	if h, _, _ := net.SplitHostPort(listen); h != "127.0.0.1" {
		return errors.New("listens on 127.0.0.1 only")
	}
	b, err := os.ReadFile(passwd)
	if err != nil {
		return err
	}
	u, hash, ok := strings.Cut(strings.TrimSpace(string(b)), ":")
	if !ok {
		return errors.New("bad password file")
	}
	dav := &webdav.Handler{FileSystem: webdav.Dir(dir), LockSystem: webdav.NewMemLS()}
	var fails = map[string][]time.Time{}
	var mu sync.Mutex
	ok2 := func(r *http.Request) bool {
		name, pw, has := r.BasicAuth()
		if !has {
			return false
		}
		mu.Lock()
		defer mu.Unlock()
		ip := r.Header.Get("X-Forwarded-For")
		recent := fails[ip][:0]
		for _, t := range fails[ip] {
			if time.Since(t) < 10*time.Minute {
				recent = append(recent, t)
			}
		}
		fails[ip] = recent
		if len(recent) >= 10 { // ten wrong passwords in ten minutes: wait
			return false
		}
		nh := sha256.Sum256([]byte(name))
		uh := sha256.Sum256([]byte(u))
		if subtle.ConstantTimeCompare(nh[:], uh[:]) == 1 && bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil {
			return true
		}
		fails[ip] = append(fails[ip], time.Now())
		return false
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ok2(r) {
			w.Header().Set("WWW-Authenticate", `Basic realm="Berth WebDAV", charset="UTF-8"`)
			http.Error(w, "sign in", http.StatusUnauthorized)
			return
		}
		if ro {
			switch r.Method {
			case "GET", "HEAD", "OPTIONS", "PROPFIND":
			default:
				http.Error(w, "read only", http.StatusForbidden)
				return
			}
		}
		dav.ServeHTTP(w, r)
	})
	srv := &http.Server{Addr: listen, Handler: h, ReadHeaderTimeout: 20 * time.Second}
	fmt.Fprintln(os.Stderr, "berth webdav: serving "+dir+" on "+listen+map[bool]string{true: " (read only)", false: ""}[ro]+" pid "+strconv.Itoa(os.Getpid()))
	return srv.ListenAndServe()
}
