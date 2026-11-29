package accesslog

import (
	"fmt"
	"testing"
)

func TestSourcesPerAddress(t *testing.T) {
	m := newMinute("s1", 0)
	add := func(ip, path string, status int, h map[string][]string) {
		e := &entry{Status: status}
		e.Request.ClientIP = ip
		e.Request.URI = path
		e.Request.Host = "example.com"
		e.Request.Headers = h
		m.add(e, nil, nil)
	}
	ua := map[string][]string{"User-Agent": {"Mozilla/5.0"}}
	add("203.0.113.5", "/", 200, ua)
	add("203.0.113.5", "/.env", 404, ua)
	add("203.0.113.5", "/identity/connect/token", 400, map[string][]string{"Bitwarden-Client-Name": {"mobile"}})
	add("198.51.100.7", "/admin", 403, map[string][]string{"User-Agent": {"curl/8.5"}})
	s := m.Sources["203.0.113.5"]
	if s == nil || s.Req != 3 || s.Scans != 1 || s.AuthFail != 1 || s.Err != 2 || s.Client != "bitwarden" {
		t.Fatalf("%+v", s)
	}
	o := m.Sources["198.51.100.7"]
	if o.Denied != 1 || o.Kind != "tool" {
		t.Fatalf("%+v", o)
	}
	n := newMinute("s1", 0)
	n.Merge(m)
	n.Merge(m)
	if n.Sources["203.0.113.5"].Req != 6 {
		t.Fatal("merge adds up")
	}
}

func TestSourcesCapped(t *testing.T) {
	m := newMinute("s1", 0)
	for i := 0; i < 1000; i++ {
		e := &entry{Status: 200}
		e.Request.ClientIP = fmt.Sprintf("10.0.%d.%d", i/250, i%250)
		m.add(e, nil, nil)
	}
	if len(m.Sources) > maxSources {
		t.Fatal(len(m.Sources))
	}
}

