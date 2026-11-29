package panel

// Noticing an attack the way cloud scrubbing services do: compare each object's traffic
// with what was learned as normal. Sudden floods of requests or of different addresses
// move it through four states, each needing three minutes to change, so one spike does not
// flap it back and forth:
//
//   normal → suspect → attack → recovering → normal
//
// What happens in an attack depends on the preset (security.attack_preset):
//   notify      only tell people
//   tighten     also a strict per-address rate limit and "only known sources" (the countries
//               learned as normal, the LAN and the trusted list) on that object
//   tighten_cf  also Cloudflare's "under attack" mode for the object's zone, if it has one
// Everything tightened is taken back once the attack is over, through the normal change
// records (so each step is visible in the audit log and can be undone by hand too).

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/change"
)

const attackHold = 3 * 60 // seconds a condition must last to change state

type attackRow struct {
	Object string         `json:"object"`
	Name   string         `json:"name,omitempty"`
	State  string         `json:"state"`
	Since  int64          `json:"since"`
	Detail map[string]any `json:"detail"`
}

type attackUndo struct {
	Kind   string          `json:"kind"`
	Params json.RawMessage `json:"params"`
}

// attackSignal: is this minute's traffic far above normal?
func attackSignal(req, ips float64, b *secBaseline, factor float64) (bool, string) {
	floorReq, floorIPs := 600.0, 150.0 // small sites: a few busy minutes are not an attack
	if b != nil && b.Ready {
		if req > max(b.ReqP95*factor, floorReq) {
			return true, "requests"
		}
		if ips > max(b.IPsP95*factor, floorIPs) {
			return true, "addresses"
		}
		return false, ""
	}
	if req > floorReq*3 {
		return true, "requests"
	}
	if ips > floorIPs*3 {
		return true, "addresses"
	}
	return false, ""
}

// nextAttackState: the state machine (pure, for tests).
func nextAttackState(state string, since, now int64, signal bool) (string, int64) {
	switch state {
	case "", "normal":
		if signal {
			return "suspect", now
		}
		return "normal", since
	case "suspect":
		if !signal {
			return "normal", now
		}
		if now-since >= attackHold {
			return "attack", now
		}
	case "attack":
		if !signal {
			return "recovering", now
		}
	case "recovering":
		if signal {
			return "attack", now
		}
		if now-since >= attackHold {
			return "normal", now
		}
	}
	return state, since
}

func (a *App) attackState(host string) []attackRow {
	out := []attackRow{}
	rows, err := a.db.Query(`SELECT object, state, since, detail FROM sec_attack WHERE host=? AND state<>'normal'`, host)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var r attackRow
		var d string
		rows.Scan(&r.Object, &r.State, &r.Since, &d)
		json.Unmarshal([]byte(d), &r.Detail)
		out = append(out, r)
	}
	for i := range out {
		out[i].Name = a.objectName(host, out[i].Object)
	}
	return out
}

// watchAttacks runs every minute.
func (a *App) watchAttacks(ctx context.Context, host string) {
	if a.setting("security.attack_preset") == "off" {
		return
	}
	factor := float64(max(a.settingInt("security.attack_factor", 5), 2))
	learned := a.baselines(host)
	now := time.Now().Unix()
	// the latest complete minute we have (stats arrive a little late)
	var last int64
	a.db.QueryRow(`SELECT COALESCE(MAX(minute),0) FROM sec_hits WHERE host=?`, host).Scan(&last)
	cur := map[string][2]float64{}
	if last > 0 && now-last < 600 {
		rows, err := a.db.Query(`SELECT object, SUM(req), COUNT(DISTINCT ip) FROM sec_hits WHERE host=? AND minute=? GROUP BY object`, host, last)
		if err == nil {
			for rows.Next() {
				var o string
				var r, n float64
				rows.Scan(&o, &r, &n)
				cur[o] = [2]float64{r, n}
			}
			rows.Close()
		}
	}
	states := map[string]attackRow{}
	rows, err := a.db.Query(`SELECT object, state, since FROM sec_attack WHERE host=?`, host)
	if err == nil {
		for rows.Next() {
			var r attackRow
			rows.Scan(&r.Object, &r.State, &r.Since)
			states[r.Object] = r
		}
		rows.Close()
	}
	objs := map[string]bool{}
	for o := range cur {
		objs[o] = true
	}
	for o := range states {
		objs[o] = true
	}
	for o := range objs {
		v := cur[o]
		sig, why := attackSignal(v[0], v[1], learned[o], factor)
		st := states[o]
		next, since := nextAttackState(st.State, st.Since, now, sig)
		if next == st.State || (next == "normal" && st.State == "") {
			if next != "normal" {
				a.db.Exec(`UPDATE sec_attack SET detail=? WHERE host=? AND object=?`, mustJSON(map[string]any{"req": v[0], "ips": v[1], "why": why}), host, o)
			}
			continue
		}
		detail := mustJSON(map[string]any{"req": v[0], "ips": v[1], "why": why})
		a.db.Exec(`INSERT INTO sec_attack(host, object, state, since, detail) VALUES(?,?,?,?,?)
			ON CONFLICT(host, object) DO UPDATE SET state=excluded.state, since=excluded.since, detail=excluded.detail`, host, o, next, since, string(detail))
		name := a.objectName(host, o)
		switch {
		case next == "attack" && st.State == "suspect":
			if r, ok := a.alertRule("sec_attack"); ok {
				a.fire(r, host+"|"+o, host, map[string]any{"object": name, "req": int(v[0]), "ips": int(v[1]), "why": why})
			}
			a.db.Exec(`INSERT INTO sec_alerts(host, ts, level, object, title, reasons, action) VALUES(?,?,?,?,?,?,?)`,
				host, now, "attack", o, why, "[]", firstNonEmpty(a.setting("security.attack_preset"), "tighten"))
			a.defend(ctx, host, o, learned[o])
		case next == "normal" && st.State == "recovering":
			a.resolve("sec_attack", host+"|"+o)
			a.standDown(ctx, host, o)
		}
		a.hub.publish(event{Type: "security", Data: map[string]any{"host": host, "attack": o, "state": next}})
	}
}

