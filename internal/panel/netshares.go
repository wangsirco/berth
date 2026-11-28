package panel

// Network shares (网络共享): a folder as a drive on the LAN (SMB: Finder, Windows, phones,
// Time Machine) with accounts of their own, or over WebDAV behind a site. Changes like any
// other: previewed, audited.

import (
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
)

type smbShare struct {
	Name        string   `json:"name"`
	Path        string   `json:"path"`
	Write       bool     `json:"write"`
	Users       []string `json:"users"`
	Guest       bool     `json:"guest,omitempty"`
	Recycle     bool     `json:"recycle,omitempty"`
	TimeMachine bool     `json:"time_machine,omitempty"`
}

type smbUser struct {
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	Note      string `json:"note,omitempty"`
	BerthUser string `json:"berth_user,omitempty"` // made for a panel account (same name)
	Created   int64  `json:"created"`
}

type davShare struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Write   bool   `json:"write"`
	Port    int    `json:"port"`
	User    string `json:"user"`
	Created int64  `json:"created"`
}

func (a *App) jsonSetting(key string, v any) { json.Unmarshal([]byte(a.setting(key)), v) }
func (a *App) setJSON(key string, v any)     { b, _ := json.Marshal(v); a.setSetting(key, string(b)) }

func (a *App) smbState(host string) (shares []smbShare, users []smbUser) {
	a.jsonSetting("smb.shares."+host, &shares)
	a.jsonSetting("smb.users."+host, &users)
	return
}

func (a *App) davState(host string) (out []davShare) {
	a.jsonSetting("webdav.shares."+host, &out)
	return
}

// smbApply: the agent writes the whole configuration; pw sets one account's password
func (a *App) smbApply(env change.Env, shares []smbShare, users []smbUser, pwFor, pw string) error {
	var au []map[string]any
	for _, u := range users {
		x := map[string]any{"name": u.Name, "enabled": u.Enabled}
		if u.Name == pwFor {
			x["password"] = pw
		}
		au = append(au, x)
	}
	return agentOp(env, "/v1/shares/smb/apply", map[string]any{"shares": shares, "users": au})
}

