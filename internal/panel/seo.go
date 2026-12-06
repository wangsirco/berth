package panel

// Search-engine and AI push. Rules pick sites (all public sites, chosen ones, name
// patterns such as *.example.com, or site groups) and say where to tell about their pages
// and how often. Each run finds the site's pages (its own sitemap, or by following its
// links when it has none — then the panel serves the sitemap it made), works out which
// pages are new or changed since the last push, and sends just those.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/agent/caddy"
	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
	"github.com/wangsirco/berth/internal/panel/caddycfg"
)

type seoMatch struct {
	All     bool     `json:"all,omitempty"`     // every public site
	Sites   []int64  `json:"sites,omitempty"`   // chosen sites
	Domains []string `json:"domains,omitempty"` // name patterns: shop.example.com, *.example.com
	Groups  []string `json:"groups,omitempty"`  // site groups
}

type seoChannels struct {
	IndexNow       bool   `json:"indexnow,omitempty"`
	Google         string `json:"google,omitempty"`          // account id
	GoogleIndexing bool   `json:"google_indexing,omitempty"` // also the Indexing API (200 a day)
	Baidu          string `json:"baidu,omitempty"`           // account id
	Sitemap        bool   `json:"sitemap,omitempty"`         // make and serve a sitemap for sites without one
	LLMs           bool   `json:"llms,omitempty"`            // make and serve llms.txt
}

type seoRule struct {
	ID         int64       `json:"id"`
	Name       string      `json:"name"`
	Enabled    bool        `json:"enabled"`
	Match      seoMatch    `json:"match"`
	Channels   seoChannels `json:"channels"`
	EveryHours int         `json:"every_hours"`
	LastRun    int64       `json:"last_run"`
	CreatedAt  int64       `json:"created_at"`
	SiteIDs    []int64     `json:"site_ids"` // sites it covers now (computed)
}

type seoAccount struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"` // google | baidu
	Name       string   `json:"name"`
	Email      string   `json:"email,omitempty"`      // google: the service account
	Properties []string `json:"properties,omitempty"` // google: Search Console properties it can use
	Hint       string   `json:"hint,omitempty"`       // baidu: last characters of the token
	CreatedAt  int64    `json:"created_at"`
}

type seoSiteState struct {
	Host       string `json:"host"`
	SiteID     int64  `json:"site_id"`
	Domain     string `json:"domain"`
	Source     string `json:"source"` // site | generated | none
	SitemapURL string `json:"sitemap_url"`
	URLs       int    `json:"urls"`
	LLMs       bool   `json:"llms"`
	CheckedAt  int64  `json:"checked_at"`
	Error      string `json:"error,omitempty"`
}

