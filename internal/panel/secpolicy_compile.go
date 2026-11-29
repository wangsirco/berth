package panel

// Turning the stored rules into something the website entry (Caddy) enforces: load the
// layers, combine them per object, and resolve names ("country:CN", "lan", "trusted") into
// address ranges. Countries come from the agent's location database and are cached here.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wangsirco/berth/internal/clientsig"
	"github.com/wangsirco/berth/internal/panel/caddycfg"
)

// secObject: what the security pages know about one object.
type secObject struct {
	ID          string   `json:"id"` // site:<id> | panel | port:<proto>/<n> | ssh
	Name        string   `json:"name"`
	Type        string   `json:"type"` // site | app | panel | port | ssh
	App         string   `json:"app,omitempty"`
	Tags        []string `json:"tags"`
	Sensitivity string   `json:"sensitivity"` // public | normal | private
	Preset      string   `json:"preset,omitempty"`
	LearnFrom   int64    `json:"learn_from,omitempty"`
}

func (a *App) secRules(host string) []SecRule {
	rows, err := a.db.Query(`SELECT id, host, scope, target, kind, spec, note, origin FROM sec_rules WHERE host=? ORDER BY id`, host)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []SecRule
	for rows.Next() {
		var r SecRule
		var spec string
		rows.Scan(&r.ID, &r.Host, &r.Scope, &r.Target, &r.Kind, &spec, &r.Note, &r.Origin)
		json.Unmarshal([]byte(spec), &r.Spec)
		out = append(out, r)
	}
	return out
}

func (a *App) secExceptions(host string) []secExc {
	rows, err := a.db.Query(`SELECT id, scope, target, rule_id, note FROM sec_exceptions WHERE host=? ORDER BY id`, host)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []secExc
	for rows.Next() {
		var e secExc
		rows.Scan(&e.ID, &e.Scope, &e.Target, &e.RuleID, &e.Note)
		out = append(out, e)
	}
	return out
}

// secMeta: tags, sensitivity and preset of the objects that have any.
func (a *App) secMeta(host string) map[string]secObject {
	out := map[string]secObject{}
	rows, err := a.db.Query(`SELECT object, tags, sensitivity, preset, learn_from FROM sec_objects WHERE host=?`, host)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var o secObject
		var tags string
		rows.Scan(&o.ID, &tags, &o.Sensitivity, &o.Preset, &o.LearnFrom)
		json.Unmarshal([]byte(tags), &o.Tags)
		out[o.ID] = o
	}
	return out
}

// secObjects lists everything on the host that can be protected.
func (a *App) secObjects(host string) []secObject {
	meta := a.secMeta(host)
	apps := map[int64]string{}
	for _, n := range a.nativeAppsSites(host) {
		apps[n.site] = n.id
	}
	var out []secObject
	add := func(o secObject) {
		if m, ok := meta[o.ID]; ok {
			o.Tags, o.Sensitivity, o.Preset, o.LearnFrom = m.Tags, m.Sensitivity, m.Preset, m.LearnFrom
		}
		if o.Tags == nil {
			o.Tags = []string{}
		}
		if o.Sensitivity == "" {
			o.Sensitivity = "normal"
		}
		out = append(out, o)
	}
	if host == "local" {
		add(secObject{ID: "panel", Name: "Berth", Type: "panel"})
	}
	sites, _ := a.sites(host)
	for _, s := range sites {
		o := secObject{ID: "site:" + strconv.FormatInt(s.ID, 10), Name: siteLabel(s), Type: "site"}
		if id := apps[s.ID]; id != "" {
			o.Type, o.App = "app", id
		}
		add(o)
	}
	return out
}

func siteLabel(s Site) string {
	if s.Options.Note != "" {
		return s.Options.Note
	}
	if len(s.Domains) > 0 {
		return s.Domains[0]
	}
	return "#" + strconv.FormatInt(s.ID, 10)
}

// trustedList: the machine's trusted addresses (never banned automatically).
func (a *App) trustedList() []string { return splitList(a.setting("security.bf_whitelist")) }

func (a *App) secResolver() srcResolver {
	return srcResolver{trusted: parseNets(a.trustedList()), country: a.cachedCountry}
}

