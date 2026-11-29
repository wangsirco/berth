package panel

import (
	"strings"
	"testing"
	"time"
)

func TestAccessRecommend(t *testing.T) {
	cases := []struct {
		names []string
		o     accessOpts
		want  accessMode
	}{
		{[]string{"nas.example.lan"}, accessOpts{ZoneCF: true, Tunnel: true}, accLAN},
		{[]string{"shop.example.com"}, accessOpts{ZoneCF: true, CFAccount: true}, accTunnel},
		{[]string{"shop.example.com"}, accessOpts{DDNS: []ddnsName{{Name: "ip.example.com"}}}, accDDNS},
		{[]string{"shop.example.com"}, accessOpts{}, accA},
	}
	for _, c := range cases {
		if got := recommendAccess(c.names, c.o); got != c.want {
			t.Errorf("%v: %s, want %s", c.names, got, c.want)
		}
	}
}

// A site on an A record moves onto the tunnel in one change (records, route, the site's
// own options), and the undo puts every part back.
func TestSiteAccessSwitch(t *testing.T) {
	c := newTC(t)
	fa := c.withFakeAgent()
	fa.mu.Lock()
	fa.publicIP = "203.0.113.5"
	fa.mu.Unlock()
	cf := withCloudflare(t, "example.com")
	c.mkUser("root", "correct horse 9", "super")
	c.login("root", "correct horse 9")
	if code, out := c.addCF("cf-good-token-1234"); code != 200 {
		t.Fatal(out)
	}
	run := func(kind string, p any) map[string]any {
		t.Helper()
		r, out := c.do("POST", "/api/v1/hosts/local/changes/"+kind, p)
		if r.StatusCode != 200 {
			t.Fatalf("%s: %d %v", kind, r.StatusCode, out)
		}
		id, _ := out["id"].(string)
		for i := 0; i < 60 && out["status"] != "done" && out["status"] != "failed"; i++ {
			time.Sleep(50 * time.Millisecond)
			_, out = c.do("GET", "/api/v1/changes/"+id, nil)
		}
		if out["status"] != "done" {
			t.Fatalf("%s: %v %v", kind, out["status"], out["log"])
		}
		return out
	}
	run("cf.tunnel.create", map[string]any{"integration": "cf"})
	site := run("site.create", map[string]any{"domains": []string{"shop.example.com"}, "target": map[string]any{"type": "static"}, "tls": map[string]any{"mode": "auto"}})
	sid := int64(site["result"].(map[string]any)["id"].(float64))

	// first an A record to this server
	run("site.access.set", map[string]any{"id": sid, "mode": "a_record"})
	recs := cf.Records("z1")
	if len(recs) != 1 || recs[0]["type"] != "A" || recs[0]["content"] != "203.0.113.5" {
		t.Fatalf("a_record: %v", recs)
	}
	_, acc := c.do("GET", "/api/v1/hosts/local/sites/"+itoa(sid)+"/access", nil)
	if acc["mode"] != "a_record" || acc["options"].(map[string]any)["recommend"] != "tunnel" {
		t.Fatalf("detect: %v", acc)
	}

	// then through the tunnel
	sw := run("site.access.set", map[string]any{"id": sid, "mode": "tunnel"})
	recs = cf.Records("z1")
	if len(recs) != 1 || recs[0]["type"] != "CNAME" || !strings.HasSuffix(recs[0]["content"].(string), ".cfargotunnel.com") {
		t.Fatalf("tunnel: %v", recs)
	}
	_, s := c.do("GET", "/api/v1/hosts/local/sites/"+itoa(sid), nil)
	js := toJSON(s)
	if !strings.Contains(js, `"real_ip_cloudflare":true`) || !strings.Contains(js, `"mode":"internal"`) {
		t.Fatalf("site options: %s", js)
	}

	// undo: back on the A record, certificate and options as before
	if r, out := c.do("POST", "/api/v1/changes/"+sw["id"].(string)+"/revert", nil); r.StatusCode != 200 {
		t.Fatalf("revert: %v", out)
	}
	for i := 0; i < 60; i++ {
		recs = cf.Records("z1")
		if len(recs) == 1 && recs[0]["type"] == "A" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(recs) != 1 || recs[0]["type"] != "A" || recs[0]["content"] != "203.0.113.5" {
		t.Fatalf("after undo: %v", recs)
	}
	_, s = c.do("GET", "/api/v1/hosts/local/sites/"+itoa(sid), nil)
	if js := toJSON(s); strings.Contains(js, `"real_ip_cloudflare":true`) || !strings.Contains(js, `"mode":"auto"`) {
		t.Fatalf("site after undo: %s", js)
	}

	// a new site with its way in: one change; its undo deletes the site and the record
	nw := run("site.create", map[string]any{"domains": []string{"blog.example.com"}, "target": map[string]any{"type": "static"}, "tls": map[string]any{"mode": "internal"},
		"access": map[string]any{"mode": "a_record"}})
	found := false
	for _, r := range cf.Records("z1") {
		if r["name"] == "blog.example.com" && r["type"] == "A" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no record for the new site: %v", cf.Records("z1"))
	}
	c.do("POST", "/api/v1/changes/"+nw["id"].(string)+"/revert", nil)
	for i := 0; i < 60; i++ {
		found = false
		for _, r := range cf.Records("z1") {
			if r["name"] == "blog.example.com" {
				found = true
			}
		}
		if !found {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if found {
		t.Fatal("record left behind after undoing the new site")
	}

	// a forged undo is refused
	r, _ := c.do("POST", "/api/v1/hosts/local/changes/site.access.undo", map[string]any{"id": sid, "steps": []any{map[string]any{"kind": "site.delete", "params": map[string]any{"id": sid}}}, "sig": "00"})
	if r.StatusCode == 200 {
		t.Fatal("forged undo accepted")
	}
	// a local name cannot go through the tunnel
	lan := run("site.create", map[string]any{"domains": []string{"nas.example.lan"}, "target": map[string]any{"type": "static"}, "tls": map[string]any{"mode": "internal"}})
	lid := int64(lan["result"].(map[string]any)["id"].(float64))
	if r, _ := c.do("POST", "/api/v1/hosts/local/changes/site.access.set", map[string]any{"id": lid, "mode": "tunnel"}); r.StatusCode == 200 {
		t.Fatal("lan name sent to the tunnel")
	}
}

func TestContainerRole(t *testing.T) {
	cases := map[[3]string]string{
		{"chat-postgres-1", "chat", "pgvector/pgvector:pg16"}: "database",
		{"chat-redis-1", "chat", "redis:7-alpine"}:            "cache",
		{"chat-rails-1", "chat", "chatwoot/chatwoot:v4"}:      "web",
		{"berth-php84", "berth-php84", "berth-php:84"}:        "panel",
		{"tunnel-1", "x", "cloudflare/cloudflared:2025"}:      "infra",
	}
	for in, want := range cases {
		if got := containerRole(in[0], in[1], in[2]); got != want {
			t.Errorf("%v: %s, want %s", in, got, want)
		}
	}
	if webPort([]int{6379, 3000, 9090}) != 3000 || webPort([]int{7433}) != 7433 {
		t.Fatal("web port")
	}
}
