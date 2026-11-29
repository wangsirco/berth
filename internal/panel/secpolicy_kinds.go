package panel

// Changes to the security rules. Every save is checked first: a set of rules nobody can
// get through is refused; one that would have refused an administrator's own recent
// address needs an explicit confirmation; a rule that repeats a broader one is reported.

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
)

var secKinds = map[string]bool{"source": true, "client": true, "path": true, "rate": true, "waf": true, "ban": true}
var tagNameRe = regexp.MustCompile(`^[\p{L}\p{N} _.-]{1,32}$`)
var objectIDRe = regexp.MustCompile(`^(panel|ssh|site:\d+|port:(tcp|udp)/\d{1,5})$`)

// adminIPs: addresses administrators signed in from in the last 30 days.
func (a *App) adminIPs() []string {
	var out []string
	rows, err := a.db.Query(`SELECT DISTINCT ip FROM logins WHERE ok=1 AND ts > ?`, time.Now().AddDate(0, 0, -30).Unix())
	if err != nil {
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		var ip string
		rows.Scan(&ip)
		out = append(out, ip)
	}
	return out
}

// recentHits: what visited an object in the last 7 days (one entry per address).
func (a *App) recentHits(host, object string) []secReq {
	rows, err := a.db.Query(`SELECT ip, MAX(client), MAX(kind), MAX(country) FROM sec_hits WHERE host=? AND object=? AND minute > ? GROUP BY ip LIMIT 5000`,
		host, object, time.Now().AddDate(0, 0, -7).Unix())
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []secReq
	for rows.Next() {
		var ip, client, kind, country string
		rows.Scan(&ip, &client, &kind, &country)
		if p := net.ParseIP(ip); p != nil {
			out = append(out, secReq{IP: p, Client: client, Kind: kind, Country: country, Path: "/"})
		}
	}
	return out
}

func (a *App) validRule(host string, r *SecRule) error {
	switch r.Scope {
	case scopeMachine:
		r.Target = ""
	case scopeTag:
		var n int
		a.db.QueryRow(`SELECT COUNT(*) FROM sec_tags WHERE name=?`, r.Target).Scan(&n)
		if n == 0 {
			return errs.New(404, "sec.no_tag", "name", r.Target)
		}
	case scopeObject:
		if !objectIDRe.MatchString(r.Target) {
			return errs.New(400, "sec.bad_object", "object", r.Target)
		}
	default:
		return errs.New(400, "params.enum", "name", "scope", "allowed", "machine, tag, object")
	}
	if !secKinds[r.Kind] {
		return errs.New(400, "params.enum", "name", "kind", "allowed", "source, client, path, rate, waf, ban")
	}
	s := &r.Spec
	for _, l := range [][]string{s.Allow, s.Deny} {
		for _, it := range l {
			if !validItem(it) {
				return errs.New(400, "sec.bad_item", "item", it)
			}
		}
	}
	switch r.Kind {
	case "source":
		if len(s.Allow) == 0 && len(s.Deny) == 0 {
			return errs.New(400, "sec.empty_rule")
		}
	case "client":
		if len(s.Clients) == 0 && len(s.DenyKinds) == 0 {
			return errs.New(400, "sec.empty_rule")
		}
	case "path":
		if !strings.HasPrefix(s.Path, "/") || len(s.Path) > 200 || strings.ContainsAny(s.Path, " \"*") {
			return errs.New(400, "sec.bad_path", "path", s.Path)
		}
	case "rate":
		if s.Requests < 1 || s.Window < 1 || s.Window > 3600 {
			return errs.New(400, "sec.bad_rate")
		}
	case "waf":
		if s.WAFMode != "" && s.WAFMode != "detect" && s.WAFMode != "block" {
			return errs.New(400, "params.enum", "name", "waf_mode", "allowed", "detect, block")
		}
		if len(wafCustomDirectives(s.Custom)) != len(s.Custom) {
			return errs.New(400, "sec.bad_custom")
		}
	case "ban":
		if s.BanScore < 20 || s.BanScore > 100 {
			return errs.New(400, "sec.bad_ban")
		}
	}
	if r.Target == "panel" && r.Kind != "source" {
		return errs.New(400, "sec.panel_source_only")
	}
	return nil
}