// ---- countries → address ranges ----

type geoCacheEntry struct {
	at   time.Time
	nets []string
}

var countryNetCache = struct {
	sync.Mutex
	m map[string]geoCacheEntry
}{m: map[string]geoCacheEntry{}}

// countryNets asks the agent for the networks of these countries (cached for a day).
func (a *App) countryNets(ctx context.Context, host string, codes []string) (map[string][]string, error) {
	out := map[string][]string{}
	var need []string
	countryNetCache.Lock()
	for _, c := range codes {
		if e, ok := countryNetCache.m[host+"|"+c]; ok && time.Since(e.at) < 24*time.Hour {
			out[c] = e.nets
		} else {
			need = append(need, c)
		}
	}
	countryNetCache.Unlock()
	if len(need) == 0 {
		return out, nil
	}
	got := map[string][]string{}
	c, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if err := a.call(c, host, "POST", "/v1/geo/nets", need, &got); err != nil {
		return out, err
	}
	countryNetCache.Lock()
	for k, v := range got {
		countryNetCache.m[host+"|"+k] = geoCacheEntry{at: time.Now(), nets: v}
		out[k] = v
	}
	countryNetCache.Unlock()
	return out, nil
}

// resolveItems turns list items into address ranges.
func (a *App) resolveItems(items []string, countries map[string][]string) []string {
	var out []string
	for _, it := range items {
		switch {
		case it == "lan":
			for _, n := range privateNets {
				out = append(out, n.String())
			}
		case it == "trusted":
			for _, n := range parseNets(a.trustedList()) {
				out = append(out, n.String())
			}
		case strings.HasPrefix(it, "country:"):
			out = append(out, countries[strings.ToUpper(it[8:])]...)
		case it == "cloud":
			out = append(out, cloudNets()...)
		default:
			for _, n := range parseNets([]string{it}) {
				out = append(out, n.String())
			}
		}
	}
	return out
}

func countryCodes(eff Effective) []string {
	var codes []string
	add := func(l []string) {
		for _, it := range l {
			if strings.HasPrefix(it, "country:") {
				codes = union(codes, []string{strings.ToUpper(it[8:])})
			}
		}
	}
	add(eff.Deny)
	for _, s := range eff.Allow {
		add(s.Items)
	}
	for _, p := range eff.Paths {
		add(p.Allow)
	}
	return codes
}

// compilePolicy makes the Caddy form of one object's combined rules (nil when nothing applies).
func (a *App) compilePolicy(eff Effective, countries map[string][]string) *caddycfg.Policy {
	if len(eff.Allow) == 0 && len(eff.Deny) == 0 && eff.Clients == nil && len(eff.DenyKinds) == 0 && len(eff.Paths) == 0 &&
		eff.Rate == nil && eff.WAF == nil && len(eff.Custom) == 0 {
		return nil
	}
	p := &caddycfg.Policy{Deny: a.resolveItems(eff.Deny, countries), Rate: eff.Rate, WAF: eff.WAF}
	for _, s := range eff.Allow {
		r := a.resolveItems(s.Items, countries)
		if r == nil {
			r = []string{}
		}
		p.Allow = append(p.Allow, r)
	}
	for _, pa := range eff.Paths {
		p.Paths = append(p.Paths, caddycfg.PathAllow{Path: pa.Path, Allow: a.resolveItems(pa.Allow, countries)})
	}
	if eff.Clients != nil {
		p.Clients = []caddycfg.ClientMatch{}
		for _, c := range eff.Clients {
			switch c {
			case "browser":
				p.Clients = append(p.Clients, caddycfg.ClientMatch{Browser: true, NotUA: clientsig.BotPattern()})
			case "bitwarden":
				p.Clients = append(p.Clients, caddycfg.ClientMatch{Header: "Bitwarden-Client-Name", Pattern: clientsig.BitwardenPattern(eff.BWNames)})
			default:
				if sig, ok := clientsig.Get(c); ok {
					for _, h := range sig.Headers {
						p.Clients = append(p.Clients, caddycfg.ClientMatch{Header: h, Pattern: sig.Pattern.String()})
					}
				}
			}
		}
	}
	var kinds []string
	for _, k := range eff.DenyKinds {
		if pat := clientsig.KindPattern(k); pat != "" {
			kinds = append(kinds, strings.TrimPrefix(pat, "(?i)"))
		}
	}
	if len(kinds) > 0 {
		p.DenyUA = "(?i)" + strings.Join(kinds, "|")
	}
	if len(eff.Custom) > 0 {
		if p.WAF == nil {
			p.WAF = &caddycfg.WAF{Mode: "detect"} // custom rules need the WAF; the rule set itself only records
		}
		p.WAFExtra = wafCustomDirectives(eff.Custom)
	}
	return p
}

var headerNameRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// wafCustomDirectives turns form-built rules into Coraza rules (ids 20000 and up).
func wafCustomDirectives(l []WAFCustom) []string {
	var out []string
	for i, c := range l {
		vars := ""
		switch {
		case c.Field == "path":
			vars = "REQUEST_FILENAME"
		case c.Field == "query":
			vars = "ARGS_GET"
		case c.Field == "method":
			vars = "REQUEST_METHOD"
		case c.Field == "body":
			vars = "REQUEST_BODY"
		case strings.HasPrefix(c.Field, "header:") && headerNameRe.MatchString(c.Field[7:]):
			vars = "REQUEST_HEADERS:" + c.Field[7:]
		default:
			continue
		}
		op := ""
		v := strings.ReplaceAll(strings.ReplaceAll(c.Value, `\`, `\\`), `"`, `\"`)
		switch c.Op {
		case "contains":
			op = "@contains " + v
		case "equals":
			op = "@streq " + v
		case "prefix":
			op = "@beginsWith " + v
		case "regex":
			if _, err := regexp.Compile(c.Value); err != nil {
				continue
			}
			op = "@rx " + v
		default:
			continue
		}
		action := "deny,status:403"
		if c.Action == "log" {
			action = "pass"
		}
		out = append(out, fmt.Sprintf(`SecRule %s "%s" "id:%d,phase:2,%s,log,msg:'berth-custom-%d'"`, vars, op, 20000+i, action, i+1))
	}
	return out
}

// applyPolicies fills in each site's combined security rules before rendering.
func (a *App) applyPolicies(ctx context.Context, host string, sites []Site) {
	rules := a.secRules(host)
	if len(rules) == 0 {
		return
	}
	exc := a.secExceptions(host)
	meta := a.secMeta(host)
	effs := make([]Effective, len(sites))
	var codes []string
	for i, s := range sites {
		id := "site:" + strconv.FormatInt(s.ID, 10)
		effs[i] = mergeEffective(rules, exc, id, meta[id].Tags)
		codes = union(codes, countryCodes(effs[i]))
	}
	countries, err := a.countryNets(ctx, host, codes)
	if err != nil && len(codes) > 0 {
		// without the location database a country rule cannot be applied: keep the
		// strict side for allow lists (nobody from outside matches) and say so in the log
		log.Printf("security rules on %s: countries unavailable: %v", host, err)
	}
	for i := range sites {
		sites[i].Options.Policy = a.compilePolicy(effs[i], countries)
	}
}

type secAppSite struct {
	id   string
	site int64
}

// nativeAppsSites: which site opens which store app (the site forwards to the app's port).
func (a *App) nativeAppsSites(host string) []secAppSite {
	var out []secAppSite
	rows := a.nappRows(host)
	if len(rows) == 0 {
		return nil
	}
	sites, _ := a.sites(host)
	for _, r := range rows {
		for _, s := range sites {
			for _, u := range s.Target.Upstreams {
				if u == "127.0.0.1:"+strconv.Itoa(r.Port) || u == "localhost:"+strconv.Itoa(r.Port) {
					out = append(out, secAppSite{id: r.ID, site: s.ID})
				}
			}
		}
	}
	return out
}

// cloudNets: well-known cloud and hosting networks (filled from the network-operator
// database by secfeeds.go; empty until it is loaded).
func cloudNets() []string {
	cloudCache.Lock()
	defer cloudCache.Unlock()
	return cloudCache.nets
}

var cloudCache struct {
	sync.Mutex
	nets []string
}
