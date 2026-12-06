package panel

// Finding a site's pages for the search-engine push: from its own sitemap (robots.txt
// first, then the usual places), or, when it has none, by following its links from the
// front page the way a search engine would (same site only, robots.txt respected, a
// limited number of pages, slowly). Sites on this machine are read through the local
// edge, so nothing depends on the router sending traffic back in.

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/tls"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const seoUA = "BerthSEO/1.0 (+https://github.com/wangsirco/berth)"

type seoPage struct {
	URL     string
	Lastmod string
	Title   string
}

// seoClient reads a site; local sites go to this machine's edge directly.
func seoClient(local bool) *http.Client {
	tr := &http.Transport{TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 20 * time.Second, MaxIdleConnsPerHost: 4}
	if local {
		d := &net.Dialer{Timeout: 5 * time.Second}
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			_, port, _ := net.SplitHostPort(addr)
			return d.DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
		}
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // talking to ourselves over loopback
	}
	return &http.Client{Transport: tr, Timeout: 30 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return http.ErrUseLastResponse
		}
		return nil
	}}
}

func seoGet(ctx context.Context, c *http.Client, u string, max int64) (*http.Response, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", seoUA)
	resp, err := c.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	var r io.Reader = io.LimitReader(resp.Body, max)
	if strings.HasSuffix(strings.ToLower(resp.Request.URL.Path), ".gz") {
		if gz, err := gzip.NewReader(r); err == nil {
			r = io.LimitReader(gz, max)
		}
	}
	b, err := io.ReadAll(r)
	return resp, b, err
}

// robots: the Sitemap lines and the Disallow rules for every crawler (User-agent: *).
type robots struct {
	sitemaps []string
	disallow []string
	allow    []string
}

func parseRobots(b []byte) robots {
	var r robots
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	mine := false
	for sc.Scan() {
		line := strings.TrimSpace(strings.SplitN(sc.Text(), "#", 2)[0])
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch k {
		case "sitemap":
			r.sitemaps = append(r.sitemaps, v)
		case "user-agent":
			mine = v == "*" || strings.Contains(strings.ToLower(seoUA), strings.ToLower(v))
		case "disallow":
			if mine && v != "" {
				r.disallow = append(r.disallow, v)
			}
		case "allow":
			if mine && v != "" {
				r.allow = append(r.allow, v)
			}
		}
	}
	return r
}

// allowed: the longest matching rule wins, as search engines do (no wildcards beyond a trailing *).
func (r robots) allowed(path string) bool {
	best, ok := -1, true
	for _, list := range []struct {
		rules []string
		allow bool
	}{{r.disallow, false}, {r.allow, true}} {
		for _, p := range list.rules {
			p = strings.TrimSuffix(strings.TrimSuffix(p, "$"), "*")
			if strings.HasPrefix(path, p) && len(p) > best {
				best, ok = len(p), list.allow
			}
		}
	}
	return ok
}

type smURL struct {
	Loc     string `xml:"loc"`
	Lastmod string `xml:"lastmod"`
}
type smDoc struct {
	XMLName  xml.Name
	URLs     []smURL `xml:"url"`
	Sitemaps []smURL `xml:"sitemap"`
}

// discoverSitemap finds the site's own sitemap and reads every page in it (sitemap
// indexes followed, at most 30 files and 50,000 pages). It returns the first sitemap's
// address, or "" when the site has none.
func discoverSitemap(ctx context.Context, c *http.Client, base string, rb robots, same func(string) bool) (string, []seoPage) {
	cands := append([]string{}, rb.sitemaps...)
	for _, p := range []string{"/sitemap.xml", "/sitemap_index.xml", "/wp-sitemap.xml", "/sitemap.xml.gz"} {
		cands = append(cands, base+p)
	}
	for _, first := range cands {
		if !same(first) {
			continue
		}
		pages, ok := readSitemaps(ctx, c, first, same)
		if ok && len(pages) > 0 {
			return first, pages
		}
	}
	return "", nil
}

func readSitemaps(ctx context.Context, c *http.Client, first string, same func(string) bool) ([]seoPage, bool) {
	queue, seen := []string{first}, map[string]bool{}
	var out []seoPage
	got := map[string]bool{}
	files := 0
	found := false
	for len(queue) > 0 && files < 30 && len(out) < 50000 {
		u := queue[0]
		queue = queue[1:]
		if seen[u] {
			continue
		}
		seen[u] = true
		files++
		resp, b, err := seoGet(ctx, c, u, 50<<20)
		if err != nil || resp.StatusCode != 200 {
			continue
		}
		var d smDoc
		if xml.Unmarshal(b, &d) != nil || (d.XMLName.Local != "urlset" && d.XMLName.Local != "sitemapindex") {
			continue // an HTML page answering every address is not a sitemap
		}
		found = true
		for _, s := range d.Sitemaps {
			if loc := strings.TrimSpace(s.Loc); same(loc) {
				queue = append(queue, loc)
			}
		}
		for _, x := range d.URLs {
			loc := strings.TrimSpace(x.Loc)
			if same(loc) && !got[loc] {
				got[loc] = true
				out = append(out, seoPage{URL: loc, Lastmod: strings.TrimSpace(x.Lastmod)})
			}
		}
	}
	return out, found
}