func init() {
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/hosts/{host}/net-shares", a.authed("files.read", func(w http.ResponseWriter, r *http.Request) {
			host := r.PathValue("host")
			var st map[string]any
			a.call(r.Context(), host, "GET", "/v1/shares/smb", nil, &st)
			shares, users := a.smbState(host)
			lan := ""
			if c, err := a.accessCheckLite(host); err == nil {
				lan = c
			}
			writeJSON(w, 200, map[string]any{"smb": st, "smb_shares": nonNilT(shares), "smb_users": nonNilT(users), "webdav": nonNilT(a.davState(host)),
				"lan_name": a.mainLAN(), "lan_ip": lan})
		}))
	})

	reg := func(k change.Kind) {
		k.Perm, k.Scope, k.Title = "system.manage", "system:write", "kind."+k.Name
		change.Register(k)
	}
	shareProps := map[string]change.Prop{"name": {Type: "string"}, "path": {Type: "string"}, "write": {Type: "boolean"}, "users": {Type: "array"},
		"guest": {Type: "boolean"}, "recycle": {Type: "boolean"}, "time_machine": {Type: "boolean"}}
	reg(change.Kind{Name: "smb.share.set", CLI: "berth share smb {{.name}} {{.path}}", Heavy: true, Params: change.ParamSchema{Props: shareProps, Required: []string{"name", "path"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p smbShare
			json.Unmarshal(raw, &p)
			p.Path = filepath.Clean(p.Path)
			if strings.TrimSpace(p.Name) == "" || !filepath.IsAbs(p.Path) {
				return change.Plan{}, errs.New(400, "shares.bad_share")
			}
			_, users := svc(env).smbState(env.Host)
			for _, u := range p.Users {
				if !containsFunc(users, func(x smbUser) bool { return x.Name == u }) {
					return change.Plan{}, errs.New(400, "shares.no_account", "name", u)
				}
			}
			if len(p.Users) == 0 && !p.Guest {
				return change.Plan{}, errs.New(400, "shares.no_one")
			}
			cmds := []string{"[" + p.Name + "] path = " + p.Path + map[bool]string{true: " (read & write)", false: " (read only)"}[p.Write],
				"accounts: " + strings.Join(p.Users, ", "), "Samba listens to the LAN only (firewall: 10/8, 172.16/12, 192.168/16, 100.64/10, fc00::/7)"}
			if p.TimeMachine {
				cmds = append(cmds, "Time Machine target (advertised to Macs on the LAN)")
			}
			return change.Plan{Summary: "plan.smb.share.set", SummaryP: map[string]any{"name": p.Name, "path": p.Path}, Risk: change.RiskMedium, Undoable: true, Commands: cmds}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p smbShare
			json.Unmarshal(raw, &p)
			p.Path = filepath.Clean(p.Path)
			shares, users := a.smbState(env.Host)
			var old *smbShare
			next := []smbShare{}
			for _, s := range shares {
				if s.Name == p.Name {
					x := s
					old = &x
					continue
				}
				next = append(next, s)
			}
			next = append(next, p)
			if err := a.smbApply(env, next, users, "", ""); err != nil {
				return nil, nil, err
			}
			a.setJSON("smb.shares."+env.Host, next)
			if old != nil {
				u, _ := json.Marshal(old)
				return nil, &change.UndoRecipe{Kind: "smb.share.set", Params: u}, nil
			}
			u, _ := json.Marshal(map[string]string{"name": p.Name})
			return nil, &change.UndoRecipe{Kind: "smb.share.delete", Params: u}, nil
		}})
	reg(change.Kind{Name: "smb.share.delete", CLI: "berth share smb delete {{.name}}", Params: change.ParamSchema{Props: map[string]change.Prop{"name": {Type: "string"}}, Required: []string{"name"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p struct{ Name string }
			json.Unmarshal(raw, &p)
			return change.Plan{Summary: "plan.smb.share.delete", SummaryP: map[string]any{"name": p.Name}, Risk: change.RiskMedium, Undoable: true,
				Commands: []string{"stop sharing [" + p.Name + "] (the folder stays)"}}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ Name string }
			json.Unmarshal(raw, &p)
			shares, users := a.smbState(env.Host)
			next := []smbShare{}
			var old smbShare
			for _, s := range shares {
				if s.Name == p.Name {
					old = s
					continue
				}
				next = append(next, s)
			}
			if err := a.smbApply(env, next, users, "", ""); err != nil {
				return nil, nil, err
			}
			a.setJSON("smb.shares."+env.Host, next)
			u, _ := json.Marshal(old)
			return nil, &change.UndoRecipe{Kind: "smb.share.set", Params: u}, nil
		}})
	reg(change.Kind{Name: "smb.user.set", CLI: "berth share smb user {{.name}}", Redact: []string{"password"},
		Params: change.ParamSchema{Props: map[string]change.Prop{"name": {Type: "string"}, "password": {Type: "string"}, "enabled": {Type: "boolean"}, "note": {Type: "string"}, "berth_user": {Type: "string"}}, Required: []string{"name"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p struct {
				smbUser
				Password string
			}
			json.Unmarshal(raw, &p)
			_, users := svc(env).smbState(env.Host)
			exists := containsFunc(users, func(x smbUser) bool { return x.Name == p.Name })
			if !exists && len(p.Password) < 8 {
				return change.Plan{}, errs.New(400, "shares.password_short")
			}
			return change.Plan{Summary: map[bool]string{true: "plan.smb.user.update", false: "plan.smb.user.create"}[exists], SummaryP: map[string]any{"name": p.Name}, Risk: change.RiskLow,
				Commands: []string{"system user smb-" + p.Name + " (no login, no shell) + Samba password"}}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct {
				smbUser
				Password string
			}
			json.Unmarshal(raw, &p)
			shares, users := a.smbState(env.Host)
			next := []smbUser{}
			found := false
			for _, u := range users {
				if u.Name == p.Name {
					u.Enabled, u.Note, found = p.Enabled, p.Note, true
				}
				next = append(next, u)
			}
			if !found {
				next = append(next, smbUser{Name: p.Name, Enabled: true, Note: p.Note, BerthUser: p.BerthUser, Created: time.Now().Unix()})
			}
			if len(shares) > 0 || p.Password != "" { // the account needs Samba installed
				if err := a.smbApply(env, shares, next, p.Name, p.Password); err != nil && len(shares) > 0 {
					return nil, nil, err
				}
			}
			a.setJSON("smb.users."+env.Host, next)
			return nil, nil, nil
		}})
	reg(change.Kind{Name: "smb.user.delete", CLI: "berth share smb user delete {{.name}}", Params: change.ParamSchema{Props: map[string]change.Prop{"name": {Type: "string"}}, Required: []string{"name"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p struct{ Name string }
			json.Unmarshal(raw, &p)
			shares, _ := svc(env).smbState(env.Host)
			for _, s := range shares {
				if contains(s.Users, p.Name) {
					return change.Plan{}, errs.New(409, "shares.account_in_use", "name", p.Name, "share", s.Name)
				}
			}
			return change.Plan{Summary: "plan.smb.user.delete", SummaryP: map[string]any{"name": p.Name}, Risk: change.RiskMedium}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ Name string }
			json.Unmarshal(raw, &p)
			if err := agentOp(env, "/v1/shares/smb/user-remove", map[string]string{"name": p.Name}); err != nil {
				return nil, nil, err
			}
			_, users := a.smbState(env.Host)
			next := []smbUser{}
			for _, u := range users {
				if u.Name != p.Name {
					next = append(next, u)
				}
			}
			a.setJSON("smb.users."+env.Host, next)
			return nil, nil, nil
		}})
	reg(change.Kind{Name: "webdav.set", CLI: "berth share webdav {{.name}} {{.path}}", Redact: []string{"password"},
		Params: change.ParamSchema{Props: map[string]change.Prop{"name": {Type: "string"}, "path": {Type: "string"}, "write": {Type: "boolean"}, "user": {Type: "string"}, "password": {Type: "string"}}, Required: []string{"name", "path", "user"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p davShare
			json.Unmarshal(raw, &p)
			return change.Plan{Summary: "plan.webdav.set", SummaryP: map[string]any{"name": p.Name, "path": filepath.Clean(p.Path)}, Risk: change.RiskMedium, Undoable: true,
				Commands: []string{"berth-webdav-" + p.Name + ".service: " + filepath.Clean(p.Path) + " on 127.0.0.1 (own user, sandboxed); give it an address with a site"}}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct {
				davShare
				Password string
			}
			json.Unmarshal(raw, &p)
			p.Path = filepath.Clean(p.Path)
			list := a.davState(env.Host)
			used := map[int]bool{}
			for _, x := range list {
				if x.Name == p.Name {
					p.Port = x.Port
				}
				used[x.Port] = true
			}
			if p.Port == 0 {
				for port := 17500; port < 17700; port++ {
					if !used[port] {
						if l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
							l.Close()
							p.Port = port
							break
						}
					}
				}
			}
			if err := agentOp(env, "/v1/shares/webdav/apply", map[string]any{"name": p.Name, "path": p.Path, "write": p.Write, "port": p.Port, "user": p.User, "password": p.Password}); err != nil {
				return nil, nil, err
			}
			next := []davShare{}
			for _, x := range list {
				if x.Name != p.Name {
					next = append(next, x)
				}
			}
			p.Created = time.Now().Unix()
			next = append(next, p.davShare)
			sort.Slice(next, func(i, j int) bool { return next[i].Name < next[j].Name })
			a.setJSON("webdav.shares."+env.Host, next)
			u, _ := json.Marshal(map[string]string{"name": p.Name})
			return map[string]any{"port": p.Port}, &change.UndoRecipe{Kind: "webdav.delete", Params: u}, nil
		}})
	reg(change.Kind{Name: "webdav.delete", CLI: "berth share webdav delete {{.name}}", Params: change.ParamSchema{Props: map[string]change.Prop{"name": {Type: "string"}}, Required: []string{"name"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p struct{ Name string }
			json.Unmarshal(raw, &p)
			return change.Plan{Summary: "plan.webdav.delete", SummaryP: map[string]any{"name": p.Name}, Risk: change.RiskMedium}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ Name string }
			json.Unmarshal(raw, &p)
			list := a.davState(env.Host)
			path := ""
			next := []davShare{}
			for _, x := range list {
				if x.Name == p.Name {
					path = x.Path
					continue
				}
				next = append(next, x)
			}
			if err := agentOp(env, "/v1/shares/webdav/remove", map[string]string{"name": p.Name, "path": path}); err != nil {
				return nil, nil, err
			}
			a.setJSON("webdav.shares."+env.Host, next)
			return nil, nil, nil
		}})
}

func containsFunc[T any](l []T, f func(T) bool) bool {
	for _, x := range l {
		if f(x) {
			return true
		}
	}
	return false
}

func nonNilT[T any](l []T) []T {
	if l == nil {
		return []T{}
	}
	return l
}

// accessCheckLite: this machine's LAN address (for "smb://…" when no name is set)
func (a *App) accessCheckLite(host string) (string, error) {
	if host != "local" {
		return "", errs.New(400, "x")
	}
	return a.lanIP(), nil
}
