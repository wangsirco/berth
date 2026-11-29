package panel

// Keeping store apps current. Berth publishes a signed "app catalog" (made each day by
// scripts/appcatalog from the projects' official releases). Every few hours the panel
// fetches it, checks Berth's signature, refuses an older catalog than the one it has, and
// offers the newer versions in the store. Nothing is installed without a person's click:
// an update installs the new version beside the old one and puts the old one back if it
// does not start.
//
// Also here: third-party apps people add in developer mode (with their signature and
// publisher certificate), and the store's settings.

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
	"github.com/wangsirco/berth/internal/nativeapp"
	"github.com/wangsirco/berth/internal/trust"
)

const defaultCatalogURL = "https://github.com/wangsirco/berth/releases/download/app-catalog/catalog.json"

type nappCatalog struct {
	Serial    int64                         `json:"serial"`
	Generated int64                         `json:"generated"`
	Apps      map[string]nativeapp.Override `json:"apps"`
}

func (a *App) catalogHours() int { return min(max(a.settingInt("store.catalog_hours", 6), 1), 24) }

// checkCatalog verifies a catalog and its signature; older serials are refused.
func checkCatalog(body []byte, sig string, haveSerial int64) (*nappCatalog, error) {
	if !trust.Verify(body, sig, trust.OfficialCatalogKey) && !trust.Verify(body, sig, trust.OfficialReleaseKey) {
		return nil, errs.New(502, "store.catalog_bad_signature")
	}
	var c nappCatalog
	if err := json.Unmarshal(body, &c); err != nil {
		return nil, errs.New(502, "store.catalog_unreadable")
	}
	if c.Serial < haveSerial {
		return nil, errs.New(502, "store.catalog_older", "serial", c.Serial, "have", haveSerial)
	}
	return &c, nil
}

// loadCatalog applies the catalog kept from the last check (at start-up).
func (a *App) loadCatalog() {
	body := a.setting("store.catalog")
	if body == "" {
		return
	}
	var c nappCatalog
	if json.Unmarshal([]byte(body), &c) == nil {
		nativeapp.SetOverrides(c.Apps)
	}
}