func validItem(it string) bool {
	switch {
	case it == "lan", it == "trusted", it == "cloud":
		return true
	case strings.HasPrefix(it, "country:"):
		return len(it) == 10 || it == "country:LAN"
	}
	return len(parseNets([]string{it})) == 1
}

// secProblems: the problems the current rules already have (so a change is only blamed
// for the ones it brings).
func (a *App) secProblems(host string, rules []SecRule, exc []secExc) []SecProblem {
	tags := map[string][]string{}
	for _, o := range a.secObjects(host) {
		tags[o.ID] = o.Tags
	}
	return checkRules(rules, exc, tags, a.secResolver())
}

// secCheckResult: what saving would mean.
type secCheckResult struct {
	Problems []SecProblem          `json:"problems"`
	Preview  map[string]SecPreview `json:"preview"` // by object
	SelfIP   bool                  `json:"self_ip"` // the person's current address would be refused (panel)
}

// secCheck evaluates a proposed set of rules and exceptions.
func (a *App) secCheck(host, actorIP string, rules []SecRule, exc []secExc, touched func(obj string, eff Effective) bool) secCheckResult {
	objs := a.secObjects(host)
	tags := map[string][]string{}
	for _, o := range objs {
		tags[o.ID] = o.Tags
	}
	rv := a.secResolver()
	res := secCheckResult{Problems: checkRules(rules, exc, tags, rv), Preview: map[string]SecPreview{}}
	admins := a.adminIPs()
	for _, o := range objs {
		eff := mergeEffective(rules, exc, o.ID, o.Tags)
		if !touched(o.ID, eff) {
			continue
		}
		res.Preview[o.ID] = previewRules(eff, rv, a.recentHits(host, o.ID), admins)
		if o.ID == "panel" {
			if ip := net.ParseIP(actorIP); ip != nil && !ip.IsLoopback() {
				if ok, _, _ := eff.allowed(rv, secReq{IP: ip, Country: a.countryOrLAN(ip)}); !ok {
					res.SelfIP = true
				}
			}
		}
	}
	return res
}

// countryOrLAN: an address's country, "LAN" for private ones.
func (a *App) countryOrLAN(ip net.IP) string {
	if inNets(ip, privateNets) {
		return "LAN"
	}
	return a.countryOf(context.Background(), ip.String())
}

// secGate turns a check into an error when saving must not go ahead.
func secGate(res secCheckResult, before []SecProblem, confirmSelf bool) error {
	had := map[string]bool{}
	for _, p := range before {
		had[p.Code+"|"+p.Object] = true
	}
	for _, p := range res.Problems {
		// any object this change leaves unreachable, whichever rule the check names
		if (p.Code == "nobody" || p.Code == "client_none") && !had[p.Code+"|"+p.Object] {
			return errs.New(409, "sec."+p.Code, "object", p.Object)
		}
	}
	if res.SelfIP {
		return errs.New(409, "sec.self_locked_panel")
	}
	if !confirmSelf {
		for obj, p := range res.Preview {
			if p.Self > 0 {
				return errs.New(409, "sec.self_locked", "object", obj, "n", p.Self)
			}
		}
	}
	return nil
}

