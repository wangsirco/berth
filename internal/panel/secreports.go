package panel

// Security reports: a summary of a period — how much came in, what was refused, new and
// worrying visitors, bans, attacks — sent on a schedule (daily at a time, weekly on a day,
// or every few hours) through the notification channels, and kept on the security page.
// Any period can also be looked at on demand.

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
)

type secReport struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Every    string `json:"every"`   // daily | weekly | hours
	At       string `json:"at"`      // HH:MM (daily, weekly)
	Weekday  int    `json:"weekday"` // 0 Sunday … 6 (weekly)
	Hours    int    `json:"hours"`   // period length; for "hours" also how often
	Enabled  bool   `json:"enabled"`
	LastSent int64  `json:"last_sent"`
}

// SecReportBody: what a report says.
type SecReportBody struct {
	Host       string           `json:"host"`
	From       int64            `json:"from"`
	To         int64            `json:"to"`
	Requests   int64            `json:"requests"`
	Refused    int64            `json:"refused"`
	Sources    int64            `json:"sources"`
	Newcomers  []secSource      `json:"newcomers"`
	Flagged    []secSource      `json:"flagged"`
	Malicious  int64            `json:"malicious"`
	Suspicious int64            `json:"suspicious"`
	Bans       int              `json:"bans"`
	Countries  map[string]int64 `json:"countries"`
	Attacks    int64            `json:"attacks"`
	Suggest    int              `json:"suggestions"`
	Surges     []secIncident    `json:"surges"`    // small surges handled quietly
	Incidents  []secIncident    `json:"incidents"` // large attacks
	Campaigns  []secCampaign    `json:"campaigns"` // probing and attempts, by network
	Exposed    int64            `json:"exposed"`   // secret files handed out
	Breaches   int64            `json:"breaches"`  // sign-ins after many failures
	AutoBans   int              `json:"auto_bans"`
	Attention  int              `json:"attention"` // things a person should look at
}

// secIncident: one surge or attack on one object.
type secIncident struct {
	Object string `json:"object"`
	Name   string `json:"name"`
	TS     int64  `json:"ts"`
	Req    int    `json:"req"`
	Ratio  int    `json:"ratio"`
	Shape  string `json:"shape"`
	Action string `json:"action"`
}

// secCampaign: addresses from one network doing the same kind of thing — the way one
// actor shows up when it rotates addresses.
type secCampaign struct {
	Net     string   `json:"net"`
	Country string   `json:"country"`
	IPs     int      `json:"ips"`
	Objects int      `json:"objects"`
	Scans   int64    `json:"scans"`
	WAF     int64    `json:"waf"`
	Auth    int64    `json:"auth_fail"`
	Banned  int      `json:"banned"`
	Worst   int      `json:"worst"`
	Sample  []string `json:"sample"`
}

// netOf: the /24 (IPv4) or /48 (IPv6) an address belongs to.
func netOf(ip string) string {
	p := net.ParseIP(ip)
	if p == nil {
		return ip
	}
	if v4 := p.To4(); v4 != nil {
		return fmt.Sprintf("%d.%d.%d.0/24", v4[0], v4[1], v4[2])
	}
	return (&net.IPNet{IP: p.Mask(net.CIDRMask(48, 128)), Mask: net.CIDRMask(48, 128)}).String()
}

