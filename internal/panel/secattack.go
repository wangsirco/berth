package panel

// Noticing an attack the way cloud scrubbing services do: compare each object's traffic
// with what was learned as normal, and answer in proportion.
//
//   surge   a few times the usual traffic (a post went viral, a busy crawler, a small CC):
//           handled quietly — a per-address rate limit on that object — and written down for
//           the next security report. Nobody is woken up.
//   attack  far above normal for minutes, or an overwhelming flood in a single minute, or
//           unusual traffic while the site starts failing (5xx): the owner is told at once,
//           and, depending on the preset, the object is tightened and Cloudflare's "under
//           attack" mode switched on for its zone, so Cloudflare scrubs the flood before it
//           reaches this machine.
//
// Everything tightened is taken back once traffic has been normal for a few minutes,
// through the normal change records (each step is in the audit log and can be undone).
//
// Presets (security.attack_preset):
//   notify      record surges, tell people about attacks, change nothing
//   tighten     also rate limits (surge, attack) and "only known sources" in an attack
//   tighten_cf  also Cloudflare's "under attack" mode in an attack (default)
// Without Cloudflare in front of a site, a flood still reaches this machine's network: the
// edge can refuse it cheaply, but cannot make it go away. The security page says so.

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

const (
	attackHold = 3 * 60 // seconds an attack must last before acting on it
	surgeHold  = 2 * 60 // seconds a surge must last before rate limiting
	calmHold   = 3 * 60 // seconds of normal traffic before standing down
)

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

// trafficLevel: how one minute of an object's traffic compares with normal.
type trafficLevel struct {
	Level   int     // 0 normal, 1 surge, 2 attack-sized
	Extreme bool    // so far above normal that waiting would only let it hurt
	Why     string  // requests | addresses | errors
	Ratio   float64 // times the usual
}

// classifyTraffic: req and ips are this minute's requests and distinct addresses, errRate
// the share of 5xx answers. Small sites get floors, so a few busy minutes are never an
// attack.
func classifyTraffic(req, ips, errRate float64, b *secBaseline, factor float64) trafficLevel {
	floorReq, floorIPs := 600.0, 150.0
	usualReq, usualIPs := floorReq/3, floorIPs/3
	if b != nil && b.Ready {
		usualReq, usualIPs = max(b.ReqP95, 20), max(b.IPsP95, 5)
	}
	rr, ri := req/usualReq, ips/usualIPs
	l := trafficLevel{Ratio: max(rr, ri), Why: "requests"}
	if ri > rr {
		l.Why = "addresses"
	}
	switch {
	case req > max(usualReq*factor, floorReq) || ips > max(usualIPs*factor, floorIPs):
		l.Level = 2
	case req > max(usualReq*3, floorReq/2) || ips > max(usualIPs*3, floorIPs/2):
		l.Level = 1
	}
	// the site is failing under unusual load: what a visitor feels, so it counts as an attack
	if l.Level == 1 && errRate >= 0.3 && req >= 120 {
		l.Level, l.Why = 2, "errors"
	}
	l.Extreme = l.Level == 2 && (l.Ratio >= factor*4 || req >= 30000)
	return l
}

// attackMem: where an object stands, plus when the current run of attack-sized or calm
// minutes began (kept with the state so a restart does not forget).
type attackMem struct {
	State string `json:"-"`
	Since int64  `json:"-"`
	Hot   int64  `json:"hot,omitempty"`  // first minute of the current run at attack size
	Calm  int64  `json:"calm,omitempty"` // first minute of the current run of normal traffic
}