func fetchText(ctx context.Context, u string) ([]byte, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	req.Header.Set("User-Agent", "berth")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errs.New(502, "store.catalog_http", "status", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

// refreshCatalog fetches, checks and applies the catalog; it remembers when and how it went.
func (a *App) refreshCatalog(ctx context.Context) error {
	c, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	u := firstNonEmpty(a.setting("store.catalog_url"), defaultCatalogURL)
	a.setSetting("store.catalog_checked_at", strconv.FormatInt(time.Now().Unix(), 10))
	fail := func(err error) error {
		e := errs.From(err)
		b, _ := json.Marshal(map[string]any{"code": e.Code, "params": e.Params})
		a.setSetting("store.catalog_error", string(b))
		return err
	}
	body, err := fetchText(c, u)
	if err != nil && errs.From(err).Code == "store.catalog_http" && errs.From(err).Params["status"] == 404 {
		// nothing published yet (or not any more): the built-in versions stay; not a fault
		b, _ := json.Marshal(map[string]any{"code": "store.catalog_none"})
		a.setSetting("store.catalog_error", string(b))
		return nil
	}
	if err != nil {
		return fail(err)
	}
	sig, err := fetchText(c, u+".sig")
	if err != nil {
		return fail(err)
	}
	have, _ := strconv.ParseInt(a.setting("store.catalog_serial"), 10, 64)
	cat, err := checkCatalog(body, string(sig), have)
	if err != nil {
		return fail(err)
	}
	nativeapp.SetOverrides(cat.Apps)
	a.setSetting("store.catalog", string(body))
	a.setSetting("store.catalog_serial", strconv.FormatInt(cat.Serial, 10))
	a.setSetting("store.catalog_error", "")
	a.notifyAppUpdates()
	return nil
}

// notifyAppUpdates: one notice per installed app and new version.
func (a *App) notifyAppUpdates() {
	r, ok := a.alertRule("app_update")
	if !ok {
		return
	}
	for _, h := range a.connectedHosts() {
		for _, row := range a.nappRows(h) {
			m, ok := nativeapp.Get(row.ID)
			if !ok || !nativeapp.Newer(m.Version, row.Version) {
				continue
			}
			key := "store.update_notified." + h + "." + row.ID
			if a.setting(key) == m.Version {
				continue
			}
			a.setSetting(key, m.Version)
			a.once(r, h+"|"+row.ID+"|"+m.Version, h, map[string]any{"name": m.Name, "from": row.Version, "to": m.Version})
		}
	}
}

func (a *App) catalogLoop(ctx context.Context) {
	a.loadCatalog()
	a.loadThirdParty()
	time.Sleep(30 * time.Second)
	for {
		last, _ := strconv.ParseInt(a.setting("store.catalog_checked_at"), 10, 64)
		if time.Since(time.Unix(last, 0)) >= time.Duration(a.catalogHours())*time.Hour {
			func() {
				defer func() { // a fault here must never take the panel down
					if r := recover(); r != nil {
						log.Printf("app catalog: %v", r)
					}
				}()
				if err := a.refreshCatalog(ctx); err != nil {
					log.Printf("app catalog: %v", err)
				}
			}()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Minute):
		}
	}
}

// ---- third-party apps (developer mode) ----

type thirdPartyRow struct {
	ID       string `json:"id"`
	Manifest string `json:"-"`
	Signer   string `json:"-"`
	Sig      string `json:"-"`
	Cert     string `json:"-"`
	AddedBy  string `json:"added_by"`
	AddedAt  int64  `json:"added_at"`
}

// assessManifest: who stands behind a third-party manifest. signature is the .sig file made
// by `berth trust sign-app` (public key, then signature); cert the optional .cert file.
func assessManifest(manifest []byte, signature, cert string) (trust.Level, string, string) {
	lines := strings.Fields(signature)
	if len(lines) < 2 {
		return trust.Level{Level: "unsigned"}, "", ""
	}
	pub, sig := lines[0], lines[1]
	var c *trust.SignedCertificate
	if strings.TrimSpace(cert) != "" {
		var sc trust.SignedCertificate
		if json.Unmarshal([]byte(cert), &sc) == nil {
			c = &sc
		}
	}
	return trust.Assess(pub, trust.Verify(manifest, sig, pub), c, "app"), pub, sig
}

func (a *App) loadThirdParty() {
	rows, err := a.db.Query(`SELECT manifest, sig, signer, cert FROM store_third_party ORDER BY id`)
	if err != nil {
		return
	}
	defer rows.Close()
	var l []nativeapp.Manifest
	for rows.Next() {
		var man, sig, signer, cert string
		rows.Scan(&man, &sig, &signer, &cert)
		m, err := nativeapp.Parse([]byte(man))
		if err != nil {
			continue
		}
		lv, _, _ := assessManifest([]byte(man), signer+"\n"+sig, cert)
		m.Trust = &lv
		l = append(l, m)
	}
	nativeapp.SetThirdParty(l)
}

func init() {
	change.Register(change.Kind{
		Name: "napp.upgrade", Perm: "store.install", Scope: "system:write", Title: "kind.napp.upgrade", CLI: "berth app upgrade {{.id}}",
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "string"}}, Required: []string{"id"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			a := svc(env)
			var p struct{ ID string }
			json.Unmarshal(raw, &p)
			r, _, ok := a.nappGet(env.Host, p.ID)
			if !ok {
				return change.Plan{}, errs.New(404, "napp.not_installed")
			}
			m, ok := nativeapp.Get(p.ID)
			if !ok || !nativeapp.Newer(m.Version, r.Version) {
				return change.Plan{}, errs.New(409, "napp.up_to_date", "version", r.Version)
			}
			cmds := []string{}
			for _, s := range m.Sources {
				u := s.URL
				if u == "" {
					u = s.Registry + "/" + s.Repo + "@sha256:" + s.SHA256[:12] + "…"
				}
				cmds = append(cmds, "download "+u+" (sha256 pinned)")
			}
			cmds = append(cmds, "start "+m.Version+" beside "+r.Version+"; if it does not answer, "+r.Version+" comes back")
			return change.Plan{Summary: "plan.napp.upgrade", SummaryP: map[string]any{"name": m.Name, "from": r.Version, "to": m.Version, "origin": m.Origin},
				Risk: change.RiskMedium, Undoable: true, Commands: cmds}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ ID string }
			json.Unmarshal(raw, &p)
			r, sec, ok := a.nappGet(env.Host, p.ID)
			if !ok {
				return nil, nil, errs.New(404, "napp.not_installed")
			}
			m, _ := nativeapp.Get(p.ID)
			from := r.Version
			for _, k := range m.SecretKeys { // a new version may ask for a secret the old one did not
				if _, has := sec[k]; !has {
					sec[k] = randomSecret()
				}
			}
			if err := agentOp(env, "/v1/native-apps/install", nappAgentSpec(m, r, sec, true)); err != nil {
				return nil, nil, err
			}
			r.Version = m.Version
			if err := a.nappSave(env.Host, env.ActorName, r, sec); err != nil {
				return nil, nil, err
			}
			return map[string]any{"id": m.ID, "from": from, "to": m.Version}, &change.UndoRecipe{Kind: "napp.rollback", Params: mustJSON(map[string]any{"id": m.ID})}, nil
		},
	})
	change.Register(change.Kind{
		Name: "store.settings.set", Perm: "settings.manage", Scope: "system:write", Title: "kind.store.settings.set", CLI: "berth store settings",
		Params: change.ParamSchema{Props: map[string]change.Prop{"developer_mode": {Type: "boolean", Desc: "allow store apps nobody vouches for (unsigned)"},
			"catalog_hours": {Type: "integer", Desc: "how often to check for app updates, 1-24 hours"}}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p struct {
				DeveloperMode *bool `json:"developer_mode"`
				CatalogHours  *int  `json:"catalog_hours"`
			}
			json.Unmarshal(raw, &p)
			if p.CatalogHours != nil && (*p.CatalogHours < 1 || *p.CatalogHours > 24) {
				return change.Plan{}, errs.New(400, "store.bad_hours")
			}
			risk := change.RiskLow
			if p.DeveloperMode != nil && *p.DeveloperMode {
				risk = change.RiskHigh
			}
			return change.Plan{Summary: "plan.store.settings.set", SummaryP: map[string]any{"dev": p.DeveloperMode != nil && *p.DeveloperMode}, Risk: risk, Undoable: true}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct {
				DeveloperMode *bool `json:"developer_mode"`
				CatalogHours  *int  `json:"catalog_hours"`
			}
			json.Unmarshal(raw, &p)
			undo := map[string]any{"developer_mode": a.setting("store.developer_mode") == "1", "catalog_hours": a.catalogHours()}
			if p.DeveloperMode != nil {
				a.setSetting("store.developer_mode", map[bool]string{true: "1", false: ""}[*p.DeveloperMode])
			}
			if p.CatalogHours != nil {
				a.setSetting("store.catalog_hours", strconv.Itoa(*p.CatalogHours))
			}
			return nil, &change.UndoRecipe{Kind: "store.settings.set", Params: mustJSON(undo)}, nil
		},
	})
	type tpIn struct {
		Manifest  string `json:"manifest"`
		Signature string `json:"signature"`
		Cert      string `json:"cert"`
	}
	tpPlan := func(env change.Env, raw json.RawMessage) (nativeapp.Manifest, trust.Level, string, string, error) {
		a := svc(env)
		var p tpIn
		json.Unmarshal(raw, &p)
		m, err := nativeapp.Parse([]byte(p.Manifest))
		if err != nil {
			return m, trust.Level{}, "", "", errs.New(400, "store.bad_manifest", "detail", err.Error())
		}
		if _, ok := nativeapp.Builtin(m.ID); ok {
			return m, trust.Level{}, "", "", errs.New(409, "store.id_taken", "id", m.ID)
		}
		lv, pub, sig := assessManifest([]byte(p.Manifest), p.Signature, p.Cert)
		switch {
		case lv.Level == "invalid":
			return m, lv, "", "", errs.New(403, "store.bad_signature")
		case trust.Impersonates(m.ID, m.Name, lv):
			return m, lv, "", "", errs.New(403, "plugin.impersonation")
		case lv.Level == "unsigned" && a.setting("store.developer_mode") != "1":
			return m, lv, "", "", errs.New(403, "store.dev_mode_needed")
		}
		return m, lv, pub, sig, nil
	}
	change.Register(change.Kind{
		Name: "napp.thirdparty.add", Perm: "settings.manage", Scope: "system:write", Title: "kind.napp.thirdparty.add", CLI: "berth store add-app <manifest.yaml>",
		Params: change.ParamSchema{Props: map[string]change.Prop{"manifest": {Type: "string", Desc: "the app manifest (YAML)"},
			"signature": {Type: "string", Desc: "the .sig made by `berth trust sign-app` (public key, then signature)"},
			"cert": {Type: "string", Desc: "the publisher certificate, if any"}}, Required: []string{"manifest"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			m, lv, _, _, err := tpPlan(env, raw)
			if err != nil {
				return change.Plan{}, err
			}
			risk := change.RiskHigh
			if lv.Level == "verified" || lv.Level == "official" {
				risk = change.RiskMedium
			}
			return change.Plan{Summary: "plan.napp.thirdparty.add", SummaryP: map[string]any{"name": m.Name, "level": lv.Level, "publisher": lv.Publisher, "fingerprint": lv.Fingerprint},
				Risk: risk, Undoable: true}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			m, _, pub, sig, err := tpPlan(env, raw)
			if err != nil {
				return nil, nil, err
			}
			var p tpIn
			json.Unmarshal(raw, &p)
			a.db.Exec(`INSERT INTO store_third_party(id, manifest, signer, sig, cert, added_by, added_at) VALUES(?,?,?,?,?,?,?)
				ON CONFLICT(id) DO UPDATE SET manifest=excluded.manifest, signer=excluded.signer, sig=excluded.sig, cert=excluded.cert`,
				m.ID, p.Manifest, pub, sig, p.Cert, env.ActorName, time.Now().Unix())
			a.loadThirdParty()
			return map[string]any{"id": m.ID}, &change.UndoRecipe{Kind: "napp.thirdparty.remove", Params: mustJSON(map[string]any{"id": m.ID})}, nil
		},
	})
	change.Register(change.Kind{
		Name: "napp.thirdparty.remove", Perm: "settings.manage", Scope: "system:write", Title: "kind.napp.thirdparty.remove", CLI: "berth store remove-app {{.id}}",
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "string"}}, Required: []string{"id"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			a := svc(env)
			var p struct{ ID string }
			json.Unmarshal(raw, &p)
			for _, h := range a.connectedHosts() {
				if _, _, ok := a.nappGet(h, p.ID); ok {
					return change.Plan{}, errs.New(409, "store.still_installed")
				}
			}
			return change.Plan{Summary: "plan.napp.thirdparty.remove", SummaryP: map[string]any{"id": p.ID}, Risk: change.RiskLow}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ ID string }
			json.Unmarshal(raw, &p)
			a.db.Exec(`DELETE FROM store_third_party WHERE id=?`, p.ID)
			a.loadThirdParty()
			return nil, nil, nil
		},
	})
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/store-apps/catalog", a.authed("store.install", func(w http.ResponseWriter, r *http.Request) {
			checked, _ := strconv.ParseInt(a.setting("store.catalog_checked_at"), 10, 64)
			serial, _ := strconv.ParseInt(a.setting("store.catalog_serial"), 10, 64)
			var e struct {
				Code   string         `json:"code"`
				Params map[string]any `json:"params"`
			}
			msg := ""
			if json.Unmarshal([]byte(a.setting("store.catalog_error")), &e) == nil && e.Code != "" {
				msg = T(a.locale(r), e.Code, e.Params)
			}
			writeJSON(w, 200, map[string]any{"checked_at": checked, "serial": serial, "error": msg, "error_code": e.Code,
				"hours": a.catalogHours(), "developer_mode": a.setting("store.developer_mode") == "1",
				"key": trust.Fingerprint(trust.OfficialCatalogKey)})
		}))
		mux.HandleFunc("POST /api/v1/store-apps/catalog/check", a.authed("store.install", func(w http.ResponseWriter, r *http.Request) {
			if err := a.refreshCatalog(r.Context()); err != nil {
				a.fail(w, r, err)
				return
			}
			writeJSON(w, 200, map[string]bool{"ok": true})
		}))
	})
}