// campaigns groups the period's flagged addresses by network, busiest first.
func (a *App) campaigns(host string, from, to int64) []secCampaign {
	rows, err := a.db.Query(`SELECT `+secSourceCols+` FROM sec_sources WHERE host=? AND last_seen>=? AND first_seen<? AND (level<>'' OR score>=40 OR scans>0 OR waf>0 OR auth_fail>0 OR portscan>0)`, host, from, to)
	if err != nil {
		return []secCampaign{}
	}
	by := map[string]*secCampaign{}
	objs := map[string]map[string]bool{}
	for rows.Next() {
		src, err := scanSource(rows)
		if err != nil || src.Trusted {
			continue
		}
		k := netOf(src.IP)
		c := by[k]
		if c == nil {
			c = &secCampaign{Net: k, Country: src.Country}
			by[k] = c
			objs[k] = map[string]bool{}
		}
		c.IPs++
		c.Scans += src.Scans
		c.WAF += src.WAF
		c.Auth += src.AuthFail
		c.Worst = max(c.Worst, src.Score)
		if len(c.Sample) < 3 {
			c.Sample = append(c.Sample, src.IP)
		}
		for _, o := range src.Objects {
			objs[k][o] = true
		}
	}
	rows.Close()
	out := []secCampaign{}
	for k, c := range by {
		c.Objects = len(objs[k])
		a.db.QueryRow(`SELECT COUNT(DISTINCT addr) FROM bans WHERE host=? AND created_at>=? AND created_at<? AND addr LIKE ?`, host, from, to, strings.TrimSuffix(strings.Split(k, "/")[0], "0")+"%").Scan(&c.Banned)
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		wi, wj := out[i].Scans+out[i].WAF*10+out[i].Auth*5, out[j].Scans+out[j].WAF*10+out[j].Auth*5
		return wi > wj || wi == wj && out[i].Net < out[j].Net
	})
	return out[:min(len(out), 20)]
}

func (a *App) incidents(host, level string, from, to int64) []secIncident {
	out := []secIncident{}
	rows, err := a.db.Query(`SELECT ts, object, reasons, action FROM sec_alerts WHERE host=? AND level=? AND ts>=? AND ts<? ORDER BY ts DESC LIMIT 20`, host, level, from, to)
	if err != nil {
		return out
	}
	for rows.Next() {
		var x secIncident
		var d string
		rows.Scan(&x.TS, &x.Object, &d, &x.Action)
		var m struct {
			Req, Ratio int
			Shape      string
		}
		json.Unmarshal([]byte(d), &m)
		x.Req, x.Ratio, x.Shape = m.Req, m.Ratio, m.Shape
		out = append(out, x)
	}
	rows.Close()
	for i := range out {
		out[i].Name = a.objectName(host, out[i].Object)
	}
	return out
}

func (a *App) buildReport(host string, from, to int64) SecReportBody {
	b := SecReportBody{Host: host, From: from, To: to, Countries: map[string]int64{}, Newcomers: []secSource{}, Flagged: []secSource{}}
	a.db.QueryRow(`SELECT COALESCE(SUM(req),0), COALESCE(SUM(denied),0), COUNT(DISTINCT ip) FROM sec_hits WHERE host=? AND minute>=? AND minute<?`, host, from, to).Scan(&b.Requests, &b.Refused, &b.Sources)
	a.db.QueryRow(`SELECT COUNT(*) FROM sec_alerts WHERE host=? AND ts>=? AND ts<? AND level='malicious'`, host, from, to).Scan(&b.Malicious)
	a.db.QueryRow(`SELECT COUNT(*) FROM sec_alerts WHERE host=? AND ts>=? AND ts<? AND level='suspicious'`, host, from, to).Scan(&b.Suspicious)
	a.db.QueryRow(`SELECT COUNT(*) FROM sec_alerts WHERE host=? AND ts>=? AND ts<? AND level='attack'`, host, from, to).Scan(&b.Attacks)
	b.Bans = len(a.bans(`WHERE host=? AND created_at>=? AND created_at<?`, host, from, to))
	rows, _ := a.db.Query(`SELECT `+secSourceCols+` FROM sec_sources WHERE host=? AND first_seen>=? AND first_seen<? AND trusted=0 ORDER BY req DESC LIMIT 20`, host, from, to)
	if rows != nil {
		for rows.Next() {
			if s, err := scanSource(rows); err == nil {
				b.Newcomers = append(b.Newcomers, s)
			}
		}
		rows.Close()
	}
	rows, _ = a.db.Query(`SELECT `+secSourceCols+` FROM sec_sources WHERE host=? AND last_seen>=? AND score>=40 ORDER BY score DESC LIMIT 10`, host, from)
	if rows != nil {
		for rows.Next() {
			if s, err := scanSource(rows); err == nil {
				b.Flagged = append(b.Flagged, s)
			}
		}
		rows.Close()
	}
	rows, _ = a.db.Query(`SELECT country, COUNT(DISTINCT ip) FROM sec_hits WHERE host=? AND minute>=? AND minute<? AND country<>'' GROUP BY country ORDER BY 2 DESC LIMIT 10`, host, from, to)
	if rows != nil {
		for rows.Next() {
			var c string
			var n int64
			rows.Scan(&c, &n)
			b.Countries[c] = n
		}
		rows.Close()
	}
	b.Suggest = len(a.suggestions(host))
	b.Surges = a.incidents(host, "surge", from, to)
	b.Incidents = a.incidents(host, "attack", from, to)
	b.Campaigns = a.campaigns(host, from, to)
	a.db.QueryRow(`SELECT COUNT(*) FROM sec_alerts WHERE host=? AND ts>=? AND ts<? AND level='exposed'`, host, from, to).Scan(&b.Exposed)
	a.db.QueryRow(`SELECT COUNT(*) FROM alert_events WHERE rule='sec_breach' AND started>=? AND started<?`, from, to).Scan(&b.Breaches)
	b.AutoBans = len(a.bans(`WHERE host=? AND created_at>=? AND created_at<? AND created_by='berth'`, host, from, to))
	var decide int64
	a.db.QueryRow(`SELECT COUNT(*) FROM sec_alerts WHERE host=? AND ts>=? AND ts<? AND level='malicious' AND action IN ('report','notified')`, host, from, to).Scan(&decide)
	b.Attention = int(b.Exposed+b.Breaches+int64(len(b.Incidents))) + int(decide)
	return b
}