func (a *App) seoRules() []seoRule {
	rows, err := a.db.Query(`SELECT id, name, enabled, match, channels, every_hours, last_run, created_at FROM seo_rules ORDER BY id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []seoRule{}
	for rows.Next() {
		var r seoRule
		var m, c string
		if rows.Scan(&r.ID, &r.Name, &r.Enabled, &m, &c, &r.EveryHours, &r.LastRun, &r.CreatedAt) == nil {
			json.Unmarshal([]byte(m), &r.Match)
			json.Unmarshal([]byte(c), &r.Channels)
			out = append(out, r)
		}
	}
	return out
}

func (a *App) seoAccount(id string) (seoAccount, map[string]string, error) {
	var x seoAccount
	var enc []byte
	var meta string
	err := a.db.QueryRow(`SELECT id, kind, name, secret_enc, meta, created_at FROM seo_accounts WHERE id=?`, id).Scan(&x.ID, &x.Kind, &x.Name, &enc, &meta, &x.CreatedAt)
	if err != nil {
		return x, nil, errs.New(404, "seo.account_not_found", "id", id)
	}
	json.Unmarshal([]byte(meta), &x)
	sec := map[string]string{}
	if p, err := a.open(enc); err == nil {
		json.Unmarshal(p, &sec)
	}
	return x, sec, nil
}

func (a *App) seoAccounts() []seoAccount {
	rows, err := a.db.Query(`SELECT id, kind, name, meta, created_at FROM seo_accounts ORDER BY id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []seoAccount{}
	for rows.Next() {
		var x seoAccount
		var meta string
		if rows.Scan(&x.ID, &x.Kind, &x.Name, &meta, &x.CreatedAt) == nil {
			json.Unmarshal([]byte(meta), &x)
			x.ID, x.Kind = strings.TrimSpace(x.ID), strings.TrimSpace(x.Kind)
			out = append(out, x)
		}
	}
	return out
}

// seoDomain: the name search engines should know a site by (its first public name).
func seoDomain(s Site) string {
	for _, d := range s.Domains {
		if !strings.HasPrefix(d, "*") && !isLocalName(d) && strings.Contains(d, ".") {
			return strings.ToLower(d)
		}
	}
	return ""
}

func (r seoRule) covers(s Site) bool {
	if !s.Enabled || s.Target.Type == "redirect" || seoDomain(s) == "" {
		return false
	}
	m := r.Match
	if m.All || slices.Contains(m.Sites, s.ID) || (s.Options.Group != "" && slices.Contains(m.Groups, s.Options.Group)) {
		return true
	}
	for _, p := range m.Domains {
		for _, d := range s.Domains {
			if ok, _ := path.Match(strings.ToLower(p), strings.ToLower(d)); ok {
				return true
			}
		}
	}
	return false
}

type hostSite struct {
	host string
	site Site
}

// seoSitesOf: the sites a rule covers, on every server.
func (a *App) seoSitesOf(r seoRule) []hostSite {
	var out []hostSite
	for _, h := range a.siteHosts() {
		list, _ := a.sites(h)
		for _, s := range list {
			if r.covers(s) {
				out = append(out, hostSite{h, s})
			}
		}
	}
	return out
}

func (a *App) siteHosts() []string {
	rows, err := a.db.Query(`SELECT DISTINCT host FROM sites`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var h string
		rows.Scan(&h)
		out = append(out, h)
	}
	return out
}

func (a *App) indexNowKey() string {
	k := a.setting("seo.indexnow_key")
	if k == "" {
		b := make([]byte, 16)
		rand.Read(b)
		k = hex.EncodeToString(b)
		a.setSetting("seo.indexnow_key", k)
	}
	return k
}

func seoDir(domain string) (onHost, inEdge string) {
	return caddy.Root + "/config/seo/" + domain, "/etc/caddy/seo/" + domain
}

// applySEO marks what each site serves for the push, just before rendering.
func (a *App) applySEO(host string, sites []Site) {
	rules := a.seoRules()
	if len(rules) == 0 {
		return
	}
	states := map[int64]seoSiteState{}
	if rows, err := a.db.Query(`SELECT site_id, source, llms FROM seo_sites WHERE host=?`, host); err == nil {
		for rows.Next() {
			var st seoSiteState
			rows.Scan(&st.SiteID, &st.Source, &st.LLMs)
			states[st.SiteID] = st
		}
		rows.Close()
	}
	for i := range sites {
		var x caddycfg.SEOServe
		on := false
		for _, r := range rules {
			if !r.Enabled || !r.covers(sites[i]) {
				continue
			}
			on = true
			if r.Channels.IndexNow {
				x.IndexNowKey = a.indexNowKey()
			}
			st := states[sites[i].ID]
			x.Sitemap = x.Sitemap || (r.Channels.Sitemap && st.Source == "generated")
			x.LLMs = x.LLMs || (r.Channels.LLMs && st.LLMs)
		}
		if on && (x.IndexNowKey != "" || x.Sitemap || x.LLMs) {
			_, x.Dir = seoDir(seoDomain(sites[i]))
			sites[i].Options.SEO = &x
		}
	}
}

// reloadEdge renders a server's sites again and loads them (outside a change: the push
// only adds its own files to sites already set up).
func (a *App) reloadEdge(ctx context.Context, host string) error {
	_, after, err := a.renderWith(host, nil, false)
	if err != nil {
		return err
	}
	return a.call(ctx, host, "POST", "/v1/edge/load", json.RawMessage(after), nil)
}

func (a *App) seoLog(host string, s Site, channel string, n int, err error) {
	ok, detail := 1, ""
	if err != nil {
		e := errs.From(err)
		b, _ := json.Marshal(map[string]any{"code": e.Code, "params": e.Params})
		ok, detail = 0, string(b)
	}
	a.db.Exec(`INSERT INTO seo_log (ts, host, site_id, domain, channel, count, ok, detail) VALUES (?,?,?,?,?,?,?,?)`,
		time.Now().Unix(), host, s.ID, seoDomain(s), channel, n, ok, detail)
	a.db.Exec(`DELETE FROM seo_log WHERE ts < ?`, time.Now().Add(-90*24*time.Hour).Unix())
}

// seoErrText turns a stored failure back into words in the reader's language.
func seoErrText(loc, stored string) string {
	var x struct {
		Code   string         `json:"code"`
		Params map[string]any `json:"params"`
	}
	if json.Unmarshal([]byte(stored), &x) != nil || x.Code == "" {
		return T(loc, stored, nil)
	}
	return T(loc, x.Code, x.Params)
}

const berthMark = "generated by Berth"

// runSEORule does one rule now: every site it covers, in turn.
func (a *App) runSEORule(ctx context.Context, r seoRule, logf func(string, ...any)) {
	a.db.Exec(`UPDATE seo_rules SET last_run=? WHERE id=?`, time.Now().Unix(), r.ID)
	var google string
	var gkey googleKey
	googleErr := error(nil)
	if r.Channels.Google != "" {
		if _, sec, err := a.seoAccount(r.Channels.Google); err != nil {
			googleErr = err
		} else {
			google, gkey, googleErr = googleToken(ctx, sec["key"])
		}
	}
	reload := map[string]bool{}
	type pending struct {
		hs      hostSite
		changed []string
		sitemap string
		source  string
	}
	var todo []pending
	for _, hs := range a.seoSitesOf(r) {
		if ctx.Err() != nil {
			return
		}
		s, host := hs.site, hs.host
		domain := seoDomain(s)
		logf("%s: looking for pages", domain)
		scheme := "https://"
		if s.TLS.Mode == "off" {
			scheme = "http://"
		}
		base := scheme + domain
		c := seoClient(host == "local")
		names := map[string]bool{}
		for _, d := range s.Domains {
			names[strings.ToLower(d)] = true
		}
		same := func(u string) bool {
			p, err := url.Parse(u)
			return err == nil && names[strings.ToLower(p.Hostname())]
		}
		var rb robots
		if resp, b, err := seoGet(ctx, c, base+"/robots.txt", 512<<10); err == nil && resp.StatusCode == 200 && !strings.Contains(resp.Header.Get("Content-Type"), "html") {
			rb = parseRobots(b)
		}
		smURL, pages := discoverSitemap(ctx, c, base, rb, same)
		if smURL != "" { // the one this panel made last time is not the site's own
			if _, b, err := seoGet(ctx, c, smURL, 50<<20); err == nil && strings.Contains(string(b), berthMark) {
				smURL, pages = "", nil
			}
		}
		source := "site"
		var prev seoSiteState
		a.db.QueryRow(`SELECT source, llms FROM seo_sites WHERE host=? AND site_id=?`, host, s.ID).Scan(&prev.Source, &prev.LLMs)
		onHost, _ := seoDir(domain)
		if smURL == "" {
			source = "none"
			if r.Channels.Sitemap {
				logf("%s: no sitemap; following links from the front page", domain)
				pages = crawl(ctx, c, base, rb, same, 500, 4)
				if len(pages) > 0 {
					source, smURL = "generated", base+"/sitemap.xml"
					a.seoWrite(ctx, host, onHost, "sitemap.xml", sitemapXML(pages))
				}
			}
		}
		llms := false
		if r.Channels.LLMs && len(pages) > 0 {
			own := false
			if resp, b, err := seoGet(ctx, c, base+"/llms.txt", 64<<10); err == nil && resp.StatusCode == 200 && !strings.Contains(string(b), berthMark) && strings.HasPrefix(strings.TrimSpace(string(b)), "#") {
				own = true // the site has its own
			}
			if !own {
				fetchTitles(ctx, c, pages, 100)
				a.seoWrite(ctx, host, onHost, "llms.txt", append(llmsTxt(domain, pages), []byte("\n<!-- "+berthMark+" -->\n")...))
				llms = true
			}
		}
		if source != prev.Source || llms != prev.LLMs || (r.Channels.IndexNow && prev.Source == "") {
			reload[host] = true
		}
		// which pages are new or changed since they were last seen
		now := time.Now().Unix()
		known := map[string]string{}
		if rows, err := a.db.Query(`SELECT url, lastmod FROM seo_urls WHERE host=? AND site_id=?`, host, s.ID); err == nil {
			for rows.Next() {
				var u, lm string
				rows.Scan(&u, &lm)
				known[u] = lm
			}
			rows.Close()
		}
		for _, p := range pages {
			lm, ok := known[p.URL]
			switch {
			case !ok:
				a.db.Exec(`INSERT OR IGNORE INTO seo_urls (host, site_id, url, lastmod, seen_at, changed_at) VALUES (?,?,?,?,?,?)`, host, s.ID, p.URL, p.Lastmod, now, now)
			case lm != p.Lastmod:
				a.db.Exec(`UPDATE seo_urls SET lastmod=?, seen_at=?, changed_at=? WHERE host=? AND site_id=? AND url=?`, p.Lastmod, now, now, host, s.ID, p.URL)
			default:
				a.db.Exec(`UPDATE seo_urls SET seen_at=? WHERE host=? AND site_id=? AND url=?`, now, host, s.ID, p.URL)
			}
		}
		a.db.Exec(`DELETE FROM seo_urls WHERE host=? AND site_id=? AND seen_at < ?`, host, s.ID, now-30*86400) // gone from the site for a month
		errText := ""
		if len(pages) == 0 {
			errText = "seo.no_pages"
		}
		a.db.Exec(`INSERT INTO seo_sites (host, site_id, domain, source, sitemap_url, urls, llms, checked_at, error) VALUES (?,?,?,?,?,?,?,?,?)
			ON CONFLICT(host, site_id) DO UPDATE SET domain=excluded.domain, source=excluded.source, sitemap_url=excluded.sitemap_url, urls=excluded.urls,
			llms=excluded.llms, checked_at=excluded.checked_at, error=excluded.error`, host, s.ID, domain, source, smURL, len(pages), llms, now, errText)
		logf("%s: %d pages (%s)", domain, len(pages), source)
		todo = append(todo, pending{hs: hs, sitemap: smURL, source: source})
	}
	// the key file and generated files must be reachable before search engines look
	for h := range reload {
		if err := a.reloadEdge(ctx, h); err != nil {
			log.Printf("seo: reload edge on %s: %v", h, err)
		}
	}
	for _, p := range todo {
		a.seoPushSite(ctx, r, p.hs, p.sitemap, google, gkey, googleErr, logf)
	}
}

// unpushed: a site's pages new or changed since this channel last heard about them.
func (a *App) unpushed(host string, id int64, ch string) []string {
	rows, err := a.db.Query(`SELECT url FROM seo_urls WHERE host=? AND site_id=? AND COALESCE(json_extract(pushed, '$.'||?), 0) < changed_at ORDER BY changed_at DESC, url`, host, id, ch)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var u string
		rows.Scan(&u)
		out = append(out, u)
	}
	return out
}

