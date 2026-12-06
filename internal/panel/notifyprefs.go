package panel

// What each notification channel wants: on top of the categories it follows, a channel can
// turn single items off (or opt-in items on), take only important ones, hold everything
// but critical in quiet hours, or pause for a while. The panel and the Telegram bot both
// edit these.

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
	"github.com/wangsirco/berth/internal/panel/notify"
)

type channelPrefs struct {
	MinSeverity string           `json:"min_severity,omitempty"` // "" (all) | warn | critical
	Off         []string         `json:"off,omitempty"`          // items not wanted
	On          []string         `json:"on,omitempty"`           // opt-in items wanted
	Quiet       string           `json:"quiet,omitempty"`        // "23:00-07:00": hold all but critical
	PausedUntil int64            `json:"paused_until,omitempty"` // nothing until then
	Control     *bool            `json:"control,omitempty"`      // Telegram: commands and buttons (default on)
	Login       bool             `json:"login,omitempty"`        // Telegram: may confirm a sign-in to the panel
	Welcomed    bool             `json:"welcomed,omitempty"`     // Telegram: the bot introduced itself
	Snooze      map[string]int64 `json:"snooze,omitempty"`       // item → not before (a Telegram "not for an hour")
}

// optInRules are off for a channel until it asks for them: they are frequent.
var optInRules = []string{"change_done"}

// scheduledRules are sent at a time the person picked.
var scheduledRules = []string{"sec_report"}

var sevRank = map[string]int{"info": 0, "warn": 1, "critical": 2}

// wants: does a channel with these preferences take a message of this rule now?
func (p channelPrefs) wants(rule, severity string, now time.Time) bool {
	if p.PausedUntil > now.Unix() {
		return false
	}
	// a report comes at the time the person chose: neither quiet hours nor the severity
	// floor hold it back (turning the item off still does)
	asked := contains(scheduledRules, rule)
	if severity != "critical" && p.Quiet != "" && inQuiet(p.Quiet, now) && !asked {
		return false
	}
	if p.Snooze[rule] > now.Unix() {
		return false
	}
	if sevRank[severity] < sevRank[p.MinSeverity] && !asked {
		return false
	}
	if contains(optInRules, rule) {
		return contains(p.On, rule)
	}
	return !contains(p.Off, rule)
}

func (p channelPrefs) control() bool { return p.Control == nil || *p.Control }

func (a *App) channelPrefsOf(id int64) channelPrefs {
	var s string
	a.db.QueryRow(`SELECT prefs FROM notify_channels WHERE id=?`, id).Scan(&s)
	var p channelPrefs
	json.Unmarshal([]byte(s), &p)
	return p
}

func (a *App) saveChannelPrefs(id int64, p channelPrefs) {
	b, _ := json.Marshal(p)
	a.db.Exec(`UPDATE notify_channels SET prefs=? WHERE id=?`, string(b), id)
}

// channelsForRule: the channels that follow the rule's category and want this item now.
func (a *App) channelsForRule(rule alertRule, severity, host string) []notifyChannel {
	chans, err := a.channelsFor(rule.Category, host)
	if err != nil {
		return nil
	}
	now := time.Now()
	out := chans[:0]
	for _, c := range chans {
		if c.Prefs.wants(rule.Key, firstNonEmpty(severity, rule.Severity), now) {
			out = append(out, c)
		}
	}
	return out
}

// ---- what was done in the panel ----

// changeNotices tells people about changes others (or they, elsewhere) made: failures by
// default, completed ones for channels that ask. The scheduler's own runs have their own
// alerts (a failed backup, a failed job), and the Telegram bot answers its own actions.
func (a *App) notifyChange(c *change.Change) {
	if c.Actor.Type == "system" || c.Actor.Via == "telegram" || strings.HasPrefix(c.Kind, "notify.") || (c.Status != "done" && c.Status != "failed") {
		return
	}
	key := map[bool]string{true: "change_failed", false: "change_done"}[c.Status == "failed"]
	rule, ok := a.alertRule(key)
	if !ok || !rule.Enabled {
		return
	}
	v := viewOf(c)
	for _, ch := range a.channelsForRule(rule, rule.Severity, c.Host) {
		l := ch.locale
		title := T(l, "notify."+key, map[string]any{"kind": v.Title[l]})
		body := v.Summary[l] + "\n" + T(l, "notify.change_by", map[string]any{"who": c.Actor.Name, "via": T(l, "via."+c.Actor.Via, nil)})
		if c.Status == "failed" && v.ErrorText[l] != "" {
			body += "\n" + v.ErrorText[l]
		}
		if c.Host != "local" {
			body = "[" + c.Host + "] " + body
		}
		m := notify.Message{Title: title, Body: body, Severity: rule.Severity, Tag: "berth-change-" + c.ID, URL: a.publicURL() + "/" + c.Host + "/audit"}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		if err := notify.Send(ctx, ch.cfg, a.vapid(), m); err != nil {
			a.db.Exec(`UPDATE notify_channels SET last_error=? WHERE id=?`, truncate(err.Error(), 300), ch.id)
		}
		cancel()
	}
}

