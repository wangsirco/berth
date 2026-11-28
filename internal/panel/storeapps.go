package panel

// The app store's native apps (沙箱原生应用): each runs from its own folder under /srv/apps,
// as its own user, in a systemd sandbox that can write only its own folders and the folders
// the person granted it. Install, settings (port, folders, address), start/stop, going back
// a version and uninstalling are changes: previewed, audited, mostly undoable.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"log"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
	"github.com/wangsirco/berth/internal/nativeapp"
)

const nappRoot = "/srv/apps"

type nappGrant struct {
	Key   string `json:"key"`
	Path  string `json:"path"`
	Write bool   `json:"write"`
}

// nappRow: what the panel keeps about an installed app
type nappRow struct {
	ID      string      `json:"id"`
	Version string      `json:"version"`
	Port    int         `json:"port"`
	Grants  []nappGrant `json:"grants"`
	URL     string      `json:"url,omitempty"` // the address it is opened at (its site)
}

func (a *App) nappGet(host, id string) (nappRow, map[string]string, bool) {
	var spec string
	var enc []byte
	if a.db.QueryRow(`SELECT spec, secrets_enc FROM native_apps WHERE host=? AND id=?`, host, id).Scan(&spec, &enc) != nil {
		return nappRow{}, nil, false
	}
	var r nappRow
	json.Unmarshal([]byte(spec), &r)
	sec := map[string]string{}
	if len(enc) > 0 {
		if b, err := a.open(enc); err == nil {
			json.Unmarshal(b, &sec)
		}
	}
	return r, sec, true
}

func (a *App) nappSave(host, actor string, r nappRow, sec map[string]string) error {
	spec, _ := json.Marshal(r)
	b, _ := json.Marshal(sec)
	enc, err := a.seal(b)
	if err != nil {
		return err
	}
	_, err = a.db.Exec(`INSERT INTO native_apps(host, id, spec, secrets_enc, created_by, created_at) VALUES(?,?,?,?,?,?)
		ON CONFLICT(host, id) DO UPDATE SET spec=excluded.spec, secrets_enc=excluded.secrets_enc`, host, r.ID, string(spec), enc, actor, time.Now().Unix())
	return err
}

func (a *App) nappRows(host string) []nappRow {
	out := []nappRow{}
	rows, err := a.db.Query(`SELECT spec FROM native_apps WHERE host=? ORDER BY id`, host)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		rows.Scan(&s)
		var r nappRow
		json.Unmarshal([]byte(s), &r)
		out = append(out, r)
	}
	return out
}

func randomSecret() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// nappAgentSpec: what the agent needs, templates filled in. withSources: (re)install the program.
func nappAgentSpec(m nativeapp.Manifest, r nappRow, sec map[string]string, withSources bool) map[string]any {
	dir := filepath.Join(nappRoot, m.ID)
	vars := map[string]string{"app": dir + "/app", "data": dir + "/data", "config": dir + "/config", "cache": dir + "/cache", "logs": dir + "/logs",
		"port": strconv.Itoa(r.Port), "url": r.URL}
	grants := []map[string]any{}
	for _, g := range r.Grants {
		grants = append(grants, map[string]any{"path": g.Path, "write": g.Write})
	}
	var files []map[string]any
	for _, f := range m.Files {
		one := nativeapp.Render(map[string]string{"p": f.Path, "c": f.Content}, vars)
		var patches []map[string]string
		for _, pt := range f.Patch {
			patches = append(patches, map[string]string{"regex": pt.Regex, "with": nativeapp.Render(map[string]string{"w": pt.With}, vars)["w"]})
		}
		files = append(files, map[string]any{"path": one["p"], "content": one["c"], "replace": f.Replace, "patch": patches})
	}
	var args []string
	for _, x := range m.Args {
		args = append(args, nativeapp.Render(map[string]string{"a": x}, vars)["a"])
	}
	spec := map[string]any{"id": m.ID, "version": m.Version, "exec": m.Exec, "args": args, "files": files, "env": nativeapp.Render(m.Env, vars),
		"secrets": sec, "packages": m.Packages, "port": r.Port, "lan": m.LAN, "grants": grants, "health": m.Port.Health}
	if withSources {
		spec["sources"] = m.Sources
	}
	return spec
}

type nappParams struct {
	ID       string      `json:"id"`
	Port     int         `json:"port"`
	Grants   []nappGrant `json:"grants"`
	URL      *string     `json:"url"`
	KeepData bool        `json:"keep_data"`
	Action   string      `json:"action"`
}

func (p *nappParams) clean() {
	for i := range p.Grants {
		p.Grants[i].Path = filepath.Clean(strings.TrimSpace(p.Grants[i].Path))
	}
}

