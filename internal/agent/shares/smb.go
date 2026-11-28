// Package shares turns folders into network drives: SMB (Windows, Mac Finder, phones; Time
// Machine) for the LAN only, and WebDAV served by a small Berth process per share.
package shares

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/wangsirco/berth/internal/sysexec"
)

// SMBShare: one shared folder
type SMBShare struct {
	Name        string   `json:"name"`
	Path        string   `json:"path"`
	Write       bool     `json:"write"`
	Users       []string `json:"users"` // SMB accounts that may connect (system users smb-<name>)
	Guest       bool     `json:"guest,omitempty"`
	Recycle     bool     `json:"recycle,omitempty"`
	TimeMachine bool     `json:"time_machine,omitempty"`
}

// SMBUser: an account for network drives only (no login, no shell)
type SMBUser struct {
	Name     string `json:"name"`
	Password string `json:"password,omitempty"`
	Enabled  bool   `json:"enabled"`
}

var (
	shareNameRe = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _.-]{0,40}$`)
	userNameRe  = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,24}$`)
)

const (
	smbConf    = "/etc/samba/smb.conf"
	smbBackup  = "/etc/samba/smb.conf.berth-orig"
	avahiSMB   = "/etc/avahi/services/berth-smb.service"
	lanSources = "10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 100.64.0.0/10 fc00::/7 fe80::/10"
)

func SysUser(name string) string { return "smb-" + name }

