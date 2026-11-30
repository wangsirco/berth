package panel

// Ready-made protection people pick instead of building rules by hand. A preset is just a
// set of ordinary rules marked with where they came from, so they show up on the rules page,
// can be edited, and an object whose rules were changed afterwards says "customised".
//
// Machine presets (relaxed / standard / strict) set how Berth reacts; object presets
// (public site, personal site, private app, internal service, password manager, media
// server) set what an object lets in; attack presets say what to do in an attack.

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
)

var countryRe = regexp.MustCompile(`^[A-Z]{2}$`)

// presetRules: the rules an object preset adds (countries and fixed addresses as chosen).
func presetRules(id string, countries, ips []string) ([]SecRule, string, error) {
	where := []string{"lan", "trusted"}
	for _, c := range countries {
		where = append(where, "country:"+strings.ToUpper(c))
	}
	where = append(where, ips...)
	rule := func(kind string, spec SecSpec) SecRule {
		return SecRule{Scope: scopeObject, Kind: kind, Spec: spec, Origin: "preset:" + id}
	}
	switch id {
	case "public_site":
		return []SecRule{
			rule("waf", SecSpec{WAFMode: "block", Paranoia: 1}),
			rule("client", SecSpec{DenyKinds: []string{"scanner"}}),
		}, "public", nil
	case "personal_site":
		return []SecRule{
			rule("waf", SecSpec{WAFMode: "block", Paranoia: 1}),
			rule("client", SecSpec{DenyKinds: []string{"scanner"}}),
			rule("rate", SecSpec{Requests: 120, Window: 60}),
		}, "normal", nil
	case "private_app":
		if len(countries) == 0 && len(ips) == 0 {
			return nil, "", errs.New(400, "sec.preset_needs_where")
		}
		return []SecRule{
			rule("source", SecSpec{Allow: where}),
			rule("client", SecSpec{DenyKinds: []string{"scanner", "tool", "ai"}}),
			rule("rate", SecSpec{Requests: 300, Window: 60}),
		}, "private", nil
	case "internal":
		return []SecRule{rule("source", SecSpec{Allow: append([]string{"lan", "trusted"}, ips...)})}, "private", nil
	case "password_manager":
		// three locks: official Bitwarden apps (and the web vault in a browser), only from
		// the chosen places, and the admin page only from the LAN and the trusted list
		if len(countries) == 0 && len(ips) == 0 {
			return nil, "", errs.New(400, "sec.preset_needs_where")
		}
		return []SecRule{
			rule("client", SecSpec{Clients: []string{"bitwarden", "browser"}, BWNames: []string{"web", "browser", "desktop", "mobile"}}),
			rule("source", SecSpec{Allow: where}),
			rule("path", SecSpec{Path: "/admin", Allow: []string{"lan", "trusted"}}),
			rule("ban", SecSpec{BanScore: 60}),
			rule("rate", SecSpec{Requests: 300, Window: 60}),
		}, "private", nil
	case "media_server":
		r := []SecRule{rule("client", SecSpec{Clients: []string{"jellyfin", "browser"}})}
		if len(countries) > 0 || len(ips) > 0 {
			r = append(r, rule("source", SecSpec{Allow: where}))
		}
		return r, "normal", nil
	case "none":
		return nil, "normal", nil
	}
	return nil, "", errs.New(404, "sec.no_preset", "preset", id)
}

var objectPresets = []string{"public_site", "personal_site", "private_app", "internal", "password_manager", "media_server"}

// machinePreset: the settings each machine preset stands for.
func machinePreset(id string) (map[string]string, bool) {
	switch id {
	case "relaxed":
		return map[string]string{"security.autoban": "0", "security.stranger_all": "0", "security.attack_preset": "notify", "security.ban_score": "85"}, true
	case "standard":
		return map[string]string{"security.autoban": "1", "security.stranger_all": "0", "security.attack_preset": "tighten", "security.ban_score": "85"}, true
	case "strict":
		return map[string]string{"security.autoban": "1", "security.stranger_all": "1", "security.attack_preset": "tighten", "security.ban_score": "70"}, true
	}
	return nil, false
}

