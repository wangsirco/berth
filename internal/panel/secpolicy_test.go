package panel

import (
	"net"
	"testing"
)

func TestSecMergeLayers(t *testing.T) {
	rules := []SecRule{
		{ID: 1, Scope: scopeMachine, Kind: "source", Spec: SecSpec{Allow: []string{"country:CN", "lan"}}},
		{ID: 2, Scope: scopeTag, Target: "private", Kind: "source", Spec: SecSpec{Allow: []string{"lan", "trusted"}}},
		{ID: 3, Scope: scopeMachine, Kind: "rate", Spec: SecSpec{Requests: 100, Window: 10}},
		{ID: 4, Scope: scopeObject, Target: "site:1", Kind: "rate", Spec: SecSpec{Requests: 500, Window: 10}},
		{ID: 5, Scope: scopeTag, Target: "a", Kind: "rate", Spec: SecSpec{Requests: 50, Window: 10}},
		{ID: 6, Scope: scopeTag, Target: "b", Kind: "rate", Spec: SecSpec{Requests: 20, Window: 10}},
	}
	rv := srcResolver{trusted: parseNets([]string{"203.0.113.9"})}
	e := mergeEffective(rules, nil, "site:1", []string{"private"})
	if len(e.Allow) != 2 {
		t.Fatalf("both layers' allow lists apply: %+v", e.Allow)
	}
	if ok, rule, _ := e.allowed(rv, secReq{IP: net.ParseIP("192.168.1.5"), Country: "LAN"}); !ok {
		t.Fatalf("LAN passes both, stopped by %d", rule)
	}
	if ok, rule, _ := e.allowed(rv, secReq{IP: net.ParseIP("1.2.3.4"), Country: "CN"}); ok || rule != 2 {
		t.Fatalf("China passes the machine but not the tag: %v %d", ok, rule)
	}
	if e.Rate.Requests != 500 || !contains(e.Looser, "rate") {
		t.Fatalf("the object's own rate wins and is flagged looser: %+v %v", e.Rate, e.Looser)
	}
	// two tags on one layer: the stricter
	e = mergeEffective(rules, nil, "site:2", []string{"a", "b"})
	if e.Rate.Requests != 20 {
		t.Fatalf("stricter tag: %+v", e.Rate)
	}
}

func TestSecException(t *testing.T) {
	rules := []SecRule{{ID: 1, Scope: scopeMachine, Kind: "source", Spec: SecSpec{Allow: []string{"country:CN"}}}}
	exc := []secExc{{ID: 9, Scope: scopeObject, Target: "site:7", RuleID: 1}}
	e := mergeEffective(rules, exc, "site:7", nil)
	if len(e.Allow) != 0 || len(e.Exempted) != 1 {
		t.Fatalf("exception lifts the machine rule: %+v", e)
	}
	if ok, _, _ := e.allowed(srcResolver{}, secReq{IP: net.ParseIP("8.8.8.8"), Country: "US"}); !ok {
		t.Fatal("open to the world here")
	}
	e = mergeEffective(rules, exc, "site:8", nil)
	if ok, _, _ := e.allowed(srcResolver{}, secReq{IP: net.ParseIP("8.8.8.8"), Country: "US"}); ok {
		t.Fatal("other objects still bound")
	}
	if p := checkRules(rules, []secExc{{ID: 3, Scope: scopeObject, Target: "x", RuleID: 42}}, nil, srcResolver{}); len(p) != 1 || p[0].Code != "dead_exception" {
		t.Fatalf("%+v", p)
	}
}

func TestSecCheckNobodyAndDuplicates(t *testing.T) {
	rules := []SecRule{
		{ID: 1, Scope: scopeMachine, Kind: "source", Spec: SecSpec{Allow: []string{"country:CN"}}},
		{ID: 2, Scope: scopeObject, Target: "site:1", Kind: "source", Spec: SecSpec{Allow: []string{"lan"}}},
		{ID: 3, Scope: scopeObject, Target: "site:2", Kind: "source", Spec: SecSpec{Allow: []string{"country:CN"}}},
		{ID: 4, Scope: scopeObject, Target: "site:3", Kind: "source", Spec: SecSpec{Allow: []string{"203.0.113.0/24"}}},
	}
	objs := map[string][]string{"site:1": nil, "site:2": nil, "site:3": nil}
	ps := checkRules(rules, nil, objs, srcResolver{})
	var nobody, dup int
	for _, p := range ps {
		switch p.Code {
		case "nobody":
			nobody++
			if p.Object != "site:1" || p.RuleID != 2 {
				t.Fatalf("%+v", p)
			}
		case "duplicate":
			dup++
			if p.RuleID != 3 || p.Other != 1 {
				t.Fatalf("%+v", p)
			}
		}
	}
	// site:3: a network and a country may overlap — not reported (we only report certainties)
	if nobody != 1 || dup != 1 {
		t.Fatalf("%+v", ps)
	}
}

func TestSecClientsAndPaths(t *testing.T) {
	rules := []SecRule{
		{ID: 1, Scope: scopeObject, Target: "site:1", Kind: "client", Spec: SecSpec{Clients: []string{"bitwarden", "browser"}, DenyKinds: []string{"scanner"}}},
		{ID: 2, Scope: scopeObject, Target: "site:1", Kind: "path", Spec: SecSpec{Path: "/admin", Allow: []string{"lan"}}},
	}
	e := mergeEffective(rules, nil, "site:1", nil)
	rv := srcResolver{}
	pub := net.ParseIP("198.51.100.4")
	cases := []struct {
		q  secReq
		ok bool
	}{
		{secReq{IP: pub, Client: "bitwarden", Path: "/api/sync"}, true},
		{secReq{IP: pub, Path: "/"}, true}, // the web vault in a browser
		{secReq{IP: pub, Kind: "tool", Path: "/api/sync"}, false},
		{secReq{IP: pub, Client: "bitwarden", Path: "/admin"}, false},
		{secReq{IP: net.ParseIP("192.168.1.2"), Path: "/admin"}, true},
	}
	for _, c := range cases {
		if ok, _, why := e.allowed(rv, c.q); ok != c.ok {
			t.Errorf("%+v: got %v (%s)", c.q, ok, why)
		}
	}
	p := previewRules(e, rv, []secReq{{IP: pub, Kind: "tool"}, {IP: pub, Kind: "tool"}, {IP: net.ParseIP("192.0.2.1")}}, []string{"198.51.100.4"})
	if p.Sources != 2 || p.Blocked != 1 || p.Self != 1 || p.Humans != 0 {
		t.Fatalf("%+v", p)
	}
}

func TestSecNetworkVsCountry(t *testing.T) {
	rv := srcResolver{country: func(ip net.IP) string {
		if ip.String() == "198.51.100.0" {
			return "NZ"
		}
		return ""
	}}
	if overlap("country:US", "203.0.113.0/24", rv) {
		t.Fatal("a network with no country is in no country")
	}
	if !overlap("country:NZ", "198.51.100.0/24", rv) || overlap("country:US", "198.51.100.0/24", rv) {
		t.Fatal("by the network's country")
	}
	if !overlap("country:US", "10.0.0.0/8", srcResolver{}) {
		t.Fatal("without a resolver: unknown counts as overlapping")
	}
}