var attackActor = change.Actor{Type: "system", ID: "attack", Name: "Berth", Via: "system", IP: "127.0.0.1"}

// defend tightens an object under attack and remembers how to undo it.
func (a *App) defend(ctx context.Context, host, obj string, b *secBaseline) {
	preset := firstNonEmpty(a.setting("security.attack_preset"), "tighten")
	if preset == "notify" || !strings.HasPrefix(obj, "site:") {
		return
	}
	var undo []attackUndo
	run := func(kind string, params map[string]any) json.RawMessage {
		raw, _ := json.Marshal(params)
		c, err := a.pipe.Run(ctx, attackActor, host, kind, raw)
		if err != nil {
			log.Printf("attack response on %s %s: %s: %v", host, obj, kind, err)
			return nil
		}
		res, _ := json.Marshal(c.Result)
		return res
	}
	addRule := func(spec SecSpec, kind string) {
		res := run("sec.rule.set", map[string]any{"scope": scopeObject, "target": obj, "kind": kind, "spec": spec, "origin": "auto_attack", "confirm_self": true})
		var got struct{ ID int64 }
		if json.Unmarshal(res, &got) == nil && got.ID > 0 {
			undo = append(undo, attackUndo{Kind: "sec.rule.delete", Params: mustJSON(map[string]any{"id": got.ID})})
		}
	}
	addRule(SecSpec{Requests: 60, Window: 60}, "rate")
	if b != nil && b.Ready {
		items := []string{"lan", "trusted"}
		for c := range b.Countries {
			if c != "LAN" {
				items = append(items, "country:"+c)
			}
		}
		if len(items) > 2 {
			addRule(SecSpec{Allow: items}, "source")
		}
	}
	if preset == "tighten_cf" {
		if u := a.cfUnderAttack(ctx, host, obj); u != nil {
			undo = append(undo, *u)
		}
	}
	j, _ := json.Marshal(undo)
	a.db.Exec(`UPDATE sec_attack SET undo=? WHERE host=? AND object=?`, string(j), host, obj)
}

// cfUnderAttack switches the object's Cloudflare zone to "under attack", when it has one.
func (a *App) cfUnderAttack(ctx context.Context, host, obj string) *attackUndo {
	id, _ := strconv.ParseInt(strings.TrimPrefix(obj, "site:"), 10, 64)
	sites, _ := a.sites(host)
	var domain string
	for _, s := range sites {
		if s.ID == id {
			domain = s.Primary()
		}
	}
	if domain == "" {
		return nil
	}
	zones, _, ins := a.accountZones(ctx)
	for _, in := range ins {
		if in.Kind != "cloudflare" {
			continue
		}
		for _, z := range zones[in.ID] {
			if domain == z.Name || strings.HasSuffix(domain, "."+z.Name) {
				raw, _ := json.Marshal(map[string]any{"integration": in.ID, "zone": z.ID, "zone_name": z.Name, "level": "under_attack"})
				c, err := a.pipe.Run(ctx, attackActor, host, "cf.attack_mode", raw)
				if err != nil || c.Undo == nil {
					return nil
				}
				return &attackUndo{Kind: c.Undo.Kind, Params: c.Undo.Params}
			}
		}
	}
	return nil
}

// standDown takes back everything defend did.
func (a *App) standDown(ctx context.Context, host, obj string) {
	var j string
	a.db.QueryRow(`SELECT undo FROM sec_attack WHERE host=? AND object=?`, host, obj).Scan(&j)
	var undo []attackUndo
	json.Unmarshal([]byte(j), &undo)
	for i := len(undo) - 1; i >= 0; i-- {
		if _, err := a.pipe.Run(ctx, attackActor, host, undo[i].Kind, undo[i].Params); err != nil {
			log.Printf("attack over on %s %s: undoing %s: %v", host, obj, undo[i].Kind, err)
		}
	}
	a.db.Exec(`UPDATE sec_attack SET undo='[]' WHERE host=? AND object=?`, host, obj)
}

func init() {
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/hosts/{host}/security/attack", a.authed("network.view", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, 200, map[string]any{"items": a.attackState(r.PathValue("host")), "preset": firstNonEmpty(a.setting("security.attack_preset"), "tighten"),
				"factor": max(a.settingInt("security.attack_factor", 5), 2)})
		}))
	})
}
