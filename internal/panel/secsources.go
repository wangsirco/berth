package panel

// Who is visiting, and how worried to be about each visitor. Every address gets a profile
// (kept 30 days): where it is from, what it visited, with which client, and anything bad
// it did. The profile becomes a score with a written reason for every point; the score
// decides what happens:
//
//   70+     clearly malicious → banned automatically (longer each time) and reported now
//   40–69   suspicious        → reported now, with buttons to ban or ignore
//   below   new visitors      → in the daily report; for private objects, reported now
//
// The counters halve every day, so an old mistake fades instead of following an address.

import (
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/agent/accesslog"
	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
)

type secSource struct {
	Host      string      `json:"host"`
	IP        string      `json:"ip"`
	FirstSeen int64       `json:"first_seen"`
	LastSeen  int64       `json:"last_seen"`
	Country   string      `json:"country"`
	Kind      string      `json:"kind"`
	Client    string      `json:"client"`
	Objects   []string    `json:"objects"`
	Req       int64       `json:"req"`
	Err       int64       `json:"err"`
	Scans     int64       `json:"scans"`
	Denied    int64       `json:"denied"`
	AuthFail  int64       `json:"auth_fail"`
	WAF       int64       `json:"waf"`
	PortScan  int64       `json:"portscan"`
	Rep       []string    `json:"rep"`
	Cloud     bool        `json:"cloud"`
	Score     int         `json:"score"`
	Level     string      `json:"level"`
	Reasons   []secReason `json:"reasons"`
	Trusted   bool        `json:"trusted"`
	Note      string      `json:"note,omitempty"`
	Banned    bool        `json:"banned,omitempty"`
}

// secReason: one line of "why this score".
type secReason struct {
	Code   string `json:"code"`
	N      int64  `json:"n,omitempty"`
	Points int    `json:"points"`
	Object string `json:"object,omitempty"`
}

const secSourceCols = `host, ip, first_seen, last_seen, country, kind, client, objects, req, err, scans, denied, auth_fail, waf, portscan, cloud, rep, score, level, reasons, trusted, note`

func scanSource(r interface{ Scan(...any) error }) (secSource, error) {
	var s secSource
	var objs, rep, reasons string
	var trusted, cloud int
	err := r.Scan(&s.Host, &s.IP, &s.FirstSeen, &s.LastSeen, &s.Country, &s.Kind, &s.Client, &objs, &s.Req, &s.Err, &s.Scans, &s.Denied,
		&s.AuthFail, &s.WAF, &s.PortScan, &cloud, &rep, &s.Score, &s.Level, &reasons, &trusted, &s.Note)
	s.Cloud = cloud == 1
	json.Unmarshal([]byte(objs), &s.Objects)
	if rep != "" {
		s.Rep = strings.Split(rep, ",")
	}
	json.Unmarshal([]byte(reasons), &s.Reasons)
	s.Trusted = trusted == 1
	if s.Objects == nil {
		s.Objects = []string{}
	}
	if s.Reasons == nil {
		s.Reasons = []secReason{}
	}
	return s, err
}

// objCtx: what scoring needs to know about the objects a source visited.
type objCtx struct {
	Sensitivity string
	Clients     []string // accepted clients ("" any)
	Baseline    *secBaseline
}

// scoreSource turns a profile into a score with reasons (see the table in the design).
func scoreSource(s secSource, objs map[string]objCtx) (int, []secReason) {
	var rs []secReason
	add := func(code string, n int64, pts int, obj string) {
		if pts > 0 {
			rs = append(rs, secReason{Code: code, N: n, Points: pts, Object: obj})
		}
	}
	// search engines, AI crawlers, link previews and monitors are expected visitors: the
	// circumstantial signs below say nothing about them; only what they actually do counts
	known := goodBot(s.Kind)
	// what the visitor actually did
	if s.PortScan > 0 {
		add("portscan", s.PortScan, 50, "")
	}
	add("waf", s.WAF, int(min(s.WAF*15, 45)), "")
	add("auth_fail", s.AuthFail, int(min(s.AuthFail*8, 40)), "")
	add("scans", s.Scans, int(min(s.Scans*6, 30)), "")
	// circumstantial: never enough on their own for a ban (see secLevel)
	if len(s.Rep) > 0 {
		add("rep", int64(len(s.Rep)), 30, "")
	}
	if s.Kind == "scanner" {
		add("scanner", 0, 20, "") // internet-wide surveys (Censys, Shodan…) as much as attack tools
	}
	if !known {
		add("denied", s.Denied, int(min(s.Denied*3, 10)), "")
	}
	for _, o := range s.Objects {
		c, ok := objs[o]
		if !ok {
			continue
		}
		if c.Sensitivity == "private" && len(c.Clients) > 0 && !acceptedClient(c.Clients, s) && !known {
			add("client", 0, 20, o)
		}
		if b := c.Baseline; b != nil && !known {
			if s.Country != "" && s.Country != "LAN" && !b.knownCountry(s.Country) {
				add("new_country", 0, 5, o)
			}
			if b.Ready && !b.knownClient(s) {
				add("unusual", 0, 10, o)
			}
		}
	}
	if s.Cloud && !known {
		add("cloud", 0, 5, "")
	}
	// one line per reason code (several objects can say the same)
	seen := map[string]bool{}
	var out []secReason
	total := 0
	for _, r := range rs {
		if seen[r.Code] {
			continue
		}
		seen[r.Code] = true
		out = append(out, r)
		total += r.Points
	}
	return min(total, 100), out
}