// nappPermissions: the plan's lines, one per thing the app may do
func nappPermissions(m nativeapp.Manifest, r nappRow) []string {
	dir := filepath.Join(nappRoot, m.ID)
	out := []string{
		"user app-" + m.ID + " (no login), program in " + dir + "/app (read-only)",
		"writes only " + dir + "/{data,config,cache,logs}",
		"listens on 127.0.0.1:" + strconv.Itoa(r.Port) + map[bool]string{true: " and the LAN", false: " only"}[m.LAN],
	}
	for _, g := range r.Grants {
		out = append(out, map[bool]string{true: "reads and writes ", false: "reads "}[g.Write]+g.Path)
	}
	if len(m.Packages.DNF)+len(m.Packages.APT) > 0 {
		out = append(out, "system packages if missing: "+strings.Join(append(append([]string{}, m.Packages.DNF...), m.Packages.APT...), ", "))
	}
	return out
}

func (a *App) nappPortFree(host, id string, port int) bool {
	for _, r := range a.nappRows(host) {
		if r.ID != id && r.Port == port {
			return false
		}
	}
	return true
}

func init() {
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/hosts/{host}/store-apps", a.authed("store.install", func(w http.ResponseWriter, r *http.Request) {
			host := r.PathValue("host")
			var st struct {
				Items []struct {
					ID       string `json:"id"`
					Version  string `json:"version"`
					Active   string `json:"active"`
					MemBytes int64  `json:"mem_bytes"`
					Previous string `json:"previous"`
					DataSize int64  `json:"data_size"`
				} `json:"items"`
			}
			a.call(r.Context(), host, "GET", "/v1/native-apps", nil, &st)
			type inst struct {
				nappRow
				Active   string `json:"active"`
				MemBytes int64  `json:"mem_bytes"`
				Previous string `json:"previous,omitempty"`
				DataSize int64  `json:"data_size"`
				Dir      string `json:"dir"`
			}
			installed := []inst{}
			for _, row := range a.nappRows(host) {
				x := inst{nappRow: row, Active: "unknown", Dir: filepath.Join(nappRoot, row.ID)}
				for _, s := range st.Items {
					if s.ID == row.ID {
						x.Active, x.MemBytes, x.Previous, x.DataSize = s.Active, s.MemBytes, s.Previous, s.DataSize
					}
				}
				installed = append(installed, x)
			}
			writeJSON(w, 200, map[string]any{"catalog": nativeapp.Catalog(), "pointers": nativeapp.Pointers, "installed": installed, "root": nappRoot})
		}))
		// a secret the app was given (the admin token): super administrators only
		mux.HandleFunc("GET /api/v1/hosts/{host}/store-apps/{id}/secret/{key}", a.authed("settings.manage", func(w http.ResponseWriter, r *http.Request) {
			if currentUser(r).Role != RoleSuper {
				a.fail(w, r, errs.New(403, "auth.super_only"))
				return
			}
			_, sec, ok := a.nappGet(r.PathValue("host"), r.PathValue("id"))
			v, has := sec[r.PathValue("key")]
			if !ok || !has {
				a.fail(w, r, errs.New(404, "napp.not_installed"))
				return
			}
			writeJSON(w, 200, map[string]string{"value": v})
		}))
	})

	idProp := map[string]change.Prop{"id": {Type: "string"}}
	props := map[string]change.Prop{"id": {Type: "string"}, "port": {Type: "integer"},
		"grants": {Type: "array", Desc: "[{key, path, write}] folders outside the app it may use"},
		"url":    {Type: "string", Desc: "the address it is opened at (its site), e.g. https://vault.example.com"}}

	change.Register(change.Kind{
		Name: "napp.install", Perm: "store.install", Scope: "system:write", Title: "kind.napp.install", CLI: "berth app install {{.id}}", Heavy: true, MemMB: 150,
		Params: change.ParamSchema{Props: props, Required: []string{"id"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			a := svc(env)
			var p nappParams
			json.Unmarshal(raw, &p)
			p.clean()
			m, ok := nativeapp.Get(p.ID)
			if !ok {
				return change.Plan{}, errs.New(404, "napp.unknown", "id", p.ID)
			}
			if _, _, ok := a.nappGet(env.Host, p.ID); ok {
				return change.Plan{}, errs.New(409, "napp.installed", "name", m.Name)
			}
			r := nappRow{ID: m.ID, Version: m.Version, Port: p.Port, Grants: p.Grants}
			if r.Port == 0 {
				r.Port = m.Port.Default
			}
			if !a.nappPortFree(env.Host, m.ID, r.Port) {
				return change.Plan{}, errs.New(409, "napp.port_taken", "port", r.Port)
			}
			cmds := []string{}
			for _, s := range m.Sources {
				u := s.URL
				if u == "" {
					u = s.Registry + "/" + s.Repo + "@sha256:" + s.SHA256[:12] + "…"
				}
				cmds = append(cmds, "download "+u+" (sha256 pinned)")
			}
			cmds = append(cmds, nappPermissions(m, r)...)
			cmds = append(cmds, "systemd: berth-native-"+m.ID+".service (sandboxed, start at boot)")
			return change.Plan{Summary: "plan.napp.install", SummaryP: map[string]any{"name": m.Name, "version": m.Version}, Risk: change.RiskMedium, Undoable: true, Commands: cmds}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p nappParams
			json.Unmarshal(raw, &p)
			p.clean()
			m, _ := nativeapp.Get(p.ID)
			r := nappRow{ID: m.ID, Version: m.Version, Port: p.Port, Grants: p.Grants}
			if r.Port == 0 {
				r.Port = m.Port.Default
			}
			if p.URL != nil {
				r.URL = strings.TrimRight(*p.URL, "/")
			}
			sec := map[string]string{}
			for _, k := range m.SecretKeys {
				sec[k] = randomSecret()
			}
			if err := agentOp(env, "/v1/native-apps/install", nappAgentSpec(m, r, sec, true)); err != nil {
				return nil, nil, err
			}
			if err := a.nappSave(env.Host, env.ActorName, r, sec); err != nil {
				return nil, nil, err
			}
			u, _ := json.Marshal(map[string]any{"id": m.ID, "keep_data": false})
			return map[string]any{"id": m.ID, "port": r.Port}, &change.UndoRecipe{Kind: "napp.remove", Params: u}, nil
		},
	})

	change.Register(change.Kind{
		Name: "napp.set", Perm: "store.install", Scope: "system:write", Title: "kind.napp.set", CLI: "berth app set {{.id}}",
		Params: change.ParamSchema{Props: props, Required: []string{"id"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			a := svc(env)
			var p nappParams
			json.Unmarshal(raw, &p)
			p.clean()
			m, _ := nativeapp.Get(p.ID)
			old, _, ok := a.nappGet(env.Host, p.ID)
			if !ok {
				return change.Plan{}, errs.New(404, "napp.not_installed")
			}
			r := nappMerge(old, p)
			if !a.nappPortFree(env.Host, p.ID, r.Port) {
				return change.Plan{}, errs.New(409, "napp.port_taken", "port", r.Port)
			}
			cmds := nappPermissions(m, r)
			if r.Port != old.Port {
				cmds = append([]string{"port " + strconv.Itoa(old.Port) + " → " + strconv.Itoa(r.Port) + " (its site follows)"}, cmds...)
			}
			return change.Plan{Summary: "plan.napp.set", SummaryP: map[string]any{"name": m.Name}, Risk: change.RiskLow, Undoable: true, Commands: cmds}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p nappParams
			json.Unmarshal(raw, &p)
			p.clean()
			m, _ := nativeapp.Get(p.ID)
			old, sec, _ := a.nappGet(env.Host, p.ID)
			r := nappMerge(old, p)
			if err := agentOp(env, "/v1/native-apps/install", nappAgentSpec(m, r, sec, false)); err != nil {
				return nil, nil, err
			}
			a.nappSave(env.Host, env.ActorName, r, sec)
			if r.Port != old.Port { // after this change is done: its own change per site
				go a.nappMoveSites(env.Host, old.Port, r.Port)
			}
			u, _ := json.Marshal(map[string]any{"id": old.ID, "port": old.Port, "grants": old.Grants, "url": old.URL})
			return nil, &change.UndoRecipe{Kind: "napp.set", Params: u}, nil
		},
	})

	change.Register(change.Kind{
		Name: "napp.power", Perm: "store.install", Scope: "system:write", Title: "kind.napp.power", CLI: "berth app {{.action}} {{.id}}",
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "string"}, "action": {Type: "string", Enum: []string{"start", "stop", "restart"}}}, Required: []string{"id", "action"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p nappParams
			json.Unmarshal(raw, &p)
			m, _ := nativeapp.Get(p.ID)
			if _, _, ok := svc(env).nappGet(env.Host, p.ID); !ok {
				return change.Plan{}, errs.New(404, "napp.not_installed")
			}
			return change.Plan{Summary: "plan.napp." + p.Action, SummaryP: map[string]any{"name": m.Name}, Risk: change.RiskLow,
				Commands: []string{"systemctl " + p.Action + " berth-native-" + p.ID + ".service"}}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			var p nappParams
			json.Unmarshal(raw, &p)
			return nil, nil, svc(env).call(env.Ctx, env.Host, "POST", "/v1/native-apps/power", map[string]string{"id": p.ID, "action": p.Action}, nil)
		},
	})

	change.Register(change.Kind{
		Name: "napp.rollback", Perm: "store.install", Scope: "system:write", Title: "kind.napp.rollback", CLI: "berth app rollback {{.id}}",
		Params: change.ParamSchema{Props: idProp, Required: []string{"id"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p nappParams
			json.Unmarshal(raw, &p)
			m, _ := nativeapp.Get(p.ID)
			return change.Plan{Summary: "plan.napp.rollback", SummaryP: map[string]any{"name": m.Name}, Risk: change.RiskMedium}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			var p nappParams
			json.Unmarshal(raw, &p)
			return nil, nil, agentOp(env, "/v1/native-apps/rollback", map[string]string{"id": p.ID})
		},
	})

	change.Register(change.Kind{
		Name: "napp.remove", Perm: "store.install", Scope: "system:write", Title: "kind.napp.remove", CLI: "berth app remove {{.id}}", Heavy: true,
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "string"}, "keep_data": {Type: "boolean", Desc: "leave data/ and config/ where they are (default in the panel)"}}, Required: []string{"id"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p nappParams
			json.Unmarshal(raw, &p)
			m, _ := nativeapp.Get(p.ID)
			r, _, ok := svc(env).nappGet(env.Host, p.ID)
			if !ok {
				return change.Plan{}, errs.New(404, "napp.not_installed")
			}
			dir := filepath.Join(nappRoot, p.ID)
			cmds := []string{"systemctl disable --now berth-native-" + p.ID + ".service", "rm -r " + dir + "/{app,cache,logs}"}
			for _, g := range r.Grants {
				cmds = append(cmds, "setfacl -x app-"+p.ID+" "+g.Path+" (the folder itself stays)")
			}
			risk := change.RiskMedium
			if p.KeepData {
				cmds = append(cmds, "kept: "+dir+"/data, "+dir+"/config")
			} else {
				cmds = append(cmds, "rm -r "+dir+" (its data too)")
				risk = change.RiskHigh
			}
			return change.Plan{Summary: map[bool]string{true: "plan.napp.remove_keep", false: "plan.napp.remove"}[p.KeepData], SummaryP: map[string]any{"name": m.Name},
				Risk: risk, Undoable: p.KeepData, Commands: cmds}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p nappParams
			json.Unmarshal(raw, &p)
			r, _, _ := a.nappGet(env.Host, p.ID)
			if err := agentOp(env, "/v1/native-apps/remove", map[string]any{"id": p.ID, "keep_data": p.KeepData}); err != nil {
				return nil, nil, err
			}
			a.db.Exec(`DELETE FROM native_apps WHERE host=? AND id=?`, env.Host, p.ID)
			if !p.KeepData {
				return nil, nil, nil
			}
			u, _ := json.Marshal(map[string]any{"id": r.ID, "port": r.Port, "grants": r.Grants, "url": r.URL})
			return nil, &change.UndoRecipe{Kind: "napp.install", Params: u}, nil
		},
	})
}

