package panel

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestRobotsRules(t *testing.T) {
	r := parseRobots([]byte("User-agent: Googlebot\nDisallow: /\n\nUser-agent: *\nDisallow: /admin\nAllow: /admin/public\nSitemap: https://x.test/s.xml\n"))
	if len(r.sitemaps) != 1 || r.sitemaps[0] != "https://x.test/s.xml" {
		t.Fatalf("sitemaps %v", r.sitemaps)
	}
	for p, want := range map[string]bool{"/": true, "/blog": true, "/admin": false, "/admin/x": false, "/admin/public/a": true} {
		if r.allowed(p) != want {
			t.Errorf("allowed(%s) = %v", p, !want)
		}
	}
}

func TestGoogleProperty(t *testing.T) {
	props := []string{"https://www.example.com/", "sc-domain:example.com", "sc-domain:shop.example.com"}
	if got := googleProperty(props, "a.shop.example.com"); got != "sc-domain:shop.example.com" {
		t.Errorf("got %s", got)
	}
	if got := googleProperty(props, "example.com"); got != "sc-domain:example.com" {
		t.Errorf("got %s", got)
	}
	if got := googleProperty([]string{"https://www.example.com/"}, "www.example.com"); got != "https://www.example.com/" {
		t.Errorf("got %s", got)
	}
	if got := googleProperty(props, "other.com"); got != "" {
		t.Errorf("got %s", got)
	}
}

func TestRuleCovers(t *testing.T) {
	s := Site{ID: 3, Enabled: true, Domains: []string{"blog.example.com"}}
	s.Target.Type = "static"
	for _, c := range []struct {
		m    seoMatch
		want bool
	}{{seoMatch{All: true}, true}, {seoMatch{Sites: []int64{3}}, true}, {seoMatch{Domains: []string{"*.example.com"}}, true},
		{seoMatch{Domains: []string{"*.other.com"}}, false}, {seoMatch{Sites: []int64{4}}, false}} {
		if (seoRule{Match: c.m}).covers(s) != c.want {
			t.Errorf("%+v: want %v", c.m, c.want)
		}
	}
	local := Site{ID: 4, Enabled: true, Domains: []string{"nas.local"}}
	if (seoRule{Match: seoMatch{All: true}}).covers(local) {
		t.Error("a .local site must never be pushed")
	}
}

func TestCrawlAndSitemap(t *testing.T) {
	var base string
	mux := http.NewServeMux()
	page := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, body)
		}
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		page(`<title>Home</title><a href="/a">a</a><a href="/b">b</a><a href="/admin/x">x</a><a href="https://elsewhere.test/">e</a><a href="/pic.png">p</a>`)(w, r)
	})
	mux.HandleFunc("/a", page(`<title>A &amp; co</title><a href="/c">c</a>`))
	mux.HandleFunc("/b", page(`<meta name="robots" content="noindex"><a href="/a">a</a>`))
	mux.HandleFunc("/c", page(`<title>C</title>`))
	mux.HandleFunc("/admin/x", page(`<title>secret</title>`))
	ts := httptest.NewServer(mux)
	defer ts.Close()
	base = ts.URL
	u, _ := url.Parse(base)
	same := func(s string) bool { p, err := url.Parse(s); return err == nil && p.Host == u.Host }
	rb := parseRobots([]byte("User-agent: *\nDisallow: /admin\n"))
	if sm, _ := discoverSitemap(context.Background(), ts.Client(), base, rb, same); sm != "" {
		t.Fatalf("found a sitemap that isn't there: %s", sm)
	}
	pages := crawl(context.Background(), ts.Client(), base, rb, same, 50, 3)
	var got []string
	for _, p := range pages {
		got = append(got, strings.TrimPrefix(p.URL, base))
	}
	if strings.Join(got, " ") != "/ /a /c" {
		t.Fatalf("pages %v", got)
	}
	xml := string(sitemapXML(pages))
	if !strings.Contains(xml, "<loc>"+base+"/c</loc>") || !strings.Contains(xml, berthMark) {
		t.Fatal(xml)
	}
	if l := string(llmsTxt("x.test", pages)); !strings.HasPrefix(l, "# Home") || !strings.Contains(l, "[A & co]("+base+"/a)") {
		t.Fatal(l)
	}
}

func TestPushIndexNow(t *testing.T) {
	var got map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&got)
		if got["key"] == "bad" {
			w.WriteHeader(403)
			return
		}
		w.WriteHeader(202)
	}))
	defer ts.Close()
	old := indexNowURL
	indexNowURL = ts.URL
	defer func() { indexNowURL = old }()
	n, err := pushIndexNow(context.Background(), "x.test", "k1", []string{"https://x.test/", "https://x.test/a"})
	if err != nil || n != 2 || got["keyLocation"] != "https://x.test/k1.txt" {
		t.Fatalf("n=%d err=%v got=%v", n, err, got)
	}
	if _, err := pushIndexNow(context.Background(), "x.test", "bad", []string{"https://x.test/"}); err == nil || !strings.Contains(fmt.Sprint(err), "seo.indexnow_key") {
		t.Fatalf("err %v", err)
	}
}