func (a *App) markPushed(host string, id int64, ch string, urls []string) {
	now := time.Now().Unix()
	for _, u := range urls {
		a.db.Exec(`UPDATE seo_urls SET pushed=json_set(pushed, '$.'||?, ?) WHERE host=? AND site_id=? AND url=?`, ch, now, host, id, u)
	}
}

func (a *App) seoPushSite(ctx context.Context, r seoRule, hs hostSite, sitemap, google string, gkey googleKey, googleErr error, logf func(string, ...any)) {
	s, host := hs.site, hs.host
	domain := seoDomain(s)
	if r.Channels.IndexNow {
		if urls := a.unpushed(host, s.ID, "indexnow"); len(urls) > 0 {
			n, err := pushIndexNow(ctx, domain, a.indexNowKey(), urls)
			a.markPushed(host, s.ID, "indexnow", urls[:n])
			a.seoLog(host, s, "indexnow", n, err)
			logf("%s: IndexNow %d", domain, n)
		}
	}
	if r.Channels.Google != "" {
		urls := a.unpushed(host, s.ID, "google")
		if len(urls) > 0 || googleErr != nil {
			err := googleErr
			n := 0
			if err == nil {
				acct, _, _ := a.seoAccount(r.Channels.Google)
				prop := googleProperty(acct.Properties, domain)
				if prop == "" { // the account list may be old: ask again
					if props, e := googleSites(ctx, google); e == nil {
						prop = googleProperty(props, domain)
						a.seoSetMeta(acct.ID, map[string]any{"email": gkey.ClientEmail, "properties": props})
					}
				}
				switch {
				case prop == "":
					err = errs.New(400, "seo.google_no_property", "domain", domain, "email", gkey.ClientEmail)
				case sitemap == "":
					err = errs.New(400, "seo.google_no_sitemap", "domain", domain)
				default:
					err = googleSubmitSitemap(ctx, google, prop, sitemap)
					if err == nil {
						n = len(urls)
						a.markPushed(host, s.ID, "google", urls)
					}
				}
			}
			a.seoLog(host, s, "google", n, err)
			logf("%s: Google sitemap %d", domain, n)
		}
		if r.Channels.GoogleIndexing && googleErr == nil {
			if urls := a.unpushed(host, s.ID, "google_indexing"); len(urls) > 0 {
				left := a.googleQuotaLeft(r.Channels.Google)
				if len(urls) > left {
					urls = urls[:left]
				}
				if len(urls) > 0 {
					n, err := googleNotify(ctx, google, urls)
					a.googleQuotaUse(r.Channels.Google, n)
					a.markPushed(host, s.ID, "google_indexing", urls[:n])
					a.seoLog(host, s, "google_indexing", n, err)
				}
			}
		}
	}
	if r.Channels.Baidu != "" {
		if urls := a.unpushed(host, s.ID, "baidu"); len(urls) > 0 {
			_, sec, err := a.seoAccount(r.Channels.Baidu)
			n := 0
			if err == nil {
				n, _, err = pushBaidu(ctx, domain, sec["token"], urls)
				a.markPushed(host, s.ID, "baidu", urls[:min(n, len(urls))])
			}
			a.seoLog(host, s, "baidu", n, err)
			logf("%s: Baidu %d", domain, n)
		}
	}
}