// applyObjectPreset swaps an object's preset rules for the new preset's (rules the person
// wrote by hand stay), after the same checks as saving a rule.
func (a *App) applyObjectPreset(env change.Env, object, preset string, countries, ips []string, confirmSelf, dry bool) ([]SecRule, error) {
	for _, c := range countries {
		if !countryRe.MatchString(strings.ToUpper(c)) {
			return nil, errs.New(400, "sec.bad_item", "item", c)
		}
	}
	for _, ip := range ips {
		if len(parseNets([]string{ip})) != 1 {
			return nil, errs.New(400, "sec.bad_item", "item", ip)
		}
	}
	add, sens, err := presetRules(preset, countries, ips)
	if err != nil {
		return nil, err
	}
	all := a.secRules(env.Host)
	var keep, old []SecRule
	for _, r := range all {
		if r.Scope == scopeObject && r.Target == object && strings.HasPrefix(r.Origin, "preset:") {
			old = append(old, r)
			continue
		}
		keep = append(keep, r)
	}
	next := append([]SecRule{}, keep...)
	for i := range add {
		add[i].Target = object
		add[i].ID = int64(-1 - i)
		next = append(next, add[i])
	}
	res := a.secCheck(env.Host, env.ActorIP, next, a.secExceptions(env.Host), func(o string, _ Effective) bool { return o == object })
	if err := secGate(res, a.secProblems(env.Host, all, a.secExceptions(env.Host)), confirmSelf); err != nil {
		return nil, err
	}
	if dry {
		return old, nil
	}
	for _, r := range old {
		a.db.Exec(`DELETE FROM sec_rules WHERE id=?`, r.ID)
	}
	for _, r := range add {
		r.ID = 0
		a.saveRule(env.Host, r, env.ActorName)
	}
	meta := a.secMeta(env.Host)[object]
	tags, _ := json.Marshal(append([]string{}, meta.Tags...))
	a.db.Exec(`INSERT INTO sec_objects(host, object, tags, sensitivity, preset, learn_from) VALUES(?,?,?,?,?,strftime('%s','now'))
		ON CONFLICT(host, object) DO UPDATE SET sensitivity=excluded.sensitivity, preset=excluded.preset`, env.Host, object, string(tags), sens, preset)
	return old, a.secApply(env)
}