func (a *App) secReports() []secReport {
	out := []secReport{}
	rows, err := a.db.Query(`SELECT id, name, every, at, weekday, hours, enabled, last_sent FROM sec_reports ORDER BY id`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var r secReport
		var en int
		rows.Scan(&r.ID, &r.Name, &r.Every, &r.At, &r.Weekday, &r.Hours, &en, &r.LastSent)
		r.Enabled = en == 1
		out = append(out, r)
	}
	return out
}

// due: is it time to send (and for which period)?
func (r secReport) due(now time.Time) (bool, int64, int64) {
	if !r.Enabled {
		return false, 0, 0
	}
	last := time.Unix(r.LastSent, 0)
	hours := max(r.Hours, 1)
	switch r.Every {
	case "hours":
		if now.Sub(last) >= time.Duration(hours)*time.Hour {
			return true, now.Add(-time.Duration(hours) * time.Hour).Unix(), now.Unix()
		}
		return false, 0, 0
	}
	at, err := time.ParseInLocation("15:04", r.At, now.Location())
	if err != nil {
		return false, 0, 0
	}
	slot := time.Date(now.Year(), now.Month(), now.Day(), at.Hour(), at.Minute(), 0, 0, now.Location())
	if r.Every == "weekly" {
		for slot.Weekday() != time.Weekday(r.Weekday%7) || slot.After(now) {
			slot = slot.AddDate(0, 0, -1)
		}
	} else if slot.After(now) {
		slot = slot.AddDate(0, 0, -1)
	}
	if !last.Before(slot) || now.Sub(slot) > 6*time.Hour { // already sent, or too late (panel was off)
		return false, 0, 0
	}
	period := time.Duration(hours) * time.Hour
	if r.Every == "weekly" && r.Hours <= 24 {
		period = 7 * 24 * time.Hour
	}
	return true, slot.Add(-period).Unix(), slot.Unix()
}

