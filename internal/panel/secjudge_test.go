package panel

import (
	"strings"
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

func TestTrafficLevels(t *testing.T) {
	b := &secBaseline{Ready: true, ReqP95: 100, IPsP95: 20}
	for _, c := range []struct {
		req, ips, err float64
		level         int
		extreme       bool
		why           string
	}{
		{120, 25, 0, 0, false, ""},         // an ordinary busy minute
		{350, 30, 0, 1, false, ""},         // 3.5x: a surge, handled quietly
		{700, 40, 0, 2, false, "requests"}, // 7x: attack-sized
		{9000, 900, 0, 2, true, ""},        // 90x: an overwhelming flood
		{350, 30, 0.5, 2, false, "errors"}, // a surge while the site fails
		{400, 10, 0, 1, false, ""},         // small site rules do not apply to a learned one
	} {
		l := classifyTraffic(c.req, c.ips, c.err, b, 5)
		if l.Level != c.level || l.Extreme != c.extreme || (c.why != "" && l.Why != c.why) {
			t.Errorf("%v: got %+v", c, l)
		}
	}
	// a small site still learning: a few busy minutes are nothing
	if l := classifyTraffic(250, 20, 0, nil, 5); l.Level != 0 {
		t.Errorf("small site: %+v", l)
	}
}

func TestAttackStates(t *testing.T) {
	surge := trafficLevel{Level: 1}
	big := trafficLevel{Level: 2}
	flood := trafficLevel{Level: 2, Extreme: true}
	calm := trafficLevel{}
	m := nextAttackState(attackMem{}, 1000, surge)
	if m.State != "suspect" {
		t.Fatal(m.State)
	}
	if m = nextAttackState(m, 1060, surge); m.State != "suspect" {
		t.Fatal("a surge needs two minutes")
	}
	if m = nextAttackState(m, 1000+surgeHold, surge); m.State != "surge" {
		t.Fatal(m.State)
	}
	// growing into an attack: three minutes at attack size
	m = nextAttackState(m, 1200, big)
	if m.State != "surge" {
		t.Fatal("not yet")
	}
	if m = nextAttackState(m, 1200+attackHold, big); m.State != "attack" {
		t.Fatal(m.State)
	}
	if m = nextAttackState(m, 1500, surge); m.State != "recovering" {
		t.Fatal(m.State)
	}
	if m = nextAttackState(m, 1560, big); m.State != "attack" {
		t.Fatal("back to attack when it returns")
	}
	m = nextAttackState(m, 1600, calm)
	if m = nextAttackState(m, 1600+calmHold, calm); m.State != "normal" {
		t.Fatal(m.State)
	}
	// an overwhelming flood is acted on in its first minute
	if m = nextAttackState(attackMem{State: "normal"}, 5000, flood); m.State != "attack" {
		t.Fatal(m.State)
	}
	// a surge that dies down goes back to normal after the calm period
	m = attackMem{State: "surge", Since: 100}
	m = nextAttackState(m, 200, calm)
	if m = nextAttackState(m, 200+calmHold, calm); m.State != "normal" {
		t.Fatal(m.State)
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

func TestNetOfAndReportText(t *testing.T) {
	if netOf("45.138.12.88") != "45.138.12.0/24" || netOf("2001:db8:1:2::5") != "2001:db8:1::/48" {
		t.Fatal(netOf("45.138.12.88"), netOf("2001:db8:1:2::5"))
	}
	a := &App{}
	quiet := a.reportText("zh-CN", map[string]any{"requests": 1000, "refused": 10, "probing": 12, "nets": 3, "top_net": "45.138.12.0/24", "top_country": "HK", "top_ips": 6, "top_objects": 2})
	if !strings.HasPrefix(quiet, "✅") || !strings.Contains(quiet, "都没拿到敏感文件") || !strings.Contains(quiet, "45.138.12.0/24") {
		t.Fatal(quiet)
	}
	bad := a.reportText("zh-CN", map[string]any{"attention": 2, "exposed": 1, "attacks": 1, "attacked": "example.com", "requests": 5, "refused": 0, "probing": 3, "nets": 1})
	if !strings.HasPrefix(bad, "⚠️") || !strings.Contains(bad, "敏感文件被下载 1 次") || strings.Contains(bad, "都没拿到") {
		t.Fatal(bad)
	}
}

func TestReportNumbers(t *testing.T) {
	for _, c := range []struct {
		loc  string
		n    int64
		want string
	}{{"zh-CN", 19515, "1.95 万"}, {"zh-CN", 20000, "2 万"}, {"zh-CN", 9876, "9876"}, {"en", 19515, "19.5k"}, {"en", 800, "800"}} {
		if got := shortCount(c.loc, c.n); got != c.want {
			t.Errorf("%s %d = %q", c.loc, c.n, got)
		}
	}
	if trendText(112, 100) != "↑12%" || trendText(70, 100) != "↓30%" || trendText(105, 100) != "" || trendText(500, 10) != "" {
		t.Error("trend")
	}
	a := &App{}
	txt := a.reportText("zh-CN", map[string]any{"requests": 19515, "prev_requests": 15000, "sources": 2300, "refused": 8,
		"busy": "a.test=9790,b.test=4293", "bot_pct": 40, "errors_5xx": 3, "logins_ok": 2, "logins_bad": 0})
	for _, want := range []string{"↑30%", "a.test 9790 · b.test 4293", "成功 2 次"} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q in\n%s", want, txt)
		}
	}
	if strings.Contains(txt, "报错") {
		t.Error("a few errors shouldn't make a line")
	}
}