func init() {
	type presetIn struct {
		Object      string   `json:"object"`
		Preset      string   `json:"preset"`
		Countries   []string `json:"countries"`
		IPs         []string `json:"ips"`
		ConfirmSelf bool     `json:"confirm_self"`
	}
	change.Register(change.Kind{
		Name: "sec.preset.apply", Perm: "network.manage", Scope: "system:write", Title: "kind.sec.preset.apply",
		Params: change.ParamSchema{Props: map[string]change.Prop{
			"object":    {Type: "string", Desc: "object id (site:<id>); empty for a machine preset"},
			"preset":    {Type: "string", Desc: "machine: relaxed | standard | strict; object: public_site | personal_site | private_app | internal | password_manager | media_server | none; attack: attack:notify | attack:tighten | attack:tighten_cf"},
			"countries": {Type: "array", Desc: "two-letter country codes allowed (private app, password manager, media server)"},
			"ips":       {Type: "array", Desc: "fixed addresses allowed as well"}, "confirm_self": {Type: "boolean"}}, Required: []string{"preset"}},
		CLI: "berth security preset {{.preset}} {{.object}}",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			a := svc(env)
			var p presetIn
			json.Unmarshal(raw, &p)
			switch {
			case strings.HasPrefix(p.Preset, "attack:"):
				switch strings.TrimPrefix(p.Preset, "attack:") {
				case "notify", "tighten", "tighten_cf", "off":
				default:
					return change.Plan{}, errs.New(404, "sec.no_preset", "preset", p.Preset)
				}
			case p.Object == "":
				if _, ok := machinePreset(p.Preset); !ok {
					return change.Plan{}, errs.New(404, "sec.no_preset", "preset", p.Preset)
				}
			default:
				if !objectIDRe.MatchString(p.Object) {
					return change.Plan{}, errs.New(400, "sec.bad_object", "object", p.Object)
				}
				if _, err := a.applyObjectPreset(env, p.Object, p.Preset, p.Countries, p.IPs, p.ConfirmSelf, true); err != nil {
					return change.Plan{}, err
				}
			}
			return change.Plan{Summary: "plan.sec.preset.apply", SummaryP: map[string]any{"preset": p.Preset, "object": firstNonEmpty(p.Object, "machine"),
				"countries": strings.Join(p.Countries, ", ")}, Risk: change.RiskMedium, Undoable: true}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p presetIn
			json.Unmarshal(raw, &p)
			if strings.HasPrefix(p.Preset, "attack:") {
				was := firstNonEmpty(a.setting("security.attack_preset"), "tighten")
				a.setSetting("security.attack_preset", strings.TrimPrefix(p.Preset, "attack:"))
				return nil, &change.UndoRecipe{Kind: "sec.preset.apply", Params: mustJSON(map[string]any{"preset": "attack:" + was})}, nil
			}
			if p.Object == "" {
				vals, _ := machinePreset(p.Preset)
				was := firstNonEmpty(a.setting("security.machine_preset"), "standard")
				for k, v := range vals {
					a.setSetting(k, v)
				}
				a.setSetting("security.machine_preset", p.Preset)
				// strict also refuses scanners on every object
				if p.Preset == "strict" {
					a.saveRule(env.Host, SecRule{Scope: scopeMachine, Kind: "client", Spec: SecSpec{DenyKinds: []string{"scanner"}}, Origin: "preset:strict"}, env.ActorName)
				} else {
					a.db.Exec(`DELETE FROM sec_rules WHERE host=? AND origin='preset:strict'`, env.Host)
				}
				a.secApply(env)
				return nil, &change.UndoRecipe{Kind: "sec.preset.apply", Params: mustJSON(map[string]any{"preset": was})}, nil
			}
			oldPreset := a.secMeta(env.Host)[p.Object]
			old, err := a.applyObjectPreset(env, p.Object, p.Preset, p.Countries, p.IPs, p.ConfirmSelf, false)
			if err != nil {
				return nil, nil, err
			}
			if old == nil {
				old = []SecRule{}
			}
			return nil, &change.UndoRecipe{Kind: "sec.rules.restore", Params: mustJSON(map[string]any{"object": p.Object, "rules": old,
				"preset": oldPreset.Preset, "sensitivity": firstNonEmpty(oldPreset.Sensitivity, "normal")})}, nil
		},
	})
	// undo of an object preset: put back the preset rules it had before
	change.Register(change.Kind{
		Name: "sec.rules.restore", Perm: "network.manage", Scope: "system:write", Title: "kind.sec.rules.restore",
		Params: change.ParamSchema{Props: map[string]change.Prop{"object": {Type: "string"}, "rules": {Type: "array"}, "preset": {Type: "string"}, "sensitivity": {Type: "string"}},
			Required: []string{"object", "rules"}},
		CLI: "berth security restore {{.object}}",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p struct{ Object string }
			json.Unmarshal(raw, &p)
			return change.Plan{Summary: "plan.sec.rules.restore", SummaryP: map[string]any{"object": p.Object}, Risk: change.RiskMedium}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct {
				Object      string
				Rules       []SecRule
				Preset      string
				Sensitivity string
			}
			json.Unmarshal(raw, &p)
			a.db.Exec(`DELETE FROM sec_rules WHERE host=? AND scope='object' AND target=? AND origin LIKE 'preset:%'`, env.Host, p.Object)
			for _, r := range p.Rules {
				a.saveRule(env.Host, r, env.ActorName)
			}
			a.db.Exec(`UPDATE sec_objects SET preset=?, sensitivity=? WHERE host=? AND object=?`, p.Preset, firstNonEmpty(p.Sensitivity, "normal"), env.Host, p.Object)
			return nil, nil, a.secApply(env)
		},
	})
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/security/presets", a.authed("network.view", func(w http.ResponseWriter, r *http.Request) {
			type pr struct {
				ID    string    `json:"id"`
				Rules []SecRule `json:"rules"`
				Sens  string    `json:"sensitivity"`
				Where bool      `json:"needs_where"` // asks for countries or addresses
			}
			out := []pr{}
			for _, id := range objectPresets {
				rs, sens, err := presetRules(id, []string{"XX"}, nil)
				_, _, err2 := presetRules(id, nil, nil)
				if err != nil {
					continue
				}
				out = append(out, pr{ID: id, Rules: rs, Sens: sens, Where: err2 != nil})
			}
			writeJSON(w, 200, map[string]any{"objects": out, "machine": firstNonEmpty(a.setting("security.machine_preset"), "standard"),
				"attack": firstNonEmpty(a.setting("security.attack_preset"), "tighten"), "home_country": a.homeCountry()})
		}))
	})
}