// imageUpdatesLoop: every few hours, ask each host whether its running containers have
// newer images, and say so once per image version (the Updates tab does the updating).
func (a *App) imageUpdatesLoop(ctx context.Context) {
	time.Sleep(2 * time.Minute)
	for {
		for _, h := range a.connectedHosts() {
			c, cancel := context.WithTimeout(ctx, 5*time.Minute)
			var got struct {
				Items []struct {
					Container string `json:"container"`
					Project   string `json:"project"`
					Image     string `json:"image"`
					Latest    string `json:"latest"`
					Update    bool   `json:"update"`
				} `json:"items"`
			}
			// a cached answer younger than 6 hours is fine (the agent refreshes it itself)
			if err := a.call(c, h, "GET", "/v1/docker/updates", nil, &got); err == nil {
				if r, ok := a.alertRule("image_update"); ok {
					for _, u := range got.Items {
						if !u.Update || u.Latest == "" {
							continue
						}
						key := "containers.update_notified." + h + "." + u.Image
						if a.setting(key) == u.Latest {
							continue
						}
						a.setSetting(key, u.Latest)
						a.once(r, h+"|"+u.Image+"|"+u.Latest, h, map[string]any{"image": u.Image, "container": u.Container, "project": u.Project})
					}
				}
			}
			cancel()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(a.catalogHours()) * time.Hour):
		}
	}
}