func (a *App) saveRule(host string, r SecRule, by string) (int64, error) {
	spec, _ := json.Marshal(r.Spec)
	if r.ID > 0 {
		var n int
		a.db.QueryRow(`SELECT COUNT(*) FROM sec_rules WHERE id=?`, r.ID).Scan(&n)
		if n > 0 {
			_, err := a.db.Exec(`UPDATE sec_rules SET scope=?, target=?, kind=?, spec=?, note=?, origin=? WHERE id=? AND host=?`, r.Scope, r.Target, r.Kind, string(spec), r.Note, r.Origin, r.ID, host)
			return r.ID, err
		}
		_, err := a.db.Exec(`INSERT INTO sec_rules(id, host, scope, target, kind, spec, note, origin, created_by, created_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			r.ID, host, r.Scope, r.Target, r.Kind, string(spec), r.Note, r.Origin, by, time.Now().Unix())
		return r.ID, err
	}
	res, err := a.db.Exec(`INSERT INTO sec_rules(host, scope, target, kind, spec, note, origin, created_by, created_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		host, r.Scope, r.Target, r.Kind, string(spec), r.Note, r.Origin, by, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (a *App) ruleByID(host string, id int64) (SecRule, bool) {
	for _, r := range a.secRules(host) {
		if r.ID == id {
			return r, true
		}
	}
	return SecRule{}, false
}

// secApply re-renders the website entry so rule changes take effect.
func (a *App) secApply(env change.Env) error {
	secPanelForget()
	if _, err := a.sites(env.Host); err != nil {
		return err
	}
	return a.applyEdge(env)
}

func ruleSummary(r SecRule) map[string]any {
	b, _ := json.Marshal(r.Spec)
	return map[string]any{"scope": r.Scope, "target": r.Target, "kind": r.Kind, "spec": string(b)}
}

func init() {
	ruleProps := map[string]change.Prop{"id": {Type: "integer", Desc: "existing rule to replace"}, "scope": {Type: "string", Desc: "machine | tag | object"},
		"target": {Type: "string", Desc: "tag name, or object id (site:<id>, panel)"}, "kind": {Type: "string", Desc: "source | client | path | rate | waf | ban"},
		"spec": {Type: "object", Desc: "allow/deny lists (address, country:XX, lan, trusted, cloud), clients, deny_kinds, path, requests/window, waf_mode/paranoia, ban_score"},
		"note": {Type: "string"}, "origin": {Type: "string"}, "confirm_self": {Type: "boolean", Desc: "save even if it refuses an address an administrator used"}}
	type ruleIn struct {
		SecRule
		ConfirmSelf bool `json:"confirm_self"`
	}
	planRule := func(env change.Env, raw json.RawMessage) (SecRule, secCheckResult, error) {
		a := svc(env)
		var in ruleIn
		if err := json.Unmarshal(raw, &in); err != nil {
			return SecRule{}, secCheckResult{}, errs.New(400, "params.invalid_json")
		}
		r := in.SecRule
		if err := a.validRule(env.Host, &r); err != nil {
			return r, secCheckResult{}, err
		}
		rules := a.secRules(env.Host)
		pid := r.ID
		if pid == 0 {
			pid = -1 // stands for the new rule in the checks
		}
		next := []SecRule{}
		var old *SecRule
		for _, x := range rules {
			if x.ID == r.ID {
				o := x
				old = &o
				continue
			}
			next = append(next, x)
		}
		cand := r
		cand.ID = pid
		next = append(next, cand)
		exc := a.secExceptions(env.Host)
		res := a.secCheck(env.Host, env.ActorIP, next, exc, func(obj string, eff Effective) bool {
			return cand.appliesTo(obj, a.secMeta(env.Host)[obj].Tags) || (old != nil && old.appliesTo(obj, a.secMeta(env.Host)[obj].Tags))
		})
		if err := secGate(res, a.secProblems(env.Host, rules, exc), in.ConfirmSelf); err != nil {
			return r, res, err
		}
		return r, res, nil
	}
	change.Register(change.Kind{
		Name: "sec.rule.set", Perm: "network.manage", Scope: "system:write", Title: "kind.sec.rule.set",
		Params: change.ParamSchema{Props: ruleProps, Required: []string{"scope", "kind", "spec"}},
		CLI:    "berth security rule set --scope {{.scope}} --kind {{.kind}}",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			r, res, err := planRule(env, raw)
			if err != nil {
				return change.Plan{}, err
			}
			risk := change.RiskMedium
			blocked := 0
			for _, p := range res.Preview {
				blocked += p.Blocked
			}
			sp := ruleSummary(r)
			sp["blocked"] = blocked
			sp["objects"] = len(res.Preview)
			return change.Plan{Summary: "plan.sec.rule.set", SummaryP: sp, Risk: risk, Undoable: true}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			r, _, err := planRule(env, raw)
			if err != nil {
				return nil, nil, err
			}
			old, had := a.ruleByID(env.Host, r.ID)
			id, err := a.saveRule(env.Host, r, env.ActorName)
			if err != nil {
				return nil, nil, err
			}
			if err := a.secApply(env); err != nil {
				return nil, nil, err
			}
			a.hub.publish(event{Type: "security", Data: map[string]any{"host": env.Host}})
			if had {
				return map[string]any{"id": id}, &change.UndoRecipe{Kind: "sec.rule.set", Params: mustJSON(map[string]any{"id": old.ID, "scope": old.Scope, "target": old.Target, "kind": old.Kind, "spec": old.Spec, "note": old.Note, "origin": old.Origin, "confirm_self": true})}, nil
			}
			return map[string]any{"id": id}, &change.UndoRecipe{Kind: "sec.rule.delete", Params: mustJSON(map[string]any{"id": id})}, nil
		},
	})
	change.Register(change.Kind{
		Name: "sec.rule.delete", Perm: "network.manage", Scope: "system:write", Title: "kind.sec.rule.delete",
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "integer"}}, Required: []string{"id"}},
		CLI:    "berth security rule delete {{.id}}",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			a := svc(env)
			var p struct{ ID int64 }
			json.Unmarshal(raw, &p)
			r, ok := a.ruleByID(env.Host, p.ID)
			if !ok {
				return change.Plan{}, errs.New(404, "sec.no_rule")
			}
			var n int
			a.db.QueryRow(`SELECT COUNT(*) FROM sec_exceptions WHERE host=? AND rule_id=?`, env.Host, p.ID).Scan(&n)
			sp := ruleSummary(r)
			sp["exceptions"] = n
			return change.Plan{Summary: "plan.sec.rule.delete", SummaryP: sp, Risk: change.RiskMedium, Undoable: true}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ ID int64 }
			json.Unmarshal(raw, &p)
			r, ok := a.ruleByID(env.Host, p.ID)
			if !ok {
				return nil, nil, errs.New(404, "sec.no_rule")
			}
			a.db.Exec(`DELETE FROM sec_rules WHERE id=? AND host=?`, p.ID, env.Host)
			if err := a.secApply(env); err != nil {
				return nil, nil, err
			}
			a.hub.publish(event{Type: "security", Data: map[string]any{"host": env.Host}})
			return nil, &change.UndoRecipe{Kind: "sec.rule.set", Params: mustJSON(map[string]any{"id": r.ID, "scope": r.Scope, "target": r.Target, "kind": r.Kind, "spec": r.Spec, "note": r.Note, "origin": r.Origin, "confirm_self": true})}, nil
		},
	})
	change.Register(change.Kind{
		Name: "sec.exception.set", Perm: "network.manage", Scope: "system:write", Title: "kind.sec.exception.set",
		Params: change.ParamSchema{Props: map[string]change.Prop{"scope": {Type: "string", Desc: "tag | object"}, "target": {Type: "string"},
			"rule_id": {Type: "integer", Desc: "the broader rule that should not apply here"}, "note": {Type: "string"}}, Required: []string{"scope", "target", "rule_id"}},
		CLI: "berth security exception add {{.target}} --rule {{.rule_id}}",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			a := svc(env)
			var p secExc
			json.Unmarshal(raw, &p)
			r, ok := a.ruleByID(env.Host, p.RuleID)
			if !ok {
				return change.Plan{}, errs.New(404, "sec.no_rule")
			}
			if p.Scope != scopeTag && p.Scope != scopeObject {
				return change.Plan{}, errs.New(400, "params.enum", "name", "scope", "allowed", "tag, object")
			}
			if scopeRank(r.Scope) >= scopeRank(p.Scope) {
				return change.Plan{}, errs.New(400, "sec.exception_level") // only a broader layer's rule can be lifted
			}
			sp := ruleSummary(r)
			sp["for"] = p.Target
			return change.Plan{Summary: "plan.sec.exception.set", SummaryP: sp, Risk: change.RiskMedium, Undoable: true}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p secExc
			json.Unmarshal(raw, &p)
			res, err := a.db.Exec(`INSERT INTO sec_exceptions(host, scope, target, rule_id, note, created_by, created_at) VALUES(?,?,?,?,?,?,?)`,
				env.Host, p.Scope, p.Target, p.RuleID, p.Note, env.ActorName, time.Now().Unix())
			if err != nil {
				return nil, nil, err
			}
			id, _ := res.LastInsertId()
			if err := a.secApply(env); err != nil {
				return nil, nil, err
			}
			return map[string]any{"id": id}, &change.UndoRecipe{Kind: "sec.exception.delete", Params: mustJSON(map[string]any{"id": id})}, nil
		},
	})
	change.Register(change.Kind{
		Name: "sec.exception.delete", Perm: "network.manage", Scope: "system:write", Title: "kind.sec.exception.delete",
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "integer"}}, Required: []string{"id"}},
		CLI:    "berth security exception delete {{.id}}",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			return change.Plan{Summary: "plan.sec.exception.delete", Risk: change.RiskLow, Undoable: true}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ ID int64 }
			json.Unmarshal(raw, &p)
			var e secExc
			if a.db.QueryRow(`SELECT scope, target, rule_id, note FROM sec_exceptions WHERE id=? AND host=?`, p.ID, env.Host).Scan(&e.Scope, &e.Target, &e.RuleID, &e.Note) != nil {
				return nil, nil, errs.New(404, "sec.no_exception")
			}
			a.db.Exec(`DELETE FROM sec_exceptions WHERE id=?`, p.ID)
			if err := a.secApply(env); err != nil {
				return nil, nil, err
			}
			return nil, &change.UndoRecipe{Kind: "sec.exception.set", Params: mustJSON(map[string]any{"scope": e.Scope, "target": e.Target, "rule_id": e.RuleID, "note": e.Note})}, nil
		},
	})
	change.Register(change.Kind{
		Name: "sec.object.set", Perm: "network.manage", Scope: "system:write", Title: "kind.sec.object.set",
		Params: change.ParamSchema{Props: map[string]change.Prop{"object": {Type: "string"}, "tags": {Type: "array", Desc: "tag names"},
			"sensitivity": {Type: "string", Desc: "public | normal | private"}, "preset": {Type: "string"}}, Required: []string{"object"}},
		CLI: "berth security object {{.object}} --sensitivity {{.sensitivity}}",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			a := svc(env)
			var p secObject
			json.Unmarshal(raw, &p)
			if !objectIDRe.MatchString(p.ID) {
				var q struct{ Object string }
				json.Unmarshal(raw, &q)
				p.ID = q.Object
			}
			if !objectIDRe.MatchString(p.ID) {
				return change.Plan{}, errs.New(400, "sec.bad_object", "object", p.ID)
			}
			for _, t := range p.Tags {
				var n int
				a.db.QueryRow(`SELECT COUNT(*) FROM sec_tags WHERE name=?`, t).Scan(&n)
				if n == 0 {
					return change.Plan{}, errs.New(404, "sec.no_tag", "name", t)
				}
			}
			if p.Sensitivity != "" && p.Sensitivity != "public" && p.Sensitivity != "normal" && p.Sensitivity != "private" {
				return change.Plan{}, errs.New(400, "params.enum", "name", "sensitivity", "allowed", "public, normal, private")
			}
			return change.Plan{Summary: "plan.sec.object.set", SummaryP: map[string]any{"object": p.ID, "tags": strings.Join(p.Tags, ", "), "sensitivity": p.Sensitivity}, Risk: change.RiskLow, Undoable: true}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct {
				Object      string
				Tags        []string
				Sensitivity string
				Preset      *string
			}
			json.Unmarshal(raw, &p)
			old := a.secMeta(env.Host)[p.Object]
			if p.Tags == nil {
				p.Tags = old.Tags
			}
			if p.Tags == nil {
				p.Tags = []string{}
			}
			if p.Sensitivity == "" {
				p.Sensitivity = old.Sensitivity
			}
			if p.Sensitivity == "" {
				p.Sensitivity = "normal"
			}
			preset := old.Preset
			if p.Preset != nil {
				preset = *p.Preset
			}
			tags, _ := json.Marshal(p.Tags)
			a.db.Exec(`INSERT INTO sec_objects(host, object, tags, sensitivity, preset, learn_from) VALUES(?,?,?,?,?,?)
				ON CONFLICT(host, object) DO UPDATE SET tags=excluded.tags, sensitivity=excluded.sensitivity, preset=excluded.preset`,
				env.Host, p.Object, string(tags), p.Sensitivity, preset, time.Now().Unix())
			if err := a.secApply(env); err != nil {
				return nil, nil, err
			}
			oldTags := old.Tags
			if oldTags == nil {
				oldTags = []string{}
			}
			return nil, &change.UndoRecipe{Kind: "sec.object.set", Params: mustJSON(map[string]any{"object": p.Object, "tags": oldTags, "sensitivity": firstNonEmpty(old.Sensitivity, "normal"), "preset": old.Preset})}, nil
		},
	})
	change.Register(change.Kind{
		Name: "sec.tag.set", Perm: "network.manage", Scope: "system:write", Title: "kind.sec.tag.set",
		Params: change.ParamSchema{Props: map[string]change.Prop{"name": {Type: "string"}, "color": {Type: "string"}}, Required: []string{"name"}},
		CLI:    "berth security tag add {{.name}}",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p struct{ Name, Color string }
			json.Unmarshal(raw, &p)
			if !tagNameRe.MatchString(p.Name) {
				return change.Plan{}, errs.New(400, "sec.bad_tag")
			}
			return change.Plan{Summary: "plan.sec.tag.set", SummaryP: map[string]any{"name": p.Name}, Risk: change.RiskLow, Undoable: true}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ Name, Color string }
			json.Unmarshal(raw, &p)
			var had int
			a.db.QueryRow(`SELECT COUNT(*) FROM sec_tags WHERE name=?`, p.Name).Scan(&had)
			a.db.Exec(`INSERT INTO sec_tags(name, color) VALUES(?,?) ON CONFLICT(name) DO UPDATE SET color=excluded.color`, p.Name, p.Color)
			if had > 0 {
				return nil, nil, nil
			}
			return nil, &change.UndoRecipe{Kind: "sec.tag.delete", Params: mustJSON(map[string]any{"name": p.Name})}, nil
		},
	})
	change.Register(change.Kind{
		Name: "sec.tag.delete", Perm: "network.manage", Scope: "system:write", Title: "kind.sec.tag.delete",
		Params: change.ParamSchema{Props: map[string]change.Prop{"name": {Type: "string"}}, Required: []string{"name"}},
		CLI:    "berth security tag delete {{.name}}",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			a := svc(env)
			var p struct{ Name string }
			json.Unmarshal(raw, &p)
			var n int
			a.db.QueryRow(`SELECT COUNT(*) FROM sec_rules WHERE scope='tag' AND target=?`, p.Name).Scan(&n)
			if n > 0 {
				return change.Plan{}, errs.New(409, "sec.tag_in_use", "n", n) // remove its rules first, so nothing loosens silently
			}
			return change.Plan{Summary: "plan.sec.tag.delete", SummaryP: map[string]any{"name": p.Name}, Risk: change.RiskLow, Undoable: true}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ Name string }
			json.Unmarshal(raw, &p)
			var color string
			a.db.QueryRow(`SELECT color FROM sec_tags WHERE name=?`, p.Name).Scan(&color)
			a.db.Exec(`DELETE FROM sec_tags WHERE name=?`, p.Name)
			// drop it from every object that had it
			for id, o := range a.secMeta(env.Host) {
				if contains(o.Tags, p.Name) {
					var keep []string
					for _, t := range o.Tags {
						if t != p.Name {
							keep = append(keep, t)
						}
					}
					b, _ := json.Marshal(append([]string{}, keep...))
					a.db.Exec(`UPDATE sec_objects SET tags=? WHERE host=? AND object=?`, string(b), env.Host, id)
				}
			}
			return nil, &change.UndoRecipe{Kind: "sec.tag.set", Params: mustJSON(map[string]any{"name": p.Name, "color": color})}, nil
		},
	})
	change.Register(change.Kind{
		Name: "sec.trusted.set", Perm: "network.manage", Scope: "system:write", Title: "kind.sec.trusted.set",
		Params: change.ParamSchema{Props: map[string]change.Prop{"list": {Type: "array", Desc: "addresses and networks never banned automatically"}}, Required: []string{"list"}},
		CLI:    "berth security trusted set {{.list}}",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p struct{ List []string }
			json.Unmarshal(raw, &p)
			for _, it := range p.List {
				if len(parseNets([]string{it})) != 1 {
					return change.Plan{}, errs.New(400, "sec.bad_item", "item", it)
				}
			}
			return change.Plan{Summary: "plan.sec.trusted.set", SummaryP: map[string]any{"n": len(p.List), "list": strings.Join(p.List, ", ")}, Risk: change.RiskMedium, Undoable: true}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ List []string }
			json.Unmarshal(raw, &p)
			old := a.trustedList()
			if old == nil {
				old = []string{}
			}
			a.setSetting("security.bf_whitelist", strings.Join(p.List, ","))
			if err := a.secApply(env); err != nil {
				return nil, nil, err
			}
			return nil, &change.UndoRecipe{Kind: "sec.trusted.set", Params: mustJSON(map[string]any{"list": old})}, nil
		},
	})

	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		// the whole picture for the rules page: objects with what applies to each, problems
		mux.HandleFunc("GET /api/v1/hosts/{host}/security/policy", a.authed("network.view", func(w http.ResponseWriter, r *http.Request) {
			host := r.PathValue("host")
			rules := a.secRules(host)
			exc := a.secExceptions(host)
			objs := a.secObjects(host)
			tags := map[string][]string{}
			type objOut struct {
				secObject
				Effective Effective `json:"effective"`
			}
			out := []objOut{}
			for _, o := range objs {
				tags[o.ID] = o.Tags
				out = append(out, objOut{o, mergeEffective(rules, exc, o.ID, o.Tags)})
			}
			var tagList []map[string]any
			trows, _ := a.db.Query(`SELECT name, color FROM sec_tags ORDER BY name`)
			if trows != nil {
				for trows.Next() {
					var n, c string
					trows.Scan(&n, &c)
					tagList = append(tagList, map[string]any{"name": n, "color": c})
				}
				trows.Close()
			}
			if rules == nil {
				rules = []SecRule{}
			}
			if exc == nil {
				exc = []secExc{}
			}
			problems := checkRules(rules, exc, tags, a.secResolver())
			if problems == nil {
				problems = []SecProblem{}
			}
			writeJSON(w, 200, map[string]any{"rules": rules, "exceptions": exc, "objects": out, "tags": tagList,
				"trusted": a.trustedList(), "problems": problems, "admin_ips": a.adminIPs()})
		}))
		// what a rule would do before it is saved (the form shows this live)
		mux.HandleFunc("POST /api/v1/hosts/{host}/security/check", a.authed("network.view", func(w http.ResponseWriter, r *http.Request) {
			host := r.PathValue("host")
			var in SecRule
			if err := readJSON(r, &in); err != nil {
				a.fail(w, r, err)
				return
			}
			if err := a.validRule(host, &in); err != nil {
				a.fail(w, r, err)
				return
			}
			rules := []SecRule{}
			for _, x := range a.secRules(host) {
				if x.ID != in.ID {
					rules = append(rules, x)
				}
			}
			if in.ID == 0 {
				in.ID = -1
			}
			rules = append(rules, in)
			meta := a.secMeta(host)
			res := a.secCheck(host, a.clientIP(r), rules, a.secExceptions(host), func(obj string, _ Effective) bool { return in.appliesTo(obj, meta[obj].Tags) })
			writeJSON(w, 200, res)
		}))
	})
}

var _ = strconv.Itoa
