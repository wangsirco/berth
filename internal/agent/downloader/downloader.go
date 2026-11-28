// Package downloader runs aria2 (HTTP/HTTPS, FTP, SFTP, BitTorrent, magnet, Metalink) as the
// server's own download manager: its own user, a sandbox, RPC only on 127.0.0.1 with a
// secret, and write access only to the folders downloads were sent to.
package downloader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/wangsirco/berth/internal/agent"
	"github.com/wangsirco/berth/internal/errs"
	"github.com/wangsirco/berth/internal/sysexec"
)

const (
	User    = "berth-dl"
	Unit    = "berth-downloader.service"
	Port    = 6800
	state   = "/var/lib/berth-dl"
	confDir = "/etc/berth-dl"
	Default = "/srv/downloads"
)

func run(ctx context.Context, name string, args ...string) (string, error) {
	n, a := sysexec.Scoped(name, args...)
	out, err := exec.CommandContext(ctx, n, a...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func has(b string) bool { _, err := exec.LookPath(b); return err == nil }

type Status struct {
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	Default   string `json:"default"`
}

func Get(ctx context.Context) Status {
	st := Status{Installed: has("aria2c"), Default: Default}
	if out, _ := run(ctx, "systemctl", "is-active", Unit); out == "active" {
		st.Running = true
	}
	return st
}

// Setup installs aria2 (the system's package) and starts the service
func Setup(ctx context.Context, secret string, seedRatio string, log func(string)) error {
	if len(secret) < 16 || strings.ContainsAny(secret, "\n\r ") {
		return errors.New("bad secret")
	}
	if !has("aria2c") {
		log("installing aria2")
		var out string
		var err error
		if has("dnf") {
			out, err = run(ctx, "dnf", "-y", "-q", "install", "aria2")
		} else if has("apt-get") {
			out, err = run(ctx, "sh", "-c", "DEBIAN_FRONTEND=noninteractive apt-get install -y -q aria2")
		} else {
			return errors.New("no dnf or apt-get to install aria2")
		}
		if err != nil {
			return errors.New(out)
		}
	}
	if _, err := user.Lookup(User); err != nil {
		if out, err := run(ctx, "useradd", "--system", "--home-dir", state, "--shell", "/sbin/nologin", User); err != nil {
			return errors.New(out)
		}
	}
	for _, d := range []string{state, confDir, Default} {
		os.MkdirAll(d, 0o755)
	}
	run(ctx, "chown", User+":"+User, state)
	session := filepath.Join(state, "session")
	if _, err := os.Stat(session); err != nil {
		os.WriteFile(session, nil, 0o600)
		run(ctx, "chown", User+":"+User, session)
	}
	Grant(ctx, Default)
	if seedRatio == "" {
		seedRatio = "0"
	}
	conf := fmt.Sprintf(`# Managed by Berth (文件 → 下载)
enable-rpc=true
rpc-listen-all=false
rpc-listen-port=%d
rpc-secret=%s
dir=%s
continue=true
max-concurrent-downloads=5
max-connection-per-server=8
split=8
min-split-size=4M
file-allocation=none
input-file=%s
save-session=%s
save-session-interval=30
seed-ratio=%s
bt-detach-seed-only=true
follow-torrent=true
enable-dht=true
`, Port, secret, Default, session, session, seedRatio)
	cf := filepath.Join(confDir, "aria2.conf")
	if err := os.WriteFile(cf, []byte(conf), 0o640); err != nil {
		return err
	}
	run(ctx, "chgrp", User, cf)
	unit := fmt.Sprintf(`# Managed by Berth (文件 → 下载)
[Unit]
Description=Berth downloader (aria2)
After=network-online.target
Wants=network-online.target

[Service]
User=%[1]s
Group=%[1]s
ExecStart=/usr/bin/aria2c --conf-path=%[2]s
Restart=on-failure
NoNewPrivileges=yes
ProtectSystem=full
ProtectHome=no
PrivateTmp=yes
CapabilityBoundingSet=
MemoryMax=512M

[Install]
WantedBy=multi-user.target
`, User, cf)
	if err := os.WriteFile("/etc/systemd/system/"+Unit, []byte(unit), 0o644); err != nil {
		return err
	}
	run(ctx, "systemctl", "daemon-reload")
	run(ctx, "systemctl", "enable", Unit)
	if out, err := run(ctx, "systemctl", "restart", Unit); err != nil {
		return errors.New(out)
	}
	return nil
}

// Grant: the downloader may write into this folder (its owner stays)
func Grant(ctx context.Context, dir string) error {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return errors.New("bad folder")
	}
	for _, bad := range []string{"/", "/etc", "/usr", "/boot", "/proc", "/sys", "/dev", "/root", "/var/lib/berth", "/etc/berth"} {
		if dir == bad || bad != "/" && strings.HasPrefix(dir, bad+"/") {
			return errors.New("not a folder to download into: " + dir)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	run(ctx, "setfacl", "-m", "u:"+User+":rwX", dir)
	run(ctx, "setfacl", "-d", "-m", "u:"+User+":rwX", dir)
	for p := filepath.Dir(dir); p != "/" && p != "."; p = filepath.Dir(p) {
		run(ctx, "setfacl", "-m", "u:"+User+":x", p)
	}
	return nil
}

// Finish: a finished download gets the owner and permissions it was asked for
func Finish(ctx context.Context, paths []string, owner, group, mode string) error {
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			continue
		}
		if owner != "" || group != "" {
			run(ctx, "chown", "-R", strings.TrimSuffix(owner+":"+group, ":"), p)
		}
		if mode != "" {
			if _, err := strconv.ParseUint(mode, 8, 32); err == nil {
				run(ctx, "chmod", "-R", mode, p)
			}
		}
	}
	return nil
}

func Register(s *agent.Server) {
	s.Handle("GET /v1/downloader", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		agent.WriteJSON(w, 200, Get(r.Context()))
	})
	s.Handle("POST /v1/downloader/setup", func(w http.ResponseWriter, r *http.Request, body []byte) {
		var p struct {
			Secret    string `json:"secret"`
			SeedRatio string `json:"seed_ratio"`
		}
		json.Unmarshal(body, &p)
		st := agent.NewStream(w)
		err := Setup(r.Context(), p.Secret, p.SeedRatio, func(l string) { st.Send(map[string]string{"l": l}) })
		if err != nil {
			err = errs.New(400, "download.failed", "detail", err.Error())
		}
		st.End(err)
	})
	s.Handle("POST /v1/downloader/grant", func(w http.ResponseWriter, r *http.Request, body []byte) {
		var p struct{ Dir string }
		json.Unmarshal(body, &p)
		if err := Grant(r.Context(), p.Dir); err != nil {
			agent.WriteErr(w, errs.New(400, "download.bad_dir", "detail", err.Error()))
			return
		}
		agent.WriteJSON(w, 200, map[string]bool{"ok": true})
	})
	s.Handle("POST /v1/downloader/finish", func(w http.ResponseWriter, r *http.Request, body []byte) {
		var p struct {
			Paths              []string
			Owner, Group, Mode string
		}
		json.Unmarshal(body, &p)
		Finish(r.Context(), p.Paths, p.Owner, p.Group, p.Mode)
		agent.WriteJSON(w, 200, map[string]bool{"ok": true})
	})
}