// Google's Indexing API allows 200 notifications a day per project.
func (a *App) googleQuotaLeft(acct string) int {
	day, n, _ := strings.Cut(a.setting("seo.google_day."+acct), ":")
	if day != time.Now().UTC().Format("2006-01-02") {
		return 200
	}
	used, _ := strconv.Atoi(n)
	return max(0, 200-used)
}

func (a *App) googleQuotaUse(acct string, n int) {
	a.setSetting("seo.google_day."+acct, time.Now().UTC().Format("2006-01-02")+":"+strconv.Itoa(200-a.googleQuotaLeft(acct)+n))
}

func (a *App) seoSetMeta(id string, meta map[string]any) {
	b, _ := json.Marshal(meta)
	a.db.Exec(`UPDATE seo_accounts SET meta=? WHERE id=?`, string(b), id)
}

// seoWrite puts a generated file where the edge serves it from.
func (a *App) seoWrite(ctx context.Context, host, dir, name string, body []byte) {
	for _, d := range []string{caddy.Root + "/config/seo", dir} {
		a.call(ctx, host, "POST", "/v1/files/mkdir", map[string]any{"root": "/", "path": d}, nil) // already there is fine
	}
	if err := a.call(ctx, host, "POST", "/v1/files/write", map[string]any{"root": "/", "path": dir + "/" + name, "content": body}, nil); err != nil {
		log.Printf("seo: write %s/%s: %v", dir, name, err)
	}
}