// sendReports sends whatever is due (checked every minute). The first time, a daily report
// at 08:00 is set up so people get one without looking for the setting.
func (a *App) sendReports(host string) {
	if a.setting("security.reports_seeded") == "" {
		a.db.Exec(`INSERT INTO sec_reports(name, every, at, hours, enabled, last_sent) VALUES('daily', 'daily', '08:00', 24, 1, ?)`, time.Now().Unix())
		a.setSetting("security.reports_seeded", "1")
	}
	now := time.Now()
	for _, r := range a.secReports() {
		ok, from, to := r.due(now)
		if !ok {
			continue
		}
		body := a.buildReport(host, from, to)
		j, _ := json.Marshal(body)
		a.db.Exec(`INSERT INTO sec_report_log(report_id, ts, from_ts, to_ts, body) VALUES(?,?,?,?,?)`, r.ID, now.Unix(), from, to, string(j))
		a.db.Exec(`UPDATE sec_reports SET last_sent=? WHERE id=?`, now.Unix(), r.ID)
		if rule, ok := a.alertRule("sec_report"); ok {
			var names []string
			for _, s := range body.Newcomers {
				if len(names) < 5 {
					names = append(names, s.IP+" "+s.Country)
				}
			}
			p := map[string]any{"name": r.Name, "requests": body.Requests, "refused": body.Refused,
				"sources": body.Sources, "newcomers": len(body.Newcomers), "malicious": body.Malicious, "suspicious": body.Suspicious,
				"bans": body.Bans, "new_list": strings.Join(names, "、"), "from": from, "to": to,
				"hours": max(1, int((to-from+1800)/3600)), "attention": body.Attention, "attacks": len(body.Incidents), "surges": len(body.Surges),
				"exposed": body.Exposed, "breaches": body.Breaches, "auto_bans": body.AutoBans, "nets": len(body.Campaigns), "report": r.ID}
			var probing int
			for _, c := range body.Campaigns {
				probing += c.IPs
			}
			p["probing"] = probing
			if len(body.Campaigns) > 0 {
				c := body.Campaigns[0]
				p["top_net"], p["top_country"], p["top_ips"], p["top_objects"] = c.Net, c.Country, c.IPs, c.Objects
			}
			var attacked []string
			for _, x := range body.Incidents {
				if !contains(attacked, x.Name) && len(attacked) < 3 {
					attacked = append(attacked, x.Name)
				}
			}
			p["attacked"] = strings.Join(attacked, "、")
			a.reportExtras(host, from, to, p)
			a.once(rule, "report:"+strconv.FormatInt(r.ID, 10), host, p)
		}
	}
	a.db.Exec(`DELETE FROM sec_report_log WHERE ts < ?`, now.AddDate(0, 0, -90).Unix())
}