// homeCountry: where the panel's administrators usually sign in from (a sensible default
// for "only from my country").
func (a *App) homeCountry() string {
	if c := a.setting("security.home_country"); c != "" {
		return c
	}
	counts := map[string]int{}
	for _, ip := range a.adminIPs() {
		if p := parseNets([]string{ip}); len(p) == 1 && !inNets(p[0].IP, privateNets) {
			if c := a.cachedCountry(p[0].IP); c != "" {
				counts[c]++
			}
		}
	}
	best, n := "", 0
	for c, k := range counts {
		if k > n {
			best, n = c, k
		}
	}
	return best
}

// security settings people adjust on the security page
var secSettingKeys = map[string]*regexp.Regexp{
	"security.quiet":         regexp.MustCompile(`^$|^\d{2}:\d{2}-\d{2}:\d{2}$`),
	"security.learn_days":    regexp.MustCompile(`^[1-7]$`),
	"security.attack_factor": regexp.MustCompile(`^([2-9]|1\d|20)$`),
	"security.home_country":  regexp.MustCompile(`^$|^[A-Z]{2}$`),
	"security.autoban":       regexp.MustCompile(`^[01]$`),
	"security.stranger_all":  regexp.MustCompile(`^[01]$`),
	"security.sources":       regexp.MustCompile(`^[01]$`),
}

func init() {
	change.Register(change.Kind{
		Name: "sec.settings.set", Perm: "network.manage", Scope: "system:write", Title: "kind.sec.settings.set",
		Params: change.ParamSchema{Props: map[string]change.Prop{"values": {Type: "object", Desc: "security.quiet (HH:MM-HH:MM), security.learn_days (1-7), security.attack_factor (2-20), security.home_country, security.autoban, security.stranger_all, security.sources (0/1)"}},
			Required: []string{"values"}},
		CLI: "berth security settings",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p struct{ Values map[string]string }
			json.Unmarshal(raw, &p)
			var keys []string
			for k, v := range p.Values {
				re, ok := secSettingKeys[k]
				if !ok || !re.MatchString(v) {
					return change.Plan{}, errs.New(400, "params.invalid", "name", k)
				}
				keys = append(keys, k)
			}
			return change.Plan{Summary: "plan.sec.settings.set", SummaryP: map[string]any{"keys": strings.Join(keys, ", ")}, Risk: change.RiskLow, Undoable: true}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ Values map[string]string }
			json.Unmarshal(raw, &p)
			old := map[string]string{}
			for k, v := range p.Values {
				old[k] = a.setting(k)
				a.setSetting(k, v)
			}
			return nil, &change.UndoRecipe{Kind: "sec.settings.set", Params: mustJSON(map[string]any{"values": old})}, nil
		},
	})
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/security/settings", a.authed("network.view", func(w http.ResponseWriter, r *http.Request) {
			out := map[string]string{}
			for k := range secSettingKeys {
				out[k] = a.setting(k)
			}
			out["security.learn_days"] = strconv.Itoa(a.learnDays())
			out["security.attack_factor"] = strconv.Itoa(max(a.settingInt("security.attack_factor", 5), 2))
			if out["security.autoban"] == "" {
				out["security.autoban"] = "1"
			}
			if out["security.sources"] == "" {
				out["security.sources"] = "1"
			}
			if out["security.ban_score"] == "" {
				out["security.ban_score"] = "85"
			}
			out["security.home_country"] = a.homeCountry()
			writeJSON(w, 200, out)
		}))
	})
}
