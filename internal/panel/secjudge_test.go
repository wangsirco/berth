package panel

import (
	"testing"
	"time"
)

func TestScoreSource(t *testing.T) {
	objs := map[string]objCtx{"site:1": {Sensitivity: "private", Clients: []string{"bitwarden"}}}
	level := func(s secSource) (int, string) { sc, _ := scoreSource(s, objs); return sc, secLevel(s, sc, 85) }
	// what was banned before: a listed research scanner from a cloud network, one request
	if sc, lv := level(secSource{Rep: []string{"firehol_level1"}, Cloud: true, Req: 1}); lv != "" {
		t.Fatalf("one request from a listed network is not acted on: %d %s", sc, lv)
	}
	if _, lv := level(secSource{Rep: []string{"firehol_level1"}, Kind: "scanner", Req: 2}); lv != "" {
		t.Fatal("an internet survey with two requests is left alone")
	}
	// a search engine or an AI crawler from a cloud network, refused by a private app's rule
	if sc, lv := level(secSource{Kind: "search", Cloud: true, Denied: 20, Objects: []string{"site:1"}, Req: 40}); sc != 0 || lv != "" {
		t.Fatalf("expected visitors: %d %s", sc, lv)
	}
	if _, lv := level(secSource{Kind: "ai", Req: 500, Cloud: true}); lv != "" {
		t.Fatal("busy AI crawler alone is not a threat")
	}
	// a real attacker: listed, scanning paths, blocked by the WAF, guessing passwords
	sc, lv := level(secSource{Rep: []string{"firehol_level1"}, Scans: 8, WAF: 3, AuthFail: 6, Req: 60})
	if lv != "malicious" || sc < 85 {
		t.Fatalf("attacker: %d %s", sc, lv)
	}
	// plenty of points but no hard evidence: at most suspicious, never banned
	s := secSource{Rep: []string{"x"}, Kind: "scanner", Denied: 10, Cloud: true, Objects: []string{"site:1"}, Req: 5}
	if sc, lv := level(s); lv == "malicious" || sc < 55 || lv != "suspicious" {
		t.Fatalf("circumstantial only: %d %s", sc, lv)
	}
	// the official app from home: nothing
	if sc, _ := level(secSource{Client: "bitwarden", Objects: []string{"site:1"}, Req: 50}); sc != 0 {
		t.Fatal(sc)
	}
	// caps: many WAF hits count at most 45
	if sc, _ := scoreSource(secSource{WAF: 100}, nil); sc != 45 {
		t.Fatal(sc)
	}
	// learned habits add a little, never for welcome bots
	b := &secBaseline{Ready: true, Countries: map[string]float64{"NZ": 1}, Clients: map[string]float64{"bitwarden": 1}}
	if sc, _ := scoreSource(secSource{Country: "US", Objects: []string{"site:2"}}, map[string]objCtx{"site:2": {Baseline: b}}); sc != 15 {
		t.Fatal(sc)
	}
	if sc, _ := scoreSource(secSource{Country: "US", Kind: "search", Objects: []string{"site:2"}}, map[string]objCtx{"site:2": {Baseline: b}}); sc != 0 {
		t.Fatal(sc)
	}
}

func TestAttackStates(t *testing.T) {
	st, since := nextAttackState("", 0, 1000, true)
	if st != "suspect" || since != 1000 {
		t.Fatal(st)
	}
	if st, _ = nextAttackState("suspect", 1000, 1100, true); st != "suspect" {
		t.Fatal("needs three minutes")
	}
	if st, since = nextAttackState("suspect", 1000, 1000+attackHold, true); st != "attack" {
		t.Fatal(st)
	}
	if st, since = nextAttackState("attack", since, 1300, false); st != "recovering" {
		t.Fatal(st)
	}
	if st, _ = nextAttackState("recovering", since, since+60, true); st != "attack" {
		t.Fatal("back to attack when it returns")
	}
	if st, _ = nextAttackState("recovering", 2000, 2000+attackHold, false); st != "normal" {
		t.Fatal(st)
	}
	if ok, _ := attackSignal(5000, 10, &secBaseline{Ready: true, ReqP95: 100, IPsP95: 5}, 5); !ok {
		t.Fatal("50x normal")
	}
	if ok, _ := attackSignal(400, 10, &secBaseline{Ready: true, ReqP95: 10, IPsP95: 5}, 5); ok {
		t.Fatal("under the floor for small sites")
	}
}

func TestReportDue(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 11, 30, 8, 5, 0, 0, loc) // a Monday
	r := secReport{Every: "daily", At: "08:00", Hours: 24, Enabled: true, LastSent: now.Add(-25 * time.Hour).Unix()}
	ok, from, to := r.due(now)
	if !ok || to != time.Date(2026, 11, 30, 8, 0, 0, 0, loc).Unix() || to-from != 86400 {
		t.Fatal(ok, from, to)
	}
	r.LastSent = now.Unix() - 60
	if ok, _, _ := r.due(now); ok {
		t.Fatal("already sent")
	}
	w := secReport{Every: "weekly", At: "08:00", Weekday: 1, Enabled: true, LastSent: now.AddDate(0, 0, -8).Unix()}
	if ok, from, to := w.due(now); !ok || to-from != 7*86400 {
		t.Fatal(ok, from, to)
	}
	h := secReport{Every: "hours", Hours: 6, Enabled: true, LastSent: now.Add(-7 * time.Hour).Unix()}
	if ok, _, _ := h.due(now); !ok {
		t.Fatal("hours")
	}
}

func TestQuietHours(t *testing.T) {
	a := &App{settings: map[string]string{"security.quiet": "23:00-07:30"}}
	at := func(h, m int) time.Time { return time.Date(2026, 1, 1, h, m, 0, 0, time.UTC) }
	if !a.quietNow(at(2, 0)) || !a.quietNow(at(23, 30)) || a.quietNow(at(7, 30)) || a.quietNow(at(12, 0)) {
		t.Fatal("over midnight")
	}
}