// goodBot: kinds of programs a public site normally welcomes
func goodBot(kind string) bool {
	return kind == "search" || kind == "ai" || kind == "social" || kind == "monitor"
}

// hardEvidence: something only an attacker does — repeated WAF blocks, many failed
// sign-ins, a port scan, or probing many sensitive paths. Without it nobody is banned
// automatically, however high the circumstantial score.
func hardEvidence(s secSource) bool {
	return s.WAF >= 2 || s.AuthFail >= 5 || s.PortScan > 0 || s.Scans >= 5
}

func acceptedClient(clients []string, s secSource) bool {
	if contains(clients, s.Client) && s.Client != "" {
		return true
	}
	return s.Client == "" && s.Kind == "" && contains(clients, "browser")
}

// secLevel: what a score means, with tolerance built in. Malicious needs the ban score and
// hard evidence; suspicious needs 55 and either hard evidence or a few requests (one stray
// request from a listed network is not worth anyone's attention).
func secLevel(s secSource, score, banAt int) string {
	hard := hardEvidence(s)
	switch {
	case score >= banAt && hard:
		return "malicious"
	case score >= 55 && (hard || s.Req >= 3):
		return "suspicious"
	}
	return ""
}

// ---- taking in what the agents saw ----

// ingestSources records one minute of one site's visitors (called while collecting stats).
func (a *App) ingestSources(tx *sql.Tx, host string, siteIDs map[string]int64, m *accesslog.Minute) {
	if len(m.Sources) == 0 {
		return
	}
	obj := "site:" + strconv.FormatInt(siteIDs[m.Site], 10)
	if siteIDs[m.Site] == 0 {
		return
	}
	for ip, s := range m.Sources {
		if net.ParseIP(ip) == nil {
			continue
		}
		tx.Exec(`INSERT INTO sec_hits(host, object, ip, minute, req, denied, client, kind, country) VALUES(?,?,?,?,?,?,?,?,?)`,
			host, obj, ip, m.TS, s.Req, s.Denied, s.Client, s.Kind, s.Country)
		var objs string
		isNew := tx.QueryRow(`SELECT objects FROM sec_sources WHERE host=? AND ip=?`, host, ip).Scan(&objs) != nil
		var l []string
		json.Unmarshal([]byte(objs), &l)
		newHere := !contains(l, obj)
		if newHere && len(l) < 30 {
			l = append(l, obj)
		}
		lb, _ := json.Marshal(append([]string{}, l...))
		cloud := 0
		if s.Cloud {
			cloud = 1
		}
		if isNew {
			tx.Exec(`INSERT INTO sec_sources(host, ip, first_seen, last_seen, country, kind, client, objects, req, err, scans, denied, auth_fail)
				VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, host, ip, m.TS, m.TS+60, s.Country, s.Kind, s.Client, string(lb), s.Req, s.Err, s.Scans, s.Denied, s.AuthFail)
		} else {
			tx.Exec(`UPDATE sec_sources SET last_seen=MAX(last_seen, ?), country=CASE WHEN ?<>'' THEN ? ELSE country END,
				kind=CASE WHEN ?<>'' THEN ? ELSE kind END, client=CASE WHEN ?<>'' THEN ? ELSE client END, objects=?,
				req=req+?, err=err+?, scans=scans+?, denied=denied+?, auth_fail=auth_fail+? WHERE host=? AND ip=?`,
				m.TS+60, s.Country, s.Country, s.Kind, s.Kind, s.Client, s.Client, string(lb), s.Req, s.Err, s.Scans, s.Denied, s.AuthFail, host, ip)
		}
		if cloud == 1 {
			tx.Exec(`UPDATE sec_sources SET cloud=1 WHERE host=? AND ip=?`, host, ip)
		}
		if newHere {
			// a first visit to this object: remembered for the stranger check
			tx.Exec(`INSERT INTO sec_alerts(host, ts, level, ip, object, title, reasons, action) VALUES(?,?,?,?,?,?,?,?)`,
				host, m.TS, "new", ip, obj, s.Country, "[]", "pending")
		}
	}
	m.Sources = nil // not stored with the traffic statistics
}

// siteIDsByKey: the stats key of each site (its primary domain) → id
func (a *App) siteIDsByKey(host string) map[string]int64 {
	out := map[string]int64{}
	sites, _ := a.sites(host)
	for _, s := range sites {
		out[s.Primary()] = s.ID
	}
	return out
}

// addSignals folds in WAF hits and failed sign-ins since the last pass.
func (a *App) addSignals(host string) {
	key := "security.signals_at." + host
	since, _ := strconv.ParseInt(a.setting(key), 10, 64)
	now := time.Now().Unix()
	if since == 0 {
		since = now - 3600
	}
	rows, err := a.db.Query(`SELECT ip, COUNT(*) FROM waf_events WHERE host=? AND blocked=1 AND ts>? AND ts<=? GROUP BY ip`, host, since, now)
	if err == nil {
		type kv struct {
			ip string
			n  int64
		}
		var l []kv
		for rows.Next() {
			var x kv
			rows.Scan(&x.ip, &x.n)
			l = append(l, x)
		}
		rows.Close()
		for _, x := range l {
			a.touchSource(host, x.ip, now)
			a.db.Exec(`UPDATE sec_sources SET waf=waf+? WHERE host=? AND ip=?`, x.n, host, x.ip)
		}
	}
	rows, err = a.db.Query(`SELECT ip, SUM(count) FROM auth_failures WHERE host=? AND ts>? AND ts<=? AND kind<>'waf' GROUP BY ip`, host, since, now)
	if err == nil {
		type kv struct {
			ip string
			n  int64
		}
		var l []kv
		for rows.Next() {
			var x kv
			rows.Scan(&x.ip, &x.n)
			l = append(l, x)
		}
		rows.Close()
		for _, x := range l {
			a.touchSource(host, x.ip, now)
			a.db.Exec(`UPDATE sec_sources SET auth_fail=auth_fail+? WHERE host=? AND ip=?`, x.n, host, x.ip)
		}
	}
	a.setSetting(key, strconv.FormatInt(now, 10))
}

// touchSource makes sure a profile exists (for signals that do not come with a visit).
func (a *App) touchSource(host, ip string, ts int64) {
	if net.ParseIP(ip) == nil {
		return
	}
	a.db.Exec(`INSERT INTO sec_sources(host, ip, first_seen, last_seen) VALUES(?,?,?,?) ON CONFLICT(host, ip) DO UPDATE SET last_seen=MAX(last_seen, excluded.last_seen)`, host, ip, ts, ts)
}

// ---- judging ----

// protectedAddr: never banned automatically — trusted list, private networks, loopback,
// addresses administrators signed in from in the last 30 days.
func (a *App) protectedAddr(ip net.IP, admins []string) bool {
	if ip == nil || ip.IsLoopback() || inNets(ip, privateNets) || a.whitelisted(ip) {
		return true
	}
	return contains(admins, ip.String())
}

// threatLadder: how long an automatic ban for a threat lasts, by repeat.
var threatLadder = []time.Duration{time.Hour, 24 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour}

// autoBan bans an address on a host and records it like any other change.
func (a *App) autoBan(ctx context.Context, host string, ip net.IP, source, reason string, ladder []time.Duration, alertParams map[string]any) (int, bool) {
	now := time.Now()
	var n int
	a.db.QueryRow(`SELECT COUNT(*) FROM bans WHERE host=? AND addr=? AND `+activeBan, host, ip.String(), now.Unix()).Scan(&n)
	if n > 0 {
		return 0, false
	}
	var strikes int
	a.db.QueryRow(`SELECT COUNT(*) FROM bans WHERE host=? AND addr=? AND source IN ('bruteforce','waf','threat') AND created_at > ?`, host, ip.String(), now.AddDate(0, 0, -30).Unix()).Scan(&strikes)
	d := ladder[min(strikes, len(ladder)-1)]
	res, err := a.db.Exec(`INSERT INTO bans(host, addr, reason, source, layers, created_by, created_at, expires_at, strike) VALUES(?,?,?,?,?,?,?,?,?)`,
		host, ip.String(), reason, source, `["local"]`, "berth", now.Unix(), now.Add(d).Unix(), strikes+1)
	if err != nil {
		return 0, false
	}
	id, _ := res.LastInsertId()
	minutes := int(d / time.Minute)
	a.pipe.Record(change.Actor{Type: "system", ID: source, Name: "berth", Via: "system", IP: "127.0.0.1"}, host, "ban.add",
		map[string]any{"addr": ip.String(), "minutes": minutes, "reason": reason}, change.Plan{
			Summary: "plan.ban.threat", SummaryP: map[string]any{"addr": ip.String(), "reason": reason, "minutes": minutes}, Risk: change.RiskLow})
	if alertParams != nil {
		if r, ok := a.alertRule("ban_added"); ok && source != "threat" {
			alertParams["minutes"] = minutes
			a.once(r, strconv.FormatInt(id, 10), host, alertParams)
		}
	}
	a.pushBans(ctx, host)
	a.hub.publish(event{Type: "ban", Data: map[string]any{"host": host}})
	return minutes, true
}

// judgeSources scores the profiles that changed and acts on them.
func (a *App) judgeSources(ctx context.Context, host string) {
	if a.setting("security.sources") == "0" {
		return
	}
	admins := a.adminIPs()
	objs := a.secObjCtx(host)
	now := time.Now().Unix()
	rows, err := a.db.Query(`SELECT `+secSourceCols+` FROM sec_sources WHERE host=? AND last_seen >= scored_at`, host)
	if err != nil {
		return
	}
	var list []secSource
	for rows.Next() {
		if s, err := scanSource(rows); err == nil {
			list = append(list, s)
		}
	}
	rows.Close()
	rules := a.secRules(host)
	exc := a.secExceptions(host)
	meta := a.secMeta(host)
	for _, s := range list {
		ip := net.ParseIP(s.IP)
		s.Rep = repOf(ip)
		score, reasons := scoreSource(s, objs)
		banAt := a.settingInt("security.ban_score", 85)
		for _, o := range s.Objects {
			if e := mergeEffective(rules, exc, o, meta[o].Tags); e.BanScore > 0 && e.BanScore < banAt {
				banAt = e.BanScore
			}
		}
		level := secLevel(s, score, banAt)
		if s.Trusted || a.protectedAddr(ip, admins) {
			level = "" // still scored and shown, never acted on
		}
		rb, _ := json.Marshal(reasons)
		a.db.Exec(`UPDATE sec_sources SET score=?, level=?, reasons=?, rep=?, scored_at=? WHERE host=? AND ip=?`,
			score, level, string(rb), strings.Join(s.Rep, ","), now+1, host, s.IP)
		if level == "" || level == s.Level && level != "malicious" {
			continue // nothing new to say
		}
		s.Score, s.Level, s.Reasons = score, level, reasons
		private := false
		for _, o := range s.Objects {
			private = private || objs[o].Sensitivity == "private"
		}
		a.secAct(ctx, host, s, ip, private)
	}
	a.strangers(host, objs)
}

// secAct does what a level calls for and writes the alert record. Like the big providers'
// consoles, a verdict about one address is not a page: it goes into the security report.
// Only one case asks for a person now — something clearly malicious going for a private
// object (a password manager, the panel, a home service) while automatic bans are off.
func (a *App) secAct(ctx context.Context, host string, s secSource, ip net.IP, private bool) {
	rb, _ := json.Marshal(s.Reasons)
	obj := ""
	if len(s.Objects) > 0 {
		obj = s.Objects[len(s.Objects)-1]
	}
	action := "report"
	params := map[string]any{"addr": s.IP, "score": s.Score, "country": s.Country, "why": reasonText(s.Reasons), "object": obj}
	if s.Level == "malicious" {
		if a.setting("security.autoban") == "0" {
			if private {
				action = "notified"
				params["variant"] = "decide"
			}
		} else if minutes, ok := a.autoBan(ctx, host, ip, "threat", "threat:"+strconv.Itoa(s.Score), threatLadder, nil); ok {
			action = "banned:" + strconv.Itoa(minutes)
		} else {
			return // already banned
		}
	}
	a.db.Exec(`INSERT INTO sec_alerts(host, ts, level, ip, object, title, reasons, action) VALUES(?,?,?,?,?,?,?,?)`,
		host, time.Now().Unix(), s.Level, s.IP, obj, s.Country, string(rb), action)
	if action == "notified" {
		a.secNotify(host, "sec_malicious", s.IP, params)
	}
	a.hub.publish(event{Type: "security", Data: map[string]any{"host": host, "ip": s.IP, "level": s.Level}})
}

// strangers: first visits to private objects are reported at once; others wait for the
// daily report.
func (a *App) strangers(host string, objs map[string]objCtx) {
	rows, err := a.db.Query(`SELECT id, ip, object FROM sec_alerts WHERE host=? AND level='new' AND action='pending'`, host)
	if err != nil {
		return
	}
	type nv struct {
		id      int64
		ip, obj string
	}
	var l []nv
	for rows.Next() {
		var x nv
		rows.Scan(&x.id, &x.ip, &x.obj)
		l = append(l, x)
	}
	rows.Close()
	admins := a.adminIPs()
	for _, x := range l {
		action := "report"
		ip := net.ParseIP(x.ip)
		if (objs[x.obj].Sensitivity == "private" || a.setting("security.stranger_all") == "1") && !a.protectedAddr(ip, admins) {
			action = "notified"
			var country string
			a.db.QueryRow(`SELECT country FROM sec_sources WHERE host=? AND ip=?`, host, x.ip).Scan(&country)
			a.secNotify(host, "sec_stranger", x.ip+"|"+x.obj, map[string]any{"addr": x.ip, "country": country, "object": a.objectName(host, x.obj)})
		} else if a.protectedAddr(ip, admins) {
			action = "known"
		}
		a.db.Exec(`UPDATE sec_alerts SET action=? WHERE id=?`, action, x.id)
	}
}

func (a *App) objectName(host, id string) string {
	for _, o := range a.secObjects(host) {
		if o.ID == id {
			return o.Name
		}
	}
	return id
}

func reasonText(l []secReason) string {
	var p []string
	for _, r := range l {
		p = append(p, r.Code)
	}
	return strings.Join(p, ",")
}

// secNotify sends an alert unless the same subject was reported within the hour, or it is
// quiet time (then it waits for the morning digest).
func (a *App) secNotify(host, rule, subject string, params map[string]any) {
	r, ok := a.alertRule(rule)
	if !ok {
		return
	}
	key := "security.notified." + rule + "." + subject
	if t, _ := strconv.ParseInt(a.setting(key), 10, 64); time.Since(time.Unix(t, 0)) < time.Hour {
		return
	}
	if rule != "sec_malicious" && a.quietNow(time.Now()) {
		a.db.Exec(`UPDATE sec_alerts SET action='held' WHERE id=(SELECT MAX(id) FROM sec_alerts WHERE host=? AND ip=?)`, host, params["addr"])
		return
	}
	a.setSetting(key, strconv.FormatInt(time.Now().Unix(), 10))
	a.once(r, subject, host, params)
}

// quietNow: inside the quiet hours (setting security.quiet, e.g. "23:00-07:30")?
func (a *App) quietNow(t time.Time) bool {
	q := a.setting("security.quiet")
	parts := strings.Split(q, "-")
	if len(parts) != 2 {
		return false
	}
	from, err1 := time.Parse("15:04", strings.TrimSpace(parts[0]))
	to, err2 := time.Parse("15:04", strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil {
		return false
	}
	m := t.Hour()*60 + t.Minute()
	f, e := from.Hour()*60+from.Minute(), to.Hour()*60+to.Minute()
	if f <= e {
		return m >= f && m < e
	}
	return m >= f || m < e
}

// releaseHeld: after quiet hours, one message for everything held back.
func (a *App) releaseHeld(host string) {
	if a.quietNow(time.Now()) {
		return
	}
	var n int
	a.db.QueryRow(`SELECT COUNT(*) FROM sec_alerts WHERE host=? AND action='held'`, host).Scan(&n)
	if n == 0 {
		return
	}
	a.db.Exec(`UPDATE sec_alerts SET action='notified' WHERE host=? AND action='held'`, host)
	if r, ok := a.alertRule("sec_suspicious"); ok {
		a.once(r, "digest:"+strconv.FormatInt(time.Now().Unix(), 10), host, map[string]any{"addr": strconv.Itoa(n), "digest": n, "why": "quiet", "score": 0, "country": "", "object": ""})
	}
}

// secObjCtx: sensitivity, accepted clients and learned habits of each object.
func (a *App) secObjCtx(host string) map[string]objCtx {
	rules := a.secRules(host)
	exc := a.secExceptions(host)
	out := map[string]objCtx{}
	learned := a.baselines(host)
	for _, o := range a.secObjects(host) {
		e := mergeEffective(rules, exc, o.ID, o.Tags)
		out[o.ID] = objCtx{Sensitivity: o.Sensitivity, Clients: e.Clients, Baseline: learned[o.ID]}
	}
	return out
}

// decaySources halves the counters once a day and forgets quiet addresses after 30 days.
func (a *App) decaySources() {
	day := time.Now().Format("2006-01-02")
	if a.setting("security.decayed") == day {
		return
	}
	a.db.Exec(`UPDATE sec_sources SET err=err/2, scans=scans/2, denied=denied/2, auth_fail=auth_fail/2, waf=waf/2, portscan=portscan/2, scored_at=0`)
	cut := time.Now().AddDate(0, 0, -30).Unix()
	a.db.Exec(`DELETE FROM sec_sources WHERE last_seen < ?`, cut)
	a.db.Exec(`DELETE FROM sec_hits WHERE minute < ?`, time.Now().AddDate(0, 0, -7).Unix())
	a.db.Exec(`DELETE FROM sec_alerts WHERE ts < ?`, time.Now().AddDate(0, 0, -180).Unix())
	a.setSetting("security.decayed", day)
}

// ---- reading ----

func timeRange(r *http.Request, def time.Duration) (int64, int64) {
	now := time.Now().Unix()
	from, _ := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
	to, _ := strconv.ParseInt(r.URL.Query().Get("to"), 10, 64)
	if to <= 0 || to > now+60 {
		to = now
	}
	if from <= 0 || from >= to {
		from = to - int64(def/time.Second)
	}
	return from, to
}

func init() {
	change.Register(change.Kind{
		Name: "sec.source.mark", Perm: "network.manage", Scope: "system:write", Title: "kind.sec.source.mark",
		Params: change.ParamSchema{Props: map[string]change.Prop{"ip": {Type: "string"}, "trusted": {Type: "boolean", Desc: "known and fine: scored but never acted on"},
			"note": {Type: "string"}}, Required: []string{"ip"}},
		CLI: "berth security source {{.ip}} --trusted={{.trusted}}",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p struct {
				IP      string
				Trusted bool
			}
			json.Unmarshal(raw, &p)
			if net.ParseIP(p.IP) == nil {
				return change.Plan{}, errs.New(400, "ban.bad_addr", "addr", p.IP)
			}
			return change.Plan{Summary: "plan.sec.source.mark", SummaryP: map[string]any{"ip": p.IP, "trusted": p.Trusted}, Risk: change.RiskLow, Undoable: true}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct {
				IP      string
				Trusted bool
				Note    *string
			}
			json.Unmarshal(raw, &p)
			var was int
			var note string
			a.db.QueryRow(`SELECT trusted, note FROM sec_sources WHERE host=? AND ip=?`, env.Host, p.IP).Scan(&was, &note)
			a.touchSource(env.Host, p.IP, time.Now().Unix())
			t := 0
			if p.Trusted {
				t = 1
			}
			if p.Note != nil {
				a.db.Exec(`UPDATE sec_sources SET trusted=?, note=?, level=CASE WHEN ?=1 THEN '' ELSE level END WHERE host=? AND ip=?`, t, *p.Note, t, env.Host, p.IP)
			} else {
				a.db.Exec(`UPDATE sec_sources SET trusted=?, level=CASE WHEN ?=1 THEN '' ELSE level END WHERE host=? AND ip=?`, t, t, env.Host, p.IP)
			}
			a.db.Exec(`UPDATE sec_alerts SET handled=? WHERE host=? AND ip=? AND handled=''`, map[bool]string{true: "trusted", false: ""}[p.Trusted], env.Host, p.IP)
			return nil, &change.UndoRecipe{Kind: "sec.source.mark", Params: mustJSON(map[string]any{"ip": p.IP, "trusted": was == 1, "note": note})}, nil
		},
	})
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/hosts/{host}/security/sources", a.authed("network.view", func(w http.ResponseWriter, r *http.Request) {
			host := r.PathValue("host")
			from, to := timeRange(r, 24*time.Hour)
			q := `SELECT ` + secSourceCols + ` FROM sec_sources WHERE host=? AND last_seen>=? AND first_seen<=?`
			args := []any{host, from, to}
			switch lv := r.URL.Query().Get("level"); lv {
			case "malicious", "suspicious":
				q += ` AND level=?`
				args = append(args, lv)
			case "flagged":
				q += ` AND score>=40`
			case "new":
				q += ` AND first_seen>=?`
				args = append(args, from)
			}
			if o := r.URL.Query().Get("object"); o != "" {
				q += ` AND objects LIKE ?`
				args = append(args, `%"`+o+`"%`)
			}
			if s := r.URL.Query().Get("q"); s != "" {
				q += ` AND (ip LIKE ? OR country=? OR client=?)`
				args = append(args, s+"%", strings.ToUpper(s), s)
			}
			q += ` ORDER BY score DESC, req DESC LIMIT 500`
			rows, err := a.db.Query(q, args...)
			if err != nil {
				a.fail(w, r, err)
				return
			}
			defer rows.Close()
			out := []secSource{}
			banned := map[string]bool{}
			for _, b := range a.activeBans(host) {
				banned[b.Addr] = true
			}
			for rows.Next() {
				if s, err := scanSource(rows); err == nil {
					s.Banned = banned[s.IP]
					out = append(out, s)
				}
			}
			writeJSON(w, 200, map[string]any{"items": out, "from": from, "to": to})
		}))
		mux.HandleFunc("GET /api/v1/hosts/{host}/security/sources/{ip}", a.authed("network.view", func(w http.ResponseWriter, r *http.Request) {
			host, ip := r.PathValue("host"), r.PathValue("ip")
			s, err := scanSource(a.db.QueryRow(`SELECT `+secSourceCols+` FROM sec_sources WHERE host=? AND ip=?`, host, ip))
			if err != nil {
				a.fail(w, r, errs.New(404, "sec.no_source"))
				return
			}
			type hit struct {
				Object string `json:"object"`
				Minute int64  `json:"minute"`
				Req    int64  `json:"req"`
				Denied int64  `json:"denied"`
				Client string `json:"client"`
			}
			hits := []hit{}
			rows, _ := a.db.Query(`SELECT object, minute, req, denied, client FROM sec_hits WHERE host=? AND ip=? ORDER BY minute DESC LIMIT 300`, host, ip)
			if rows != nil {
				for rows.Next() {
					var h hit
					rows.Scan(&h.Object, &h.Minute, &h.Req, &h.Denied, &h.Client)
					hits = append(hits, h)
				}
				rows.Close()
			}
			bans := a.bans(`WHERE host=? AND addr=? ORDER BY id DESC LIMIT 20`, host, ip)
			writeJSON(w, 200, map[string]any{"source": s, "hits": hits, "bans": bans, "rep": repOf(net.ParseIP(ip))})
		}))
		mux.HandleFunc("GET /api/v1/hosts/{host}/security/alerts", a.authed("network.view", func(w http.ResponseWriter, r *http.Request) {
			host := r.PathValue("host")
			from, to := timeRange(r, 7*24*time.Hour)
			q := `SELECT id, ts, level, ip, object, title, reasons, action, handled FROM sec_alerts WHERE host=? AND ts>=? AND ts<=? AND level<>'new'`
			args := []any{host, from, to}
			if lv := r.URL.Query().Get("level"); lv != "" {
				q += ` AND level=?`
				args = append(args, lv)
			}
			if o := r.URL.Query().Get("object"); o != "" {
				q += ` AND object=?`
				args = append(args, o)
			}
			q += ` ORDER BY id DESC LIMIT 1000`
			rows, err := a.db.Query(q, args...)
			if err != nil {
				a.fail(w, r, err)
				return
			}
			defer rows.Close()
			type al struct {
				ID      int64       `json:"id"`
				TS      int64       `json:"ts"`
				Level   string      `json:"level"`
				IP      string      `json:"ip"`
				Object  string      `json:"object"`
				Country string      `json:"country"`
				Reasons []secReason `json:"reasons"`
				Action  string      `json:"action"`
				Handled string      `json:"handled,omitempty"`
			}
			out := []al{}
			for rows.Next() {
				var x al
				var rs string
				rows.Scan(&x.ID, &x.TS, &x.Level, &x.IP, &x.Object, &x.Country, &rs, &x.Action, &x.Handled)
				json.Unmarshal([]byte(rs), &x.Reasons)
				out = append(out, x)
			}
			writeJSON(w, 200, map[string]any{"items": out, "from": from, "to": to})
		}))
		mux.HandleFunc("GET /api/v1/hosts/{host}/security/bans", a.authed("network.view", func(w http.ResponseWriter, r *http.Request) {
			host := r.PathValue("host")
			from, to := timeRange(r, 7*24*time.Hour)
			writeJSON(w, 200, map[string]any{"items": a.bans(`WHERE host=? AND created_at>=? AND created_at<=? ORDER BY id DESC LIMIT 1000`, host, from, to), "from": from, "to": to})
		}))
		mux.HandleFunc("GET /api/v1/hosts/{host}/security/overview", a.authed("network.view", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, 200, a.secOverview(r.PathValue("host"), r))
		}))
	})
}

// secOverview: the numbers at the top of the security page and the home widget.
func (a *App) secOverview(host string, r *http.Request) map[string]any {
	from, to := timeRange(r, 24*time.Hour)
	var refused, visitors, sources, malicious, suspicious, newcomers int64
	a.db.QueryRow(`SELECT COALESCE(SUM(denied),0), COALESCE(SUM(req),0) FROM sec_hits WHERE host=? AND minute>=? AND minute<=?`, host, from, to).Scan(&refused, &visitors)
	a.db.QueryRow(`SELECT COUNT(*) FROM sec_sources WHERE host=? AND last_seen>=? AND first_seen<=?`, host, from, to).Scan(&sources)
	a.db.QueryRow(`SELECT COUNT(*) FROM sec_alerts WHERE host=? AND ts>=? AND ts<=? AND level='malicious'`, host, from, to).Scan(&malicious)
	a.db.QueryRow(`SELECT COUNT(*) FROM sec_alerts WHERE host=? AND ts>=? AND ts<=? AND level='suspicious'`, host, from, to).Scan(&suspicious)
	a.db.QueryRow(`SELECT COUNT(DISTINCT ip) FROM sec_alerts WHERE host=? AND ts>=? AND ts<=? AND level='new'`, host, from, to).Scan(&newcomers)
	countries := map[string]int64{}
	rows, _ := a.db.Query(`SELECT country, COUNT(DISTINCT ip) FROM sec_hits WHERE host=? AND minute>=? AND minute<=? AND country<>'' GROUP BY country`, host, from, to)
	if rows != nil {
		for rows.Next() {
			var c string
			var n int64
			rows.Scan(&c, &n)
			countries[c] = n
		}
		rows.Close()
	}
	// requests and refusals per hour, for the chart
	type pt struct {
		TS     int64 `json:"ts"`
		Req    int64 `json:"req"`
		Denied int64 `json:"denied"`
	}
	series := []pt{}
	step := int64(3600)
	if to-from > 8*86400 {
		step = 86400
	}
	rows, _ = a.db.Query(`SELECT (minute/?)*? AS t, SUM(req), SUM(denied) FROM sec_hits WHERE host=? AND minute>=? AND minute<=? GROUP BY t ORDER BY t`, step, step, host, from, to)
	if rows != nil {
		for rows.Next() {
			var p pt
			rows.Scan(&p.TS, &p.Req, &p.Denied)
			series = append(series, p)
		}
		rows.Close()
	}
	var top []secSource
	rows, _ = a.db.Query(`SELECT `+secSourceCols+` FROM sec_sources WHERE host=? AND last_seen>=? AND score>=40 ORDER BY score DESC, last_seen DESC LIMIT 8`, host, from)
	if rows != nil {
		for rows.Next() {
			if s, err := scanSource(rows); err == nil {
				top = append(top, s)
			}
		}
		rows.Close()
	}
	if top == nil {
		top = []secSource{}
	}
	sort.SliceStable(top, func(i, j int) bool { return top[i].Score > top[j].Score })
	return map[string]any{"from": from, "to": to, "refused": refused, "requests": visitors, "sources": sources, "malicious": malicious,
		"suspicious": suspicious, "newcomers": newcomers, "countries": countries, "series": series, "top": top,
		"bans": len(a.activeBans(host)), "attack": a.attackState(host), "rep_networks": len(a.repForHosts())}
}

// collectPortScans takes the port scans the agent noticed since the last pass.
func (a *App) collectPortScans(ctx context.Context, host string) {
	key := "security.portscans_at." + host
	since, _ := strconv.ParseInt(a.setting(key), 10, 64)
	var got []struct {
		TS    int64  `json:"ts"`
		IP    string `json:"ip"`
		Ports []int  `json:"ports"`
	}
	if err := a.call(ctx, host, "GET", "/v1/firewall/portscans?since="+strconv.FormatInt(since, 10), nil, &got); err != nil {
		return
	}
	last := since
	for _, s := range got {
		a.touchSource(host, s.IP, s.TS)
		a.db.Exec(`UPDATE sec_sources SET portscan=portscan+1, last_seen=MAX(last_seen, ?) WHERE host=? AND ip=?`, s.TS, host, s.IP)
		last = max(last, s.TS)
	}
	if last > since {
		a.setSetting(key, strconv.FormatInt(last, 10))
	}
}

// rejudgeThreatBans: once, after the tolerant rules arrived — automatic bans made by the
// earlier, stricter scoring are lifted and every profile is judged again; anyone the new
// rules still find malicious is banned again on the next pass.
func (a *App) rejudgeThreatBans(ctx context.Context) {
	if a.setting("security.rejudged_v2") != "" {
		return
	}
	now := time.Now().Unix()
	hosts := map[string]int{}
	rows, err := a.db.Query(`SELECT host, COUNT(*) FROM bans WHERE source='threat' AND `+activeBan+` GROUP BY host`, now)
	if err == nil {
		for rows.Next() {
			var h string
			var n int
			rows.Scan(&h, &n)
			hosts[h] = n
		}
		rows.Close()
	}
	for h, n := range hosts {
		a.db.Exec(`UPDATE bans SET revoked_at=? WHERE host=? AND source='threat' AND `+activeBan, now, h, now)
		a.db.Exec(`UPDATE sec_sources SET level='', scored_at=0 WHERE host=?`, h)
		a.pipe.Record(change.Actor{Type: "system", ID: "threat", Name: "berth", Via: "system", IP: "127.0.0.1"}, h, "ban.remove",
			map[string]any{"count": n}, change.Plan{Summary: "plan.ban.rejudge", SummaryP: map[string]any{"n": n}, Risk: change.RiskLow})
		a.pushBans(ctx, h)
	}
	if a.setting("security.ban_score") == "" && a.setting("security.machine_preset") != "strict" {
		a.setSetting("security.ban_score", "85")
	}
	a.setSetting("security.rejudged_v2", "1")
}

type siteExposure struct {
	site string
	accesslog.Exposure
}

// reportExposures: a secret-looking file (.env, a database dump, a key) was actually sent to
// someone. Of everything the access log shows, this is the one that means data has left;
// it is told at once, once per file a day, with who took it.
func (a *App) reportExposures(host string, l []siteExposure) {
	r, ok := a.alertRule("sec_exposed")
	if !ok {
		return
	}
	admins := a.adminIPs()
	byFile := map[string][]string{}
	for _, e := range l {
		if a.protectedAddr(net.ParseIP(e.IP), admins) {
			continue // the owner fetching their own file
		}
		k := e.site + e.Path
		if !contains(byFile[k], e.IP) {
			byFile[k] = append(byFile[k], e.IP)
		}
	}
	ids := a.siteIDsByKey(host)
	for _, e := range l {
		k := e.site + e.Path
		ips, ok := byFile[k]
		if !ok {
			continue
		}
		delete(byFile, k)
		key := "security.exposed." + host + "." + k
		if t, _ := strconv.ParseInt(a.setting(key), 10, 64); time.Since(time.Unix(t, 0)) < 24*time.Hour {
			continue
		}
		a.setSetting(key, strconv.FormatInt(time.Now().Unix(), 10))
		obj := "site:" + strconv.FormatInt(ids[e.site], 10)
		a.db.Exec(`INSERT INTO sec_alerts(host, ts, level, ip, object, title, reasons, action) VALUES(?,?,?,?,?,?,?,?)`,
			host, time.Now().Unix(), "exposed", ips[0], obj, e.Path, mustJSON(map[string]any{"ips": ips, "size": e.Size}), "notified")
		a.once(r, host+"|"+k, host, map[string]any{"site": e.site, "path": e.Path, "addr": strings.Join(ips[:min(len(ips), 3)], ", "), "n": len(ips), "size": e.Size})
	}
}