func run(ctx context.Context, name string, args ...string) (string, error) {
	n, a := sysexec.Scoped(name, args...)
	out, err := exec.CommandContext(ctx, n, a...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func has(b string) bool { _, err := exec.LookPath(b); return err == nil }

func smbUnit() string {
	if _, err := os.Stat("/usr/lib/systemd/system/smbd.service"); err == nil {
		return "smbd" // Debian, Ubuntu
	}
	if _, err := os.Stat("/lib/systemd/system/smbd.service"); err == nil {
		return "smbd"
	}
	return "smb" // Fedora
}

// SMBStatus: installed, running, and whether the firewall lets the LAN in
type SMBStatus struct {
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	Hostname  string `json:"hostname"`
}

func Status(ctx context.Context) SMBStatus {
	h, _ := os.Hostname()
	st := SMBStatus{Installed: has("smbd"), Hostname: strings.Split(h, ".")[0]}
	if out, _ := run(ctx, "systemctl", "is-active", smbUnit()); out == "active" {
		st.Running = true
	}
	return st
}

func install(ctx context.Context, log func(string)) error {
	if has("smbd") {
		return nil
	}
	log("installing Samba")
	if has("dnf") {
		if out, err := run(ctx, "dnf", "-y", "-q", "install", "samba"); err != nil {
			return errors.New(out)
		}
	} else if has("apt-get") {
		if out, err := run(ctx, "sh", "-c", "DEBIAN_FRONTEND=noninteractive apt-get install -y -q samba"); err != nil {
			return errors.New(out)
		}
	} else {
		return errors.New("no dnf or apt-get to install Samba")
	}
	return nil
}

// ApplySMB writes the configuration for these shares, makes sure the accounts exist, opens
// the firewall to the LAN only and (re)starts Samba. No shares: Samba stops.
func ApplySMB(ctx context.Context, shares []SMBShare, users []SMBUser, log func(string)) error {
	for _, s := range shares {
		if !shareNameRe.MatchString(s.Name) || strings.ContainsAny(s.Name, "[]\n\r") {
			return fmt.Errorf("bad share name %q", s.Name)
		}
		if fi, err := os.Stat(s.Path); err != nil || !fi.IsDir() || !filepath.IsAbs(s.Path) {
			return fmt.Errorf("no such folder: %s", s.Path)
		}
		for _, bad := range []string{"/", "/etc", "/usr", "/boot", "/proc", "/sys", "/dev", "/root", "/var/lib/berth", "/etc/berth"} {
			if s.Path == bad || strings.HasPrefix(s.Path, bad+"/") && bad != "/" {
				return fmt.Errorf("not a folder to share: %s", s.Path)
			}
		}
	}
	if len(shares) == 0 {
		run(ctx, "systemctl", "disable", "--now", smbUnit())
		os.Remove(avahiSMB)
		firewall(ctx, false)
		if b, err := os.ReadFile(smbBackup); err == nil { // the system's own configuration back
			os.WriteFile(smbConf, b, 0o644)
			os.Remove(smbBackup)
		}
		return nil
	}
	if err := install(ctx, log); err != nil {
		return err
	}
	for _, u := range users {
		if err := ensureUser(ctx, u, log); err != nil {
			return err
		}
	}
	if _, err := os.Stat(smbBackup); err != nil {
		if b, err := os.ReadFile(smbConf); err == nil {
			os.WriteFile(smbBackup, b, 0o644) // the system's own, kept once
		}
	}
	if err := os.WriteFile(smbConf, []byte(render(shares)), 0o644); err != nil {
		return err
	}
	if out, err := run(ctx, "testparm", "-s", smbConf); err != nil {
		return errors.New("Samba rejected the configuration: " + out)
	}
	if _, err := os.Stat("/sys/fs/selinux/enforce"); err == nil {
		run(ctx, "setsebool", "-P", "samba_export_all_rw", "on") // shares may be anywhere
	}
	for _, s := range shares {
		for _, u := range s.Users { // the accounts reach the folder (its owner stays)
			perm := "rX"
			if s.Write {
				perm = "rwX"
			}
			run(ctx, "setfacl", "-R", "-m", "u:"+SysUser(u)+":"+perm, s.Path)
			run(ctx, "setfacl", "-R", "-d", "-m", "u:"+SysUser(u)+":"+perm, s.Path)
			for p := filepath.Dir(s.Path); p != "/" && p != "."; p = filepath.Dir(p) {
				run(ctx, "setfacl", "-m", "u:"+SysUser(u)+":x", p)
			}
		}
	}
	advertise(shares)
	firewall(ctx, true)
	log("systemctl enable --now " + smbUnit())
	run(ctx, "systemctl", "enable", smbUnit())
	if out, err := run(ctx, "systemctl", "restart", smbUnit()); err != nil {
		return errors.New(out)
	}
	if has("avahi-daemon") {
		run(ctx, "systemctl", "reload-or-restart", "avahi-daemon")
	}
	return nil
}

func render(shares []SMBShare) string {
	var b strings.Builder
	b.WriteString(`# Managed by Berth (文件 → 连接 → SMB). Your own settings were kept in smb.conf.berth-orig.
[global]
   workgroup = WORKGROUP
   server string = Berth
   server role = standalone server
   security = user
   map to guest = Bad User
   passdb backend = tdbsam
   # only the local networks (the firewall says the same)
   hosts allow = 127. 10. 172.16.0.0/12 192.168. 100.64.0.0/10 fc00::/7 fe80::/10
   hosts deny = 0.0.0.0/0
   server min protocol = SMB2_10
   load printers = no
   disable spoolss = yes
   # macOS: Finder metadata without ._ files, Time Machine
   vfs objects = catia fruit streams_xattr
   fruit:metadata = stream
   fruit:model = MacSamba
   fruit:posix_rename = yes
   fruit:veto_appledouble = no
   fruit:nfs_aces = no
   fruit:wipe_intentionally_left_blank_rfork = yes
   fruit:delete_empty_adfiles = yes
`)
	sort.Slice(shares, func(i, j int) bool { return shares[i].Name < shares[j].Name })
	for _, s := range shares {
		fmt.Fprintf(&b, "\n[%s]\n   path = %s\n   browseable = yes\n   read only = %s\n", s.Name, s.Path, map[bool]string{true: "no", false: "yes"}[s.Write])
		var us []string
		for _, u := range s.Users {
			us = append(us, SysUser(u))
		}
		if len(us) > 0 {
			fmt.Fprintf(&b, "   valid users = %s\n", strings.Join(us, " "))
		}
		if s.Guest {
			b.WriteString("   guest ok = yes\n")
		}
		vfs := "catia fruit streams_xattr"
		if s.Recycle {
			vfs += " recycle"
			b.WriteString("   recycle:repository = .recycle\n   recycle:keeptree = yes\n   recycle:versions = yes\n")
		}
		fmt.Fprintf(&b, "   vfs objects = %s\n", vfs)
		if s.TimeMachine {
			b.WriteString("   fruit:time machine = yes\n")
		}
		b.WriteString("   create mask = 0664\n   directory mask = 0775\n")
	}
	return b.String()
}

func ensureUser(ctx context.Context, u SMBUser, log func(string)) error {
	if !userNameRe.MatchString(u.Name) {
		return fmt.Errorf("bad account name %q", u.Name)
	}
	name := SysUser(u.Name)
	if _, err := user.Lookup(name); err != nil {
		log("useradd " + name)
		if out, err := run(ctx, "useradd", "--system", "--no-create-home", "--shell", "/sbin/nologin", name); err != nil {
			return errors.New(out)
		}
	}
	if u.Password != "" {
		if len(u.Password) < 8 || strings.ContainsAny(u.Password, "\n\r") {
			return errors.New("the password needs at least 8 characters")
		}
		cmd := exec.CommandContext(ctx, "smbpasswd", "-a", "-s", name)
		cmd.Stdin = strings.NewReader(u.Password + "\n" + u.Password + "\n")
		if out, err := cmd.CombinedOutput(); err != nil {
			return errors.New("smbpasswd: " + strings.TrimSpace(string(out)))
		}
	}
	if u.Enabled {
		run(ctx, "smbpasswd", "-e", name)
	} else {
		run(ctx, "smbpasswd", "-d", name)
	}
	return nil
}

// RemoveUser: the account goes, from Samba and the system
func RemoveUser(ctx context.Context, name string) error {
	if !userNameRe.MatchString(name) {
		return errors.New("bad account name")
	}
	run(ctx, "smbpasswd", "-x", SysUser(name))
	run(ctx, "userdel", SysUser(name))
	return nil
}

func advertise(shares []SMBShare) {
	if _, err := os.Stat("/etc/avahi/services"); err != nil {
		return
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" standalone='no'?>
<!DOCTYPE service-group SYSTEM "avahi-service.dtd">
<!-- Managed by Berth: Finder shows this server under Locations -->
<service-group>
  <name replace-wildcards="yes">%h</name>
  <service><type>_smb._tcp</type><port>445</port></service>
  <service><type>_device-info._tcp</type><port>0</port><txt-record>model=MacSamba</txt-record></service>
`)
	i := 0
	for _, s := range shares {
		if s.TimeMachine {
			if i == 0 {
				b.WriteString("  <service><type>_adisk._tcp</type><port>9</port><txt-record>sys=waMa=0,adVF=0x100</txt-record>\n")
			}
			fmt.Fprintf(&b, "    <txt-record>dk%d=adVN=%s,adVF=0x82</txt-record>\n", i, s.Name)
			i++
		}
	}
	if i > 0 {
		b.WriteString("  </service>\n")
	}
	b.WriteString("</service-group>\n")
	os.WriteFile(avahiSMB, []byte(b.String()), 0o644)
}

// firewall: SMB for the LAN only — never the internet
func firewall(ctx context.Context, open bool) {
	if !has("firewall-cmd") {
		return
	}
	if out, _ := run(ctx, "firewall-cmd", "--state"); out != "running" {
		return
	}
	act := "--add-rich-rule"
	if !open {
		act = "--remove-rich-rule"
	}
	for _, src := range strings.Fields(lanSources) {
		fam := "ipv4"
		if strings.Contains(src, ":") {
			fam = "ipv6"
		}
		rule := fmt.Sprintf("rule family=%s source address=%s service name=samba accept", fam, src)
		run(ctx, "firewall-cmd", "--permanent", act+"="+rule)
	}
	run(ctx, "firewall-cmd", "--reload")
}
