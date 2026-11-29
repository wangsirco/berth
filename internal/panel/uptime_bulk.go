package panel

// uptime.bulk: watch every public site on a host that has no uptime check yet, in one
// change (the home page offers it when sites go unwatched). The undo removes exactly the
// checks it added.

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/change"
)

// unwatchedSites: the public, enabled sites with no check on any of their names.
func (a *App) unwatchedSites(host string) []Site {
	sites, _ := a.sites(host)
	checks, _ := a.uptimeChecks(false)
	var out []Site
	for _, s := range sites {
		if !s.Enabled || isLocalName(s.Primary()) || strings.HasPrefix(s.Primary(), "*.") || s.Target.Type == "redirect" {
			continue
		}
		watched := false
		for _, c := range checks {
			if u, err := url.Parse(c.Target); err == nil && slices.Contains(s.Domains, u.Hostname()) {
				watched = true
			}
		}
		if !watched {
			out = append(out, s)
		}
	}
	return out
}

func init() {
	change.Register(change.Kind{
		Name: "uptime.bulk", Perm: "monitor.manage", Scope: "system:write", Title: "kind.uptime.bulk",
		Params: change.ParamSchema{Props: map[string]change.Prop{"ids": {Type: "array", Desc: "check ids to remove (the undo)"}}}, CLI: "berth uptime watch-all",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			a := svc(env)
			var p struct{ IDs []int64 }
			json.Unmarshal(raw, &p)
			if len(p.IDs) > 0 {
				return change.Plan{Summary: "plan.uptime.bulk_undo", SummaryP: map[string]any{"n": len(p.IDs)}, Risk: change.RiskLow, Undoable: false}, nil
			}
			var cmds []string
			for _, s := range a.unwatchedSites(env.Host) {
				cmds = append(cmds, "watch https://"+s.Primary()+" every 60 s")
			}
			return change.Plan{Summary: "plan.uptime.bulk", SummaryP: map[string]any{"n": len(cmds)}, Risk: change.RiskLow, Undoable: true, Commands: cmds}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ IDs []int64 }
			json.Unmarshal(raw, &p)
			if len(p.IDs) > 0 { // the undo
				for _, id := range p.IDs {
					a.db.Exec(`DELETE FROM uptime_checks WHERE id=?`, id)
				}
				return nil, nil, nil
			}
			var ids []int64
			for _, s := range a.unwatchedSites(env.Host) {
				spec, _ := json.Marshal(uptimeCheck{Name: s.Primary(), Kind: "http", Target: "https://" + s.Primary(), Interval: 60})
				res, err := a.db.Exec(`INSERT INTO uptime_checks(spec, created_at) VALUES(?,?)`, string(spec), time.Now().Unix())
				if err != nil {
					return nil, nil, err
				}
				id, _ := res.LastInsertId()
				ids = append(ids, id)
			}
			u, _ := json.Marshal(map[string]any{"ids": ids})
			return map[string]any{"added": len(ids)}, &change.UndoRecipe{Kind: "uptime.bulk", Params: u}, nil
		},
	})
}