// seoLoop runs each rule when it is due.
func (a *App) seoLoop(ctx context.Context) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for _, r := range a.seoRules() {
			if !r.Enabled || time.Now().Unix()-r.LastRun < int64(max(1, r.EveryHours))*3600 {
				continue
			}
			rctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
			a.runSEORule(rctx, r, func(string, ...any) {})
			cancel()
		}
	}
}

// ---- changes ----

type seoAccountParams struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Key   string `json:"key"`   // google: the service account's JSON key
	Token string `json:"token"` // baidu
}

type seoRuleParams struct {
	ID         int64       `json:"id"`
	Name       string      `json:"name"`
	Enabled    *bool       `json:"enabled"`
	Match      seoMatch    `json:"match"`
	Channels   seoChannels `json:"channels"`
	EveryHours int         `json:"every_hours"`
}

func (a *App) checkSEORule(p *seoRuleParams) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || len([]rune(p.Name)) > 60 {
		return errs.New(400, "seo.bad_name")
	}
	if p.EveryHours == 0 {
		p.EveryHours = 24
	}
	if p.EveryHours < 1 || p.EveryHours > 168 {
		return errs.New(400, "settings.range", "min", 1, "max", 168)
	}
	m := p.Match
	if !m.All && len(m.Sites) == 0 && len(m.Domains) == 0 && len(m.Groups) == 0 {
		return errs.New(400, "seo.no_match")
	}
	for _, d := range m.Domains {
		if _, err := path.Match(d, "x"); err != nil || strings.ContainsAny(d, " /") {
			return errs.New(400, "seo.bad_pattern", "pattern", d)
		}
	}
	c := p.Channels
	if !c.IndexNow && c.Google == "" && c.Baidu == "" && !c.Sitemap && !c.LLMs {
		return errs.New(400, "seo.no_channel")
	}
	for _, id := range []string{c.Google, c.Baidu} {
		if id != "" {
			if _, _, err := a.seoAccount(id); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *App) seoRule(id int64) (seoRule, error) {
	for _, r := range a.seoRules() {
		if r.ID == id {
			return r, nil
		}
	}
	return seoRule{}, errs.New(404, "seo.rule_not_found", "id", id)
}

func (a *App) reloadEdgesFor(ctx context.Context) {
	for _, h := range a.siteHosts() {
		if err := a.reloadEdge(ctx, h); err != nil {
			log.Printf("seo: reload edge on %s: %v", h, err)
		}
	}
}

func init() {
	startHooks = append(startHooks, func(a *App, ctx context.Context) { go a.seoLoop(ctx) })

	change.Register(change.Kind{
		Name: "seo.account.set", Perm: "sites.manage", Scope: "sites:write", Title: "kind.seo.account.set", CLI: "berth seo account set {{.id}} --kind {{.kind}}",
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "string"}, "kind": {Type: "string", Enum: []string{"google", "baidu"}}, "name": {Type: "string"},
			"key": {Type: "string", Desc: "google: the service account JSON key"}, "token": {Type: "string", Desc: "baidu: the push token"}}, Required: []string{"id", "kind"}},
		Redact: []string{"key", "token"},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p seoAccountParams
			json.Unmarshal(raw, &p)
			if !integrationIDRe.MatchString(p.ID) {
				return change.Plan{}, errs.New(400, "dns.bad_account_id")
			}
			sp := map[string]any{"id": p.ID, "kind": p.Kind}
			switch p.Kind {
			case "google":
				tok, k, err := googleToken(env.Ctx, p.Key)
				if err != nil {
					return change.Plan{}, err
				}
				props, err := googleSites(env.Ctx, tok)
				if err != nil {
					return change.Plan{}, err
				}
				sp["email"], sp["n"] = k.ClientEmail, len(props)
			case "baidu":
				if len(strings.TrimSpace(p.Token)) < 8 {
					return change.Plan{}, errs.New(400, "seo.baidu_bad_token")
				}
			default:
				return change.Plan{}, errs.New(400, "params.enum", "name", "kind", "allowed", "google, baidu")
			}
			return change.Plan{Summary: "plan.seo.account.set_" + p.Kind, SummaryP: sp, Risk: change.RiskLow, Undoable: true,
				Affected: []change.Object{{Type: "seo_account", ID: p.ID, Name: firstNonEmpty(p.Name, p.ID)}}}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p seoAccountParams
			json.Unmarshal(raw, &p)
			meta := map[string]any{}
			sec := map[string]string{}
			if p.Kind == "google" {
				tok, k, err := googleToken(env.Ctx, p.Key)
				if err != nil {
					return nil, nil, err
				}
				props, err := googleSites(env.Ctx, tok)
				if err != nil {
					return nil, nil, err
				}
				meta["email"], meta["properties"], sec["key"] = k.ClientEmail, props, p.Key
			} else {
				t := strings.TrimSpace(p.Token)
				meta["hint"], sec["token"] = "…"+t[max(0, len(t)-4):], t
			}
			plain, _ := json.Marshal(sec)
			enc, err := a.seal(plain)
			if err != nil {
				return nil, nil, err
			}
			mb, _ := json.Marshal(meta)
			if _, err := a.db.Exec(`INSERT INTO seo_accounts (id, kind, name, secret_enc, meta, created_at) VALUES (?,?,?,?,?,?)
				ON CONFLICT(id) DO UPDATE SET kind=excluded.kind, name=excluded.name, secret_enc=excluded.secret_enc, meta=excluded.meta`,
				p.ID, p.Kind, firstNonEmpty(p.Name, p.ID), enc, string(mb), time.Now().Unix()); err != nil {
				return nil, nil, err
			}
			u, _ := json.Marshal(map[string]string{"id": p.ID})
			return meta, &change.UndoRecipe{Kind: "seo.account.delete", Params: u}, nil
		},
	})
	change.Register(change.Kind{
		Name: "seo.account.delete", Perm: "sites.manage", Scope: "sites:write", Title: "kind.seo.account.delete", CLI: "berth seo account rm {{.id}}",
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "string"}}, Required: []string{"id"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			a := svc(env)
			var p struct{ ID string }
			json.Unmarshal(raw, &p)
			x, _, err := a.seoAccount(p.ID)
			if err != nil {
				return change.Plan{}, err
			}
			for _, r := range a.seoRules() {
				if r.Channels.Google == p.ID || r.Channels.Baidu == p.ID {
					return change.Plan{}, errs.New(409, "seo.account_in_use", "rule", r.Name)
				}
			}
			return change.Plan{Summary: "plan.seo.account.delete", SummaryP: map[string]any{"id": x.ID}, Risk: change.RiskMedium,
				Affected: []change.Object{{Type: "seo_account", ID: x.ID, Name: x.Name}}}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			var p struct{ ID string }
			json.Unmarshal(raw, &p)
			_, err := svc(env).db.Exec(`DELETE FROM seo_accounts WHERE id=?`, p.ID)
			return nil, nil, err
		},
	})
	change.Register(change.Kind{
		Name: "seo.rule.set", Perm: "sites.manage", Scope: "sites:write", Title: "kind.seo.rule.set", CLI: "berth seo rule set {{.name}}",
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "integer", Desc: "0 for a new rule"}, "name": {Type: "string"}, "enabled": {Type: "boolean"},
			"match":    {Type: "object", Desc: "{all, sites:[site ids], domains:[patterns like *.example.com], groups:[site groups]}"},
			"channels": {Type: "object", Desc: "{indexnow, google:account id, google_indexing, baidu:account id, sitemap, llms}"}, "every_hours": {Type: "integer"}},
			Required: []string{"name", "match", "channels"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			a := svc(env)
			var p seoRuleParams
			json.Unmarshal(raw, &p)
			if err := a.checkSEORule(&p); err != nil {
				return change.Plan{}, err
			}
			if p.ID > 0 {
				if _, err := a.seoRule(p.ID); err != nil {
					return change.Plan{}, err
				}
			}
			n := len(a.seoSitesOf(seoRule{Match: p.Match}))
			return change.Plan{Summary: "plan.seo.rule.set", SummaryP: map[string]any{"name": p.Name, "n": n, "hours": p.EveryHours}, Risk: change.RiskLow, Undoable: true,
				Affected: []change.Object{{Type: "seo_rule", ID: strconv.FormatInt(p.ID, 10), Name: p.Name}}}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p seoRuleParams
			json.Unmarshal(raw, &p)
			if err := a.checkSEORule(&p); err != nil {
				return nil, nil, err
			}
			en := p.Enabled == nil || *p.Enabled
			m, _ := json.Marshal(p.Match)
			c, _ := json.Marshal(p.Channels)
			var undo *change.UndoRecipe
			if p.ID > 0 {
				old, err := a.seoRule(p.ID)
				if err != nil {
					return nil, nil, err
				}
				if _, err := a.db.Exec(`UPDATE seo_rules SET name=?, enabled=?, match=?, channels=?, every_hours=? WHERE id=?`, p.Name, en, string(m), string(c), p.EveryHours, p.ID); err != nil {
					return nil, nil, err
				}
				u, _ := json.Marshal(seoRuleParams{ID: old.ID, Name: old.Name, Enabled: &old.Enabled, Match: old.Match, Channels: old.Channels, EveryHours: old.EveryHours})
				undo = &change.UndoRecipe{Kind: "seo.rule.set", Params: u}
			} else {
				res, err := a.db.Exec(`INSERT INTO seo_rules (name, enabled, match, channels, every_hours, created_at) VALUES (?,?,?,?,?,?)`, p.Name, en, string(m), string(c), p.EveryHours, time.Now().Unix())
				if err != nil {
					return nil, nil, err
				}
				p.ID, _ = res.LastInsertId()
				u, _ := json.Marshal(map[string]int64{"id": p.ID})
				undo = &change.UndoRecipe{Kind: "seo.rule.delete", Params: u}
			}
			a.reloadEdgesFor(env.Ctx) // the IndexNow key file on the sites it covers
			return map[string]int64{"id": p.ID}, undo, nil
		},
	})
	change.Register(change.Kind{
		Name: "seo.rule.delete", Perm: "sites.manage", Scope: "sites:write", Title: "kind.seo.rule.delete", CLI: "berth seo rule rm {{.id}}",
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "integer"}}, Required: []string{"id"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p struct{ ID int64 }
			json.Unmarshal(raw, &p)
			r, err := svc(env).seoRule(p.ID)
			if err != nil {
				return change.Plan{}, err
			}
			return change.Plan{Summary: "plan.seo.rule.delete", SummaryP: map[string]any{"name": r.Name}, Risk: change.RiskLow, Undoable: true,
				Affected: []change.Object{{Type: "seo_rule", ID: strconv.FormatInt(r.ID, 10), Name: r.Name}}}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ ID int64 }
			json.Unmarshal(raw, &p)
			r, err := a.seoRule(p.ID)
			if err != nil {
				return nil, nil, err
			}
			if _, err := a.db.Exec(`DELETE FROM seo_rules WHERE id=?`, p.ID); err != nil {
				return nil, nil, err
			}
			a.reloadEdgesFor(env.Ctx)
			u, _ := json.Marshal(seoRuleParams{Name: r.Name, Enabled: &r.Enabled, Match: r.Match, Channels: r.Channels, EveryHours: r.EveryHours})
			return nil, &change.UndoRecipe{Kind: "seo.rule.set", Params: u}, nil
		},
	})
	change.Register(change.Kind{
		Name: "seo.push", Perm: "sites.manage", Scope: "sites:write", Title: "kind.seo.push", CLI: "berth seo push {{.id}}", Heavy: true, MemMB: 64, // a crawl can take minutes: run as a task, not while holding up other changes
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "integer", Desc: "the rule"}}, Required: []string{"id"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			a := svc(env)
			var p struct{ ID int64 }
			json.Unmarshal(raw, &p)
			r, err := a.seoRule(p.ID)
			if err != nil {
				return change.Plan{}, err
			}
			return change.Plan{Summary: "plan.seo.push", SummaryP: map[string]any{"name": r.Name, "n": len(a.seoSitesOf(r))}, Risk: change.RiskLow,
				Affected: []change.Object{{Type: "seo_rule", ID: strconv.FormatInt(r.ID, 10), Name: r.Name}}}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ ID int64 }
			json.Unmarshal(raw, &p)
			r, err := a.seoRule(p.ID)
			if err != nil {
				return nil, nil, err
			}
			a.runSEORule(env.Ctx, r, env.Log)
			return nil, nil, nil
		},
	})

	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/seo", a.authed("sites.view", func(w http.ResponseWriter, r *http.Request) {
			rules := a.seoRules()
			for i := range rules {
				rules[i].SiteIDs = []int64{}
				for _, hs := range a.seoSitesOf(rules[i]) {
					rules[i].SiteIDs = append(rules[i].SiteIDs, hs.site.ID)
				}
			}
			covered := map[string]bool{}
			for _, r := range rules {
				for _, hs := range a.seoSitesOf(r) {
					covered[hs.host+"/"+strconv.FormatInt(hs.site.ID, 10)] = true
				}
			}
			states := []seoSiteState{}
			if rows, err := a.db.Query(`SELECT host, site_id, domain, source, sitemap_url, urls, llms, checked_at, error FROM seo_sites ORDER BY domain`); err == nil {
				for rows.Next() {
					var st seoSiteState
					rows.Scan(&st.Host, &st.SiteID, &st.Domain, &st.Source, &st.SitemapURL, &st.URLs, &st.LLMs, &st.CheckedAt, &st.Error)
					if !covered[st.Host+"/"+strconv.FormatInt(st.SiteID, 10)] {
						continue
					}
					if st.Error != "" {
						st.Error = seoErrText(a.locale(r), st.Error)
					}
					states = append(states, st)
				}
				rows.Close()
			}
			type logRow struct {
				TS      int64  `json:"ts"`
				Domain  string `json:"domain"`
				Channel string `json:"channel"`
				Count   int    `json:"count"`
				OK      bool   `json:"ok"`
				Detail  string `json:"detail,omitempty"`
			}
			logs := []logRow{}
			if rows, err := a.db.Query(`SELECT ts, domain, channel, count, ok, detail FROM seo_log ORDER BY id DESC LIMIT 100`); err == nil {
				for rows.Next() {
					var l logRow
					rows.Scan(&l.TS, &l.Domain, &l.Channel, &l.Count, &l.OK, &l.Detail)
					if l.Detail != "" {
						l.Detail = seoErrText(a.locale(r), l.Detail)
					}
					logs = append(logs, l)
				}
				rows.Close()
			}
			out := map[string]any{"accounts": a.seoAccounts(), "rules": rules, "sites": states, "log": logs}
			if slices.ContainsFunc(rules, func(r seoRule) bool { return r.Channels.IndexNow }) {
				out["indexnow_key"] = a.indexNowKey()
			}
			writeJSON(w, 200, out)
		}))
	})
}