func nappMerge(old nappRow, p nappParams) nappRow {
	r := old
	if p.Port > 0 {
		r.Port = p.Port
	}
	if p.Grants != nil {
		r.Grants = p.Grants
	}
	if p.URL != nil {
		r.URL = strings.TrimRight(*p.URL, "/")
	}
	sort.Slice(r.Grants, func(i, j int) bool { return r.Grants[i].Path < r.Grants[j].Path })
	return r
}

// nappMoveSites: sites that proxied to the app's old port follow it to the new one
func (a *App) nappMoveSites(host string, from, to int) {
	time.Sleep(2 * time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	sites, _ := a.sites(host)
	for _, s := range sites {
		if s.Target.Type != "address" {
			continue
		}
		moved := false
		for i, u := range s.Target.Upstreams {
			if u == "127.0.0.1:"+strconv.Itoa(from) || u == "localhost:"+strconv.Itoa(from) {
				s.Target.Upstreams[i] = "127.0.0.1:" + strconv.Itoa(to)
				moved = true
			}
		}
		if moved {
			b, _ := json.Marshal(s)
			if _, err := a.pipe.Run(ctx, change.Actor{Type: "system", ID: "napp", Name: "Berth", Via: "system", IP: "127.0.0.1"}, host, "site.update", b); err != nil {
				log.Printf("app port: site %s: %v", s.Primary(), err)
			}
		}
	}
}