func init() {
	change.Register(change.Kind{
		Name: "sec.report.set", Perm: "network.manage", Scope: "system:write", Title: "kind.sec.report.set",
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "integer"}, "name": {Type: "string"}, "every": {Type: "string", Desc: "daily | weekly | hours"},
			"at": {Type: "string", Desc: "HH:MM"}, "weekday": {Type: "integer", Desc: "0 Sunday … 6 Saturday"}, "hours": {Type: "integer", Desc: "period covered (and, for hours, how often)"},
			"enabled": {Type: "boolean"}}, Required: []string{"name", "every"}},
		CLI: "berth security report set {{.name}} --every {{.every}}",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var r secReport
			json.Unmarshal(raw, &r)
			if r.Name == "" || len(r.Name) > 60 {
				return change.Plan{}, errs.New(400, "params.required", "name", "name")
			}
			switch r.Every {
			case "daily", "weekly":
				if _, err := time.Parse("15:04", r.At); err != nil {
					return change.Plan{}, errs.New(400, "sec.bad_time")
				}
			case "hours":
				if r.Hours < 1 || r.Hours > 168 {
					return change.Plan{}, errs.New(400, "sec.bad_hours")
				}
			default:
				return change.Plan{}, errs.New(400, "params.enum", "name", "every", "allowed", "daily, weekly, hours")
			}
			return change.Plan{Summary: "plan.sec.report.set", SummaryP: map[string]any{"name": r.Name, "every": r.Every, "at": r.At, "hours": r.Hours}, Risk: change.RiskLow, Undoable: true}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var r secReport
			json.Unmarshal(raw, &r)
			if r.Hours == 0 {
				r.Hours = 24
			}
			en := 0
			if r.Enabled {
				en = 1
			}
			var old *secReport
			for _, x := range a.secReports() {
				if x.ID == r.ID {
					o := x
					old = &o
				}
			}
			if old != nil {
				a.db.Exec(`UPDATE sec_reports SET name=?, every=?, at=?, weekday=?, hours=?, enabled=? WHERE id=?`, r.Name, r.Every, r.At, r.Weekday, r.Hours, en, r.ID)
				return nil, &change.UndoRecipe{Kind: "sec.report.set", Params: mustJSON(old)}, nil
			}
			res, err := a.db.Exec(`INSERT INTO sec_reports(name, every, at, weekday, hours, enabled, last_sent) VALUES(?,?,?,?,?,?,?)`, r.Name, r.Every, r.At, r.Weekday, r.Hours, en, time.Now().Unix())
			if err != nil {
				return nil, nil, err
			}
			id, _ := res.LastInsertId()
			return map[string]any{"id": id}, &change.UndoRecipe{Kind: "sec.report.delete", Params: mustJSON(map[string]any{"id": id})}, nil
		},
	})
	change.Register(change.Kind{
		Name: "sec.report.delete", Perm: "network.manage", Scope: "system:write", Title: "kind.sec.report.delete",
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "integer"}}, Required: []string{"id"}},
		CLI:    "berth security report delete {{.id}}",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			return change.Plan{Summary: "plan.sec.report.delete", Risk: change.RiskLow, Undoable: true}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ ID int64 }
			json.Unmarshal(raw, &p)
			for _, x := range a.secReports() {
				if x.ID == p.ID {
					a.db.Exec(`DELETE FROM sec_reports WHERE id=?`, p.ID)
					x.ID = 0
					return nil, &change.UndoRecipe{Kind: "sec.report.set", Params: mustJSON(x)}, nil
				}
			}
			return nil, nil, errs.New(404, "sec.no_report")
		},
	})
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/security/reports", a.authed("network.view", func(w http.ResponseWriter, r *http.Request) {
			type logged struct {
				ID       int64 `json:"id"`
				ReportID int64 `json:"report_id"`
				TS       int64 `json:"ts"`
				From     int64 `json:"from"`
				To       int64 `json:"to"`
			}
			l := []logged{}
			rows, _ := a.db.Query(`SELECT id, report_id, ts, from_ts, to_ts FROM sec_report_log ORDER BY id DESC LIMIT 60`)
			if rows != nil {
				for rows.Next() {
					var x logged
					rows.Scan(&x.ID, &x.ReportID, &x.TS, &x.From, &x.To)
					l = append(l, x)
				}
				rows.Close()
			}
			writeJSON(w, 200, map[string]any{"items": a.secReports(), "sent": l, "quiet": a.setting("security.quiet")})
		}))
		mux.HandleFunc("GET /api/v1/security/reports/sent/{id}", a.authed("network.view", func(w http.ResponseWriter, r *http.Request) {
			var body string
			if a.db.QueryRow(`SELECT body FROM sec_report_log WHERE id=?`, r.PathValue("id")).Scan(&body) != nil {
				a.fail(w, r, errs.New(404, "sec.no_report"))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(body))
		}))
		// a report for any period, on demand
		mux.HandleFunc("GET /api/v1/hosts/{host}/security/report", a.authed("network.view", func(w http.ResponseWriter, r *http.Request) {
			from, to := timeRange(r, 24*time.Hour)
			writeJSON(w, 200, a.buildReport(r.PathValue("host"), from, to))
		}))
	})
}

// reportText: the short version of a report for a chat message — what needs a person first,
// then one line each for what was handled; the full report is a link away.
func (a *App) reportText(locale string, p map[string]any) string {
	n := func(k string) int64 {
		switch v := p[k].(type) {
		case float64:
			return int64(v)
		case int:
			return int64(v)
		case int64:
			return v
		}
		return 0
	}
	var l []string
	line := func(key string, params map[string]any) { l = append(l, T(locale, key, params)) }
	if att := n("attention"); att > 0 {
		line("rep.head_attn", map[string]any{"n": att})
	} else {
		line("rep.head_ok", nil)
	}
	if v := n("exposed"); v > 0 {
		line("rep.exposed", map[string]any{"n": v})
	}
	if v := n("breaches"); v > 0 {
		line("rep.breach", map[string]any{"n": v})
	}
	if v := n("attacks"); v > 0 {
		line("rep.attacks", map[string]any{"n": v, "names": p["attacked"]})
	}
	if v := n("surges"); v > 0 {
		line("rep.surges", map[string]any{"n": v})
	}
	traffic := map[string]any{"req": shortCount(locale, n("requests")), "refused": n("refused"), "visitors": shortCount(locale, n("sources"))}
	if t := trendText(n("requests"), n("prev_requests")); t != "" {
		line("rep.traffic_trend", map[string]any{"req": traffic["req"], "refused": traffic["refused"], "visitors": traffic["visitors"], "trend": t})
	} else {
		line("rep.traffic", traffic)
	}
	if b, _ := p["busy"].(string); b != "" {
		var parts []string
		for _, x := range strings.Split(b, ",") {
			if site, cnt, ok := strings.Cut(x, "="); ok {
				c, _ := strconv.ParseInt(cnt, 10, 64)
				parts = append(parts, site+" "+shortCount(locale, c))
			}
		}
		line("rep.busy", map[string]any{"sites": strings.Join(parts, " · "), "bots": n("bot_pct")})
	}
	if v := n("errors_5xx"); v >= 10 {
		line("rep.errors", map[string]any{"n": v, "site": p["errors_site"]})
	}
	if v := n("probing"); v > 0 {
		key := "rep.probes"
		if n("exposed") == 0 {
			key = "rep.probes_none"
		}
		line(key, map[string]any{"ips": v, "nets": n("nets")})
		if p["top_net"] != nil {
			line("rep.top", map[string]any{"net": p["top_net"], "country": p["top_country"], "ips": n("top_ips"), "objects": n("top_objects")})
		}
	}
	if v := n("auto_bans"); v > 0 {
		line("rep.bans", map[string]any{"n": v})
	}
	if ok, bad := n("logins_ok"), n("logins_bad"); ok+bad > 0 {
		line("rep.logins", map[string]any{"ok": ok, "bad": bad})
	}
	return strings.Join(l, "\n")
}

