package panel

// Security reports: a summary of a period — how much came in, what was refused, new and
// worrying visitors, bans, attacks — sent on a schedule (daily at a time, weekly on a day,
// or every few hours) through the notification channels, and kept on the security page.
// Any period can also be looked at on demand.

import (
	"encoding/json"
	"net/http"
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
			a.once(rule, "report:"+strconv.FormatInt(r.ID, 10), host, map[string]any{"name": r.Name, "requests": body.Requests, "refused": body.Refused,
				"sources": body.Sources, "newcomers": len(body.Newcomers), "malicious": body.Malicious, "suspicious": body.Suspicious,
				"bans": body.Bans, "new_list": strings.Join(names, "、"), "from": from, "to": to})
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
