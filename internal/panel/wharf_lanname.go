package panel

// Local names for sites (shop.example.lan): a name only works on the LAN if the router
// answers it. With a paired Wharf that serves local DNS, a site's local names are registered
// there, pointing at this server, and removed again with the site or the undo.

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
)

type lanNameParams struct {
	Name string `json:"name"`
	IP   string `json:"ip,omitempty"`
}

// lanNamesAt: the names the router answers now (name → address), and whether it can.
func (a *App) lanNamesAt(ctx context.Context) (map[string]string, []string, bool) {
	c, _, sfx := a.wharfDNS(ctx)
	if c == nil {
		return nil, nil, false
	}
	n, err := c.DNSNames(ctx)
	if err != nil {
		return nil, nil, false
	}
	out := map[string]string{}
	for _, x := range n.Items {
		out[strings.ToLower(x.Name)] = x.IP
	}
	return out, sfx, true
}

func init() {
	props := map[string]change.Prop{"name": {Type: "string"}, "ip": {Type: "string"}}
	change.Register(change.Kind{
		Name: "wharf.lan_name.set", Perm: "sites.manage", Scope: "sites:write", Title: "kind.wharf.lan_name.set",
		Params: change.ParamSchema{Props: props, Required: []string{"name"}}, CLI: "berth wharf lan-name {{.name}}",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			a := svc(env)
			var p lanNameParams
			json.Unmarshal(raw, &p)
			c, _, sfx := a.wharfDNS(env.Ctx)
			if c == nil {
				return change.Plan{}, errs.New(409, "wharf.no_dns")
			}
			if !suffixIn(strings.ToLower(p.Name), sfx) {
				return change.Plan{}, errs.New(400, "wharf.bad_lan_name", "name", p.Name, "suffixes", strings.Join(sfx, ", "))
			}
			ip := firstNonEmpty(p.IP, a.lanIP())
			return change.Plan{Summary: "plan.wharf.lan_name.set", SummaryP: map[string]any{"name": p.Name, "ip": ip}, Risk: change.RiskLow, Undoable: true,
				Commands: []string{"Wharf: PUT dns/names/" + p.Name + " → " + ip}}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p lanNameParams
			json.Unmarshal(raw, &p)
			c, _, _ := a.wharfDNS(env.Ctx)
			if c == nil {
				return nil, nil, errs.New(409, "wharf.no_dns")
			}
			ip := firstNonEmpty(p.IP, a.lanIP())
			if err := c.SetDNSName(env.Ctx, actorOf(env, "内网名字 "+p.Name), strings.ToLower(p.Name), ip); err != nil {
				return nil, nil, a.wharfErr(err)
			}
			u, _ := json.Marshal(lanNameParams{Name: p.Name})
			return nil, &change.UndoRecipe{Kind: "wharf.lan_name.delete", Params: u}, nil
		},
	})
	change.Register(change.Kind{
		Name: "wharf.lan_name.delete", Perm: "sites.manage", Scope: "sites:write", Title: "kind.wharf.lan_name.delete",
		Params: change.ParamSchema{Props: props, Required: []string{"name"}}, CLI: "berth wharf lan-name {{.name}} --delete",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p lanNameParams
			json.Unmarshal(raw, &p)
			return change.Plan{Summary: "plan.wharf.lan_name.delete", SummaryP: map[string]any{"name": p.Name}, Risk: change.RiskLow, Undoable: true,
				Commands: []string{"Wharf: DELETE dns/names/" + p.Name}}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p lanNameParams
			json.Unmarshal(raw, &p)
			c, _, _ := a.wharfDNS(env.Ctx)
			if c == nil {
				return nil, nil, errs.New(409, "wharf.no_dns")
			}
			if err := c.DeleteDNSName(env.Ctx, actorOf(env, "内网名字 "+p.Name), strings.ToLower(p.Name)); err != nil {
				return nil, nil, a.wharfErr(err)
			}
			u, _ := json.Marshal(lanNameParams{Name: p.Name})
			return nil, &change.UndoRecipe{Kind: "wharf.lan_name.set", Params: u}, nil
		},
	})
}
