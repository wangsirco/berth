package panel

import (
	"net/http/httptest"
	"testing"
	"time"
)

// A few wrong passwords followed by a successful sign-in from the same place stop counting.
func TestLoginForgivesOwnFailures(t *testing.T) {
	c := newTC(t)
	a := c.app
	now := time.Now().Unix()
	a.db.Exec(`INSERT INTO auth_failures(host, ip, kind, user, ts, count) VALUES('local','10.0.0.9','panel','admin',?,4)`, now-60)
	a.db.Exec(`INSERT INTO sec_sources(host, ip, first_seen, last_seen, auth_fail, score, level) VALUES('local','10.0.0.9',?,?,4,40,'watch')`, now, now)
	r := httptest.NewRequest("POST", "/api/v1/auth/login", nil)
	r.RemoteAddr = "10.0.0.9:5555"
	a.recordLogin(r, "admin", 1, true, "password", "")
	var n int
	a.db.QueryRow(`SELECT COUNT(*) FROM auth_failures WHERE ip='10.0.0.9'`).Scan(&n)
	var score, fails int
	a.db.QueryRow(`SELECT score, auth_fail FROM sec_sources WHERE ip='10.0.0.9'`).Scan(&score, &fails)
	if n != 0 || score != 0 || fails != 0 {
		t.Fatalf("failures %d, score %d, auth_fail %d", n, score, fails)
	}
}

// Requests the edge passes on (tunnel or proxy) are recorded with the visitor's address,
// not the edge container's.
func TestClientIPThroughEdge(t *testing.T) {
	c := newTC(t)
	a := c.app
	a.setSetting("access.edge_secret", "s3cret")
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "172.19.0.2:40000"
	r.Header.Set("X-Berth-Edge", "s3cret")
	r.Header.Set("X-Forwarded-For", "203.0.113.9")
	if got := a.clientIP(r); got != "203.0.113.9" {
		t.Fatalf("got %s", got)
	}
	r.Header.Set("X-Berth-Edge", "wrong")
	if got := a.clientIP(r); got != "172.19.0.2" {
		t.Fatalf("forged header trusted: %s", got)
	}
}
