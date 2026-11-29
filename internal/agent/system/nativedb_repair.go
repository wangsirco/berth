package system

// Some MariaDB packages (Fedora's mariadb11.8-server 11.8.10) ship a service file whose
// start-position file sits at "/wsrep-start-position": the mysql user cannot write there,
// so after the package upgrade restarts the server it never comes back, and every backup
// that dumps it fails. For a server Berth installed, the agent puts the same steps back with
// the runtime folder and starts the server again. A fixed package needs nothing: the check
// looks for the broken path, and the override only repeats the package's own steps.

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var mariadbDropInDir = "/etc/systemd/system"

const mariadbDropIn = `# Managed by Berth: this MariaDB package keeps its start-position file at "/", which the
# mysql user cannot write, so the server cannot start. The same steps, with /run/mariadb.
[Service]
EnvironmentFile=
EnvironmentFile=-/run/mariadb/wsrep-new-cluster
EnvironmentFile=-/run/mariadb/wsrep-start-position
ExecStartPre=
ExecStartPre=/usr/libexec/mariadb-check-socket
ExecStartPre=/usr/libexec/mariadb-prepare-db-dir %n
ExecStartPre=/bin/sh -c "[ ! -e /usr/bin/galera_recovery ] && VAR= || VAR=` + "`/usr/bin/galera_recovery`" + `; [ $? -eq 0 ] && echo _WSREP_START_POSITION=$VAR > /run/mariadb/wsrep-start-position || exit 1"
ExecStartPost=
ExecStartPost=/usr/libexec/mariadb-check-upgrade
ExecStartPost=/bin/rm -f /run/mariadb/wsrep-start-position
`

// brokenWsrepUnit: the service file writes its start position at the filesystem root.
func brokenWsrepUnit(unit string) bool {
	return strings.Contains(unit, "EnvironmentFile=-/wsrep-start-position") ||
		strings.Contains(unit, "> /wsrep-start-position")
}

// repairMariaDB fixes one server's service file if it needs it, and starts the server
// again if it is down because of it. It reports whether it changed anything.
func repairMariaDB(ctx context.Context, service string) bool {
	unit, err := run(ctx, "systemctl", "cat", service)
	if err != nil || !brokenWsrepUnit(unit) {
		return false
	}
	dir := filepath.Join(mariadbDropInDir, service+".service.d")
	p := filepath.Join(dir, "berth-wsrep-path.conf")
	if b, err := os.ReadFile(p); err == nil && string(b) == mariadbDropIn {
		// already in place; the unit text above still shows the package's own lines
		if st, _ := run(ctx, "systemctl", "is-active", service); strings.TrimSpace(st) == "failed" {
			run(ctx, "systemctl", "reset-failed", service)
			run(ctx, "systemctl", "start", service)
			return true
		}
		return false
	}
	os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(p, []byte(mariadbDropIn), 0o644); err != nil {
		return false
	}
	run(ctx, "systemctl", "daemon-reload")
	if st, _ := run(ctx, "systemctl", "is-active", service); strings.TrimSpace(st) != "active" {
		run(ctx, "systemctl", "reset-failed", service)
		run(ctx, "systemctl", "start", service)
	}
	log.Printf("agent: %s: fixed its service file (start-position path) and started it", service)
	return true
}

// RepairNativeDBs checks the MariaDB servers Berth installed.
func RepairNativeDBs(ctx context.Context) {
	for _, d := range DBNatives(ctx) {
		if d.Engine == "mariadb" && d.Service != "" {
			repairMariaDB(ctx, d.Service)
		}
	}
}

// watchNativeDBs runs the check at start and then every ten minutes: a package upgrade
// can replace the service file at any time.
func watchNativeDBs() {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		RepairNativeDBs(ctx)
		cancel()
		time.Sleep(10 * time.Minute)
	}
}