var (
	hrefRe  = regexp.MustCompile(`(?i)<a\s[^>]*?href\s*=\s*["']([^"'#]+)`)
	titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	noIdxRe = regexp.MustCompile(`(?i)<meta[^>]+name=["']robots["'][^>]+content=["'][^"']*noindex`)
	skipExt = regexp.MustCompile(`(?i)\.(jpe?g|png|gif|webp|avif|svg|ico|css|js|mjs|json|xml|txt|pdf|zip|gz|tar|7z|rar|mp4|webm|mp3|wav|woff2?|ttf|eot|exe|dmg|apk)$`)
)

// crawl follows links from the front page: same site, HTML only, robots.txt respected,
// pages marked noindex left out, at most limit pages and depth levels, two at a time.
func crawl(ctx context.Context, c *http.Client, base string, rb robots, same func(string) bool, limit, depth int) []seoPage {
	type item struct {
		u string
		d int
	}
	var (
		mu    sync.Mutex
		out   []seoPage
		seen  = map[string]bool{base + "/": true}
		queue = []item{{base + "/", 0}}
	)
	for len(queue) > 0 && len(out) < limit && ctx.Err() == nil {
		batch := queue
		if len(batch) > 2 {
			batch = batch[:2]
		}
		queue = queue[len(batch):]
		var wg sync.WaitGroup
		for _, it := range batch {
			wg.Add(1)
			go func(it item) {
				defer wg.Done()
				resp, b, err := seoGet(ctx, c, it.u, 5<<20)
				if err != nil || resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "html") {
					return
				}
				final := resp.Request.URL.String()
				if !same(final) {
					return
				}
				page := string(b)
				title := ""
				if m := titleRe.FindStringSubmatch(page); m != nil {
					title = strings.Join(strings.Fields(html.UnescapeString(m[1])), " ")
				}
				var links []item
				if it.d < depth {
					for _, m := range hrefRe.FindAllStringSubmatch(page, 400) {
						ref, err := resp.Request.URL.Parse(html.UnescapeString(strings.TrimSpace(m[1])))
						if err != nil || (ref.Scheme != "http" && ref.Scheme != "https") {
							continue
						}
						ref.Fragment = ""
						s := ref.String()
						if !same(s) || skipExt.MatchString(ref.Path) || !rb.allowed(ref.EscapedPath()) {
							continue
						}
						links = append(links, item{s, it.d + 1})
					}
				}
				mu.Lock()
				defer mu.Unlock()
				if !noIdxRe.MatchString(page) && len(out) < limit {
					out = append(out, seoPage{URL: final, Title: truncate(title, 120)})
				}
				for _, l := range links {
					if !seen[l.u] && len(seen) < limit*4 {
						seen[l.u] = true
						queue = append(queue, l)
					}
				}
			}(it)
		}
		wg.Wait()
		select { // be gentle with the site
		case <-ctx.Done():
		case <-time.After(150 * time.Millisecond):
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return len(out[i].URL) < len(out[j].URL) || (len(out[i].URL) == len(out[j].URL) && out[i].URL < out[j].URL)
	})
	return out
}

// sitemapXML writes the pages as a sitemap.
func sitemapXML(pages []seoPage) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	for _, p := range pages {
		b.WriteString("  <url><loc>")
		xml.EscapeText(&b, []byte(p.URL))
		b.WriteString("</loc>")
		if p.Lastmod != "" {
			b.WriteString("<lastmod>")
			xml.EscapeText(&b, []byte(p.Lastmod))
			b.WriteString("</lastmod>")
		}
		b.WriteString("</url>\n")
	}
	b.WriteString("</urlset>\n<!-- generated by Berth -->\n")
	return []byte(b.String())
}

// llmsTxt: the llms.txt proposal — a short Markdown index of the site for AI tools.
func llmsTxt(domain string, pages []seoPage) []byte {
	var b strings.Builder
	home := domain
	for _, p := range pages {
		if u, err := url.Parse(p.URL); err == nil && (u.Path == "" || u.Path == "/") && p.Title != "" {
			home = p.Title
		}
	}
	fmt.Fprintf(&b, "# %s\n\n> %s (%s)\n\n## Pages\n\n", home, home, domain)
	for i, p := range pages {
		if i >= 500 {
			break
		}
		t := p.Title
		if t == "" {
			t = p.URL
		}
		fmt.Fprintf(&b, "- [%s](%s)\n", strings.NewReplacer("[", "(", "]", ")").Replace(t), p.URL)
	}
	return []byte(b.String())
}

// fetchTitles fills in page titles (for llms.txt) for up to n pages that lack one.
func fetchTitles(ctx context.Context, c *http.Client, pages []seoPage, n int) {
	for i := range pages {
		if n <= 0 || ctx.Err() != nil {
			return
		}
		if pages[i].Title != "" {
			continue
		}
		n--
		resp, b, err := seoGet(ctx, c, pages[i].URL, 512<<10)
		if err == nil && resp.StatusCode == 200 {
			if m := titleRe.FindStringSubmatch(string(b)); m != nil {
				pages[i].Title = truncate(strings.Join(strings.Fields(html.UnescapeString(m[1])), " "), 120)
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
}