// reportExtras adds the short "how did the sites do" part of a report:
// change against the previous period, the busiest sites, server errors and panel logins.
func (a *App) reportExtras(host string, from, to int64, p map[string]any) {
	var prev int64
	a.db.QueryRow(`SELECT COALESCE(SUM(req),0) FROM sec_hits WHERE host=? AND minute>=? AND minute<?`, host, from-(to-from), from).Scan(&prev)
	p["prev_requests"] = prev
	rows, err := a.db.Query(`SELECT site, COALESCE(SUM(json_extract(data,'$.req')),0), COALESCE(SUM(json_extract(data,'$.bots')),0),
		COALESCE(SUM(json_extract(data,'$.status."5xx"')),0) FROM site_stats_min WHERE host=? AND ts>=? AND ts<? GROUP BY site ORDER BY 2 DESC`, host, from, to)
	if err != nil {
		return
	}
	defer rows.Close()
	var busy []string
	var total, bots, errs5, worst int64
	var worstSite string
	for rows.Next() {
		var site string
		var r, b, e int64
		if rows.Scan(&site, &r, &b, &e) != nil {
			continue
		}
		total += r
		bots += b
		errs5 += e
		if len(busy) < 3 && r > 0 {
			busy = append(busy, site+"="+strconv.FormatInt(r, 10))
		}
		if e > worst {
			worst, worstSite = e, site
		}
	}
	p["busy"] = strings.Join(busy, ",")
	if total > 0 {
		p["bot_pct"] = int(bots * 100 / total)
	}
	p["errors_5xx"], p["errors_site"] = errs5, worstSite
	var ok, bad int64
	a.db.QueryRow(`SELECT COALESCE(SUM(ok=1),0), COALESCE(SUM(ok=0),0) FROM logins WHERE ts>=? AND ts<?`, from, to).Scan(&ok, &bad)
	p["logins_ok"], p["logins_bad"] = ok, bad
}

// shortCount writes 19515 as "1.95 万" (Chinese) or "19.5k" (English).
func shortCount(locale string, n int64) string {
	zh := strings.HasPrefix(locale, "zh")
	switch {
	case zh && n >= 10000:
		return strings.TrimSuffix(strings.TrimSuffix(strconv.FormatFloat(float64(n)/10000, 'f', 2, 64), "0"), ".0") + " 万"
	case !zh && n >= 1000:
		return strings.TrimSuffix(strconv.FormatFloat(float64(n)/1000, 'f', 1, 64), ".0") + "k"
	}
	return strconv.FormatInt(n, 10)
}

// trendText compares this period with the previous one: "↑12%", "↓30%" or "" when it's about the same or there's nothing to compare.
func trendText(now, prev int64) string {
	if prev < 50 {
		return ""
	}
	d := (now - prev) * 100 / prev
	switch {
	case d >= 10:
		return "↑" + strconv.FormatInt(d, 10) + "%"
	case d <= -10:
		return "↓" + strconv.FormatInt(-d, 10) + "%"
	}
	return ""
}
