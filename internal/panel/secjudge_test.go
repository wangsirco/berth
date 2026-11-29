package panel

import (
	"testing"
	"time"
)

func TestScoreSource(t *testing.T) {
	objs := map[string]objCtx{"site:1": {Sensitivity: "private", Clients: []string{"bitwarden"}}}
	// on a reputation list and scanning: clearly malicious
	s := secSource{Rep: []string{"firehol_level1"}, Scans: 2, Objects: []string{"site:1"}, Client: "bitwarden"}
	score, why := scoreSource(s, objs)
	if score < 70 || secLevel(score, 70) != "malicious" || len(why) != 2 {
		t.Fatalf("%d %+v", score, why)
	}
	// a curl to the private vault: wrong client (30) + a tool + two refusals (10)
	s = secSource{Kind: "tool", Denied: 2, Objects: []string{"site:1"}}
	score, why = scoreSource(s, objs)
	if score != 40 || secLevel(score, 70) != "suspicious" {
		t.Fatalf("%d %+v", score, why)
	}
	// the official app from home: nothing
	s = secSource{Client: "bitwarden", Objects: []string{"site:1"}, Req: 50}
	if score, _ := scoreSource(s, objs); score != 0 {
		t.Fatal(score)
	}
	// caps: many WAF hits count at most 45
	s = secSource{WAF: 100}
	if score, _ := scoreSource(s, nil); score != 45 {
		t.Fatal(score)
	}
	// learned habits: an unusual client and a new country add up
	b := &secBaseline{Ready: true, Countries: map[string]float64{"NZ": 1}, Clients: map[string]float64{"bitwarden": 1}}
	s = secSource{Country: "US", Objects: []string{"site:2"}}
	if score, _ := scoreSource(s, map[string]objCtx{"site:2": {Baseline: b}}); score != 25 {
		t.Fatal(score)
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