// nextAttackState: the state machine (pure, for tests).
//
//	normal → suspect → surge ─┐
//	   └──────────┴──────→ attack → recovering → normal
func nextAttackState(m attackMem, now int64, l trafficLevel) attackMem {
	if l.Level == 2 {
		if m.Hot == 0 {
			m.Hot = now
		}
	} else {
		m.Hot = 0
	}
	if l.Level == 0 {
		if m.Calm == 0 {
			m.Calm = now
		}
	} else {
		m.Calm = 0
	}
	to := func(s string) attackMem { m.State, m.Since = s, now; return m }
	hot := l.Level == 2 && (l.Extreme || now-m.Hot >= attackHold)
	switch m.State {
	case "", "normal":
		if hot && l.Extreme {
			return to("attack")
		}
		if l.Level > 0 {
			return to("suspect")
		}
		m.State = "normal"
	case "suspect":
		switch {
		case hot:
			return to("attack")
		case l.Level == 0:
			return to("normal")
		case now-m.Since >= surgeHold:
			return to("surge")
		}
	case "surge":
		switch {
		case hot:
			return to("attack")
		case l.Level == 0 && now-m.Calm >= calmHold:
			return to("normal")
		}
	case "attack":
		if l.Level < 2 {
			return to("recovering")
		}
	case "recovering":
		switch {
		case l.Level == 2:
			return to("attack")
		case l.Level == 0 && now-m.Calm >= calmHold:
			return to("normal")
		}
	}
	return m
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

// minuteTraffic: an object's traffic in one minute, with who sent most of it.
type minuteTraffic struct {
	req, ips, err5 float64
	top            []string // the busiest addresses
	topShare       float64  // share of requests from the 10 busiest
	countries      []string // where most of it came from
}

func (a *App) objectMinute(host string, minute int64) map[string]*minuteTraffic {
	cur := map[string]*minuteTraffic{}
	rows, err := a.db.Query(`SELECT object, ip, req, country FROM sec_hits WHERE host=? AND minute=? ORDER BY object, req DESC`, host, minute)
	if err != nil {
		return cur
	}
	byCountry := map[string]map[string]float64{}
	for rows.Next() {
		var o, ip, c string
		var n float64
		rows.Scan(&o, &ip, &n, &c)
		t := cur[o]
		if t == nil {
			t = &minuteTraffic{}
			cur[o] = t
			byCountry[o] = map[string]float64{}
		}
		t.req += n
		t.ips++
		if len(t.top) < 10 {
			t.top = append(t.top, ip)
			t.topShare += n
		}
		if c != "" {
			byCountry[o][c] += n
		}
	}
	rows.Close()
	for o, t := range cur {
		if t.req > 0 {
			t.topShare /= t.req
		}
		cs := byCountry[o]
		for len(t.countries) < 3 && len(cs) > 0 {
			best, bn := "", -1.0
			for c, n := range cs {
				if n > bn || n == bn && c < best {
					best, bn = c, n
				}
			}
			t.countries = append(t.countries, best)
			delete(cs, best)
		}
	}
	// 5xx answers, from the site statistics of the same minute
	for key, id := range a.siteIDsByKey(host) {
		t := cur["site:"+strconv.FormatInt(id, 10)]
		if t == nil {
			continue
		}
		var e5 float64
		a.db.QueryRow(`SELECT COALESCE(json_extract(data, '$.status."5xx"'), 0) FROM site_stats_min WHERE host=? AND site=? AND ts=?`, host, key, minute).Scan(&e5)
		t.err5 = e5
	}
	return cur
}

// attackShape: a flood from a handful of addresses (CC) or from everywhere (DDoS).
func attackShape(t *minuteTraffic) string {
	if t != nil && t.topShare >= 0.5 {
		return "cc"
	}
	return "ddos"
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
	cur := map[string]*minuteTraffic{}
	if last > 0 && now-last < 600 {
		cur = a.objectMinute(host, last)
	}
	states := map[string]attackMem{}
	rows, err := a.db.Query(`SELECT object, state, since, detail FROM sec_attack WHERE host=?`, host)
	if err == nil {
		for rows.Next() {
			var o, d string
			var m attackMem
			rows.Scan(&o, &m.State, &m.Since, &d)
			json.Unmarshal([]byte(d), &m)
			states[o] = m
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
		t := cur[o]
		if t == nil {
			t = &minuteTraffic{}
		}
		errRate := 0.0
		if t.req > 0 {
			errRate = t.err5 / t.req
		}
		l := classifyTraffic(t.req, t.ips, errRate, learned[o], factor)
		st := states[o]
		next := nextAttackState(st, now, l)
		detail := map[string]any{"req": int(t.req), "ips": int(t.ips), "why": l.Why, "ratio": int(l.Ratio + 0.5), "shape": attackShape(t),
			"countries": t.countries, "err_rate": int(errRate * 100), "hot": next.Hot, "calm": next.Calm}
		if next.State == "normal" && (st.State == "" || st.State == "normal") {
			if st.State == "" {
				continue // nothing to remember about a quiet object
			}
			a.db.Exec(`UPDATE sec_attack SET detail=? WHERE host=? AND object=?`, mustJSON(detail), host, o)
			continue
		}
		if next.State == st.State {
			if st.State == "attack" { // keep the peak for the report
				var peak int
				a.db.QueryRow(`SELECT COALESCE(json_extract(detail,'$.peak'),0) FROM sec_attack WHERE host=? AND object=?`, host, o).Scan(&peak)
				detail["peak"] = max(peak, int(t.req))
			}
			a.db.Exec(`UPDATE sec_attack SET detail=? WHERE host=? AND object=?`, mustJSON(detail), host, o)
			continue
		}
		detail["peak"] = int(t.req)
		a.db.Exec(`INSERT INTO sec_attack(host, object, state, since, detail) VALUES(?,?,?,?,?)
			ON CONFLICT(host, object) DO UPDATE SET state=excluded.state, since=excluded.since, detail=excluded.detail`, host, o, next.State, next.Since, string(mustJSON(detail)))
		a.attackStep(ctx, host, o, st.State, next.State, t, l, learned[o])
		a.hub.publish(event{Type: "security", Data: map[string]any{"host": host, "attack": o, "state": next.State}})
	}
}

// attackStep does what a change of state calls for.
func (a *App) attackStep(ctx context.Context, host, o, from, to string, t *minuteTraffic, l trafficLevel, b *secBaseline) {
	now := time.Now().Unix()
	name := a.objectName(host, o)
	preset := a.attackPreset()
	shape := attackShape(t)
	switch {
	case to == "surge":
		// a small surge: handled quietly, reported later
		action := "recorded"
		if preset != "notify" && a.limitObject(ctx, host, o) {
			action = "rate"
		}
		a.db.Exec(`INSERT INTO sec_alerts(host, ts, level, object, title, reasons, action) VALUES(?,?,?,?,?,?,?)`,
			host, now, "surge", o, l.Why, mustJSON(map[string]any{"req": int(t.req), "ips": int(t.ips), "ratio": int(l.Ratio + 0.5), "shape": shape}), action)
	case to == "attack" && from != "recovering":
		done := a.defend(ctx, host, o, b, preset)
		variant := "notify"
		switch {
		case done.cf:
			variant = "cf"
		case done.tightened && done.cfMissing:
			variant = "no_cf"
		case done.tightened:
			variant = "tightened"
		}
		a.db.Exec(`INSERT INTO sec_alerts(host, ts, level, object, title, reasons, action) VALUES(?,?,?,?,?,?,?)`,
			host, now, "attack", o, l.Why, mustJSON(map[string]any{"req": int(t.req), "ips": int(t.ips), "ratio": int(l.Ratio + 0.5), "shape": shape, "countries": t.countries}), variant)
		if r, ok := a.alertRule("sec_attack"); ok {
			a.fire(r, host+"|"+o, host, map[string]any{"object": name, "req": int(t.req), "ips": int(t.ips), "why": l.Why,
				"ratio": int(l.Ratio + 0.5), "shape": shape, "countries": strings.Join(t.countries, ", "), "variant": variant})
		}
	case to == "normal" && (from == "recovering" || from == "surge"):
		if from == "recovering" {
			a.resolve("sec_attack", host+"|"+o)
		}
		a.standDown(ctx, host, o)
	}
}

func (a *App) attackPreset() string {
	return firstNonEmpty(a.setting("security.attack_preset"), "tighten_cf")
}

var attackActor = change.Actor{Type: "system", ID: "attack", Name: "Berth", Via: "system", IP: "127.0.0.1"}

type defended struct{ tightened, cf, cfMissing bool }

// limitObject puts a per-address rate limit on an object (taken back by standDown).
func (a *App) limitObject(ctx context.Context, host, obj string) bool {
	if !strings.HasPrefix(obj, "site:") {
		return false
	}
	return a.addAttackRule(ctx, host, obj, SecSpec{Requests: 120, Window: 60}, "rate")
}

func (a *App) addAttackRule(ctx context.Context, host, obj string, spec SecSpec, kind string) bool {
	raw, _ := json.Marshal(map[string]any{"scope": scopeObject, "target": obj, "kind": kind, "spec": spec, "origin": "auto_attack", "confirm_self": true})
	c, err := a.pipe.Run(ctx, attackActor, host, "sec.rule.set", raw)
	if err != nil {
		log.Printf("attack response on %s %s: %s: %v", host, obj, kind, err)
		return false
	}
	res, _ := json.Marshal(c.Result)
	var got struct{ ID int64 }
	if json.Unmarshal(res, &got) != nil || got.ID == 0 {
		return false
	}
	a.pushAttackUndo(host, obj, attackUndo{Kind: "sec.rule.delete", Params: mustJSON(map[string]any{"id": got.ID})})
	return true
}

func (a *App) pushAttackUndo(host, obj string, u attackUndo) {
	var j string
	a.db.QueryRow(`SELECT undo FROM sec_attack WHERE host=? AND object=?`, host, obj).Scan(&j)
	var undo []attackUndo
	json.Unmarshal([]byte(j), &undo)
	undo = append(undo, u)
	a.db.Exec(`UPDATE sec_attack SET undo=? WHERE host=? AND object=?`, string(mustJSON(undo)), host, obj)
}

// defend tightens an object under attack and remembers how to undo it. With Cloudflare in
// front, Cloudflare's challenge does the scrubbing and visitors from anywhere can still pass
// it; without, the edge falls back to letting only the usual countries through.
func (a *App) defend(ctx context.Context, host, obj string, b *secBaseline, preset string) defended {
	var d defended
	if preset == "notify" || !strings.HasPrefix(obj, "site:") {
		return d
	}
	var hasRate bool
	var j string
	a.db.QueryRow(`SELECT undo FROM sec_attack WHERE host=? AND object=?`, host, obj).Scan(&j)
	hasRate = strings.Contains(j, "sec.rule.delete") // already limited during the surge
	if hasRate || a.limitObject(ctx, host, obj) {
		d.tightened = true
	}
	if preset == "tighten_cf" {
		if u := a.cfUnderAttack(ctx, host, obj); u != nil {
			a.pushAttackUndo(host, obj, *u)
			d.cf = true
		} else {
			d.cfMissing = true
		}
	} else {
		d.cfMissing = !a.siteOnCloudflare(ctx, host, obj)
	}
	if !d.cf && b != nil && b.Ready {
		items := []string{"lan", "trusted"}
		for c := range b.Countries {
			if c != "LAN" {
				items = append(items, "country:"+c)
			}
		}
		if len(items) > 2 && a.addAttackRule(ctx, host, obj, SecSpec{Allow: items}, "source") {
			d.tightened = true
		}
	}
	return d
}

// cfZone: the Cloudflare account and zone an object's site name belongs to, if any.
func (a *App) cfZone(ctx context.Context, host, obj string) (integration, zoneID, zoneName string) {
	id, _ := strconv.ParseInt(strings.TrimPrefix(obj, "site:"), 10, 64)
	sites, _ := a.sites(host)
	var domain string
	for _, s := range sites {
		if s.ID == id {
			domain = s.Primary()
		}
	}
	if domain == "" {
		return
	}
	zones, _, ins := a.accountZones(ctx)
	for _, in := range ins {
		if in.Kind != "cloudflare" {
			continue
		}
		for _, z := range zones[in.ID] {
			if domain == z.Name || strings.HasSuffix(domain, "."+z.Name) {
				return in.ID, z.ID, z.Name
			}
		}
	}
	return
}

// cfCoverage: which public sites Cloudflare could scrub for, and which it could not.
func (a *App) cfCoverage(ctx context.Context, host string) map[string]any {
	connected := false
	if ins, _ := a.integrations(); ins != nil {
		for _, in := range ins {
			connected = connected || in.Kind == "cloudflare"
		}
	}
	covered, uncovered := []string{}, []string{}
	sites, _ := a.sites(host)
	for _, s := range sites {
		if !s.Enabled || s.Target.Type == "redirect" || seoDomain(s) == "" {
			continue // local names and redirects: nothing to scrub
		}
		if connected && a.siteOnCloudflare(ctx, host, "site:"+strconv.FormatInt(s.ID, 10)) {
			covered = append(covered, s.Primary())
		} else {
			uncovered = append(uncovered, s.Primary())
		}
	}
	return map[string]any{"connected": connected, "covered": covered, "uncovered": uncovered}
}

func (a *App) siteOnCloudflare(ctx context.Context, host, obj string) bool {
	_, z, _ := a.cfZone(ctx, host, obj)
	return z != ""
}

// cfUnderAttack switches the object's Cloudflare zone to "under attack", when it has one.
func (a *App) cfUnderAttack(ctx context.Context, host, obj string) *attackUndo {
	in, zid, zname := a.cfZone(ctx, host, obj)
	if zid == "" {
		return nil
	}
	raw, _ := json.Marshal(map[string]any{"integration": in, "zone": zid, "zone_name": zname, "level": "under_attack"})
	c, err := a.pipe.Run(ctx, attackActor, host, "cf.attack_mode", raw)
	if err != nil || c.Undo == nil {
		if err != nil {
			log.Printf("attack response on %s %s: cloudflare: %v", host, obj, err)
		}
		return nil
	}
	return &attackUndo{Kind: c.Undo.Kind, Params: c.Undo.Params}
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
	// once: attacks used to be "notify only" on relaxed machines; a large attack is now
	// scrubbed by Cloudflare where a site has it (small surges are only rate limited)
	startHooks = append(startHooks, func(a *App, ctx context.Context) {
		if a.setting("security.attack_v2") == "" {
			if a.setting("security.attack_preset") == "notify" {
				a.setSetting("security.attack_preset", "tighten_cf")
			}
			a.setSetting("security.attack_v2", "1")
		}
	})
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/hosts/{host}/security/attack", a.authed("network.view", func(w http.ResponseWriter, r *http.Request) {
			host := r.PathValue("host")
			writeJSON(w, 200, map[string]any{"items": a.attackState(host), "preset": a.attackPreset(),
				"factor": max(a.settingInt("security.attack_factor", 5), 2), "cloudflare": a.cfCoverage(r.Context(), host)})
		}))
	})
}