// rulesByCategory lists the items a channel can choose from, grouped.
func (a *App) rulesByCategory() map[string][]string {
	out := map[string][]string{}
	for _, r := range a.alertRules() {
		out[r.Category] = append(out[r.Category], r.Key)
	}
	return out
}

func validPrefs(p channelPrefs) bool {
	if p.MinSeverity != "" && p.MinSeverity != "warn" && p.MinSeverity != "critical" {
		return false
	}
	return p.Quiet == "" || strings.Count(p.Quiet, "-") == 1 && len(p.Quiet) == 11
}

// ---- each channel's own log ----

// recordChannel writes a settings change to a channel into the audit log, tied to it.
// Repeated presses within a minute (toggling items one by one) are one entry.
func (a *App) recordChannel(by change.Actor, id int64, summary string, p map[string]any) {
	var last string
	a.db.QueryRow(`SELECT json_extract(plan,'$.summary') FROM changes WHERE kind='notify.channel_set' AND json_extract(params,'$.channel')=? AND ts>? ORDER BY ts DESC LIMIT 1`,
		id, time.Now().Add(-time.Minute).Unix()).Scan(&last)
	if last == summary && summary == "plan.notify.channel_set" {
		return
	}
	params := map[string]any{"channel": id}
	for k, v := range p {
		params[k] = v
	}
	risk := change.RiskLow
	if r, _ := p["risk_of"].(string); r != "" {
		risk = change.Risk(r) // an approval carries the weight of what it let through
	}
	_, _ = a.pipe.Record(by, "local", "notify.channel_set", params, change.Plan{Summary: summary, SummaryP: p, Risk: risk})
}

type channelOp struct {
	ID       string            `json:"id"`
	TS       int64             `json:"ts"`
	Who      string            `json:"who"`
	Via      string            `json:"via"`
	Title    map[string]string `json:"title"`
	Summary  map[string]string `json:"summary"`
	Status   string            `json:"status"`
	Risk     string            `json:"risk"`
	Undoable bool              `json:"undoable"` // it can still be undone
	Error    map[string]string `json:"error,omitempty"`
}

// channelLog: what was done through a channel (its bot) and to it (its settings).
func (a *App) channelLog(id int64, limit int) []channelOp {
	rows, err := a.db.Query(`SELECT id FROM changes WHERE ip=? OR (kind LIKE 'notify.%' AND json_extract(params,'$.channel')=?) ORDER BY ts DESC LIMIT ?`,
		channelTag(id), id, limit)
	if err != nil {
		return nil
	}
	var ids []string
	for rows.Next() {
		var x string
		rows.Scan(&x)
		ids = append(ids, x)
	}
	rows.Close()
	out := []channelOp{}
	for _, cid := range ids {
		c, err := a.pipe.Get(cid)
		if err != nil {
			continue
		}
		v := viewOf(c)
		out = append(out, channelOp{ID: c.ID, TS: c.TS, Who: c.Actor.Name, Via: c.Actor.Via, Title: v.Title, Summary: v.Summary, Status: c.Status, Risk: string(c.Plan.Risk),
			Undoable: c.Status == "done" && c.Undo != nil && c.RevertedBy == "", Error: v.ErrorText})
	}
	return out
}

func init() {
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/me/channels/{id}/log", a.authed("", func(w http.ResponseWriter, r *http.Request) {
			id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
			var owner int64
			if a.db.QueryRow(`SELECT user_id FROM notify_channels WHERE id=?`, id).Scan(&owner) != nil || owner != currentUser(r).ID {
				a.fail(w, r, errs.New(404, "notify.not_found"))
				return
			}
			var week int
			a.db.QueryRow(`SELECT COUNT(*) FROM changes WHERE ip=? AND ts>?`, channelTag(id), time.Now().Add(-7*24*time.Hour).Unix()).Scan(&week)
			writeJSON(w, 200, map[string]any{"items": a.channelLog(id, 30), "week": week})
		}))
	})
}
