package panel

// Security rules in three layers: the whole machine, a tag (a group of objects the person
// names), and one object (a site, an app behind its site, the panel, a port). A request has
// to pass every layer that applies; a lower layer can only make things stricter. To loosen a
// rule for one object, the person adds an exception that names that rule — so nothing is
// relaxed by accident, and the machine-wide page can list every exception.
//
// Number-like settings (rate limit, WAF strictness, ban thresholds) work differently: the
// nearest layer that sets one wins, and we flag it when it is looser than the layer above.

import (
	"encoding/json"
	"net"
	"sort"
	"strings"

	"github.com/wangsirco/berth/internal/panel/caddycfg"
)

const (
	scopeMachine = "machine"
	scopeTag     = "tag"
	scopeObject  = "object"
)

// SecRule is one rule as stored.
type SecRule struct {
	ID     int64   `json:"id"`
	Host   string  `json:"host"`
	Scope  string  `json:"scope"`  // machine | tag | object
	Target string  `json:"target"` // "" for the machine, the tag name, or the object id
	Kind   string  `json:"kind"`   // source | client | path | rate | waf | ban
	Spec   SecSpec `json:"spec"`
	Note   string  `json:"note,omitempty"`
	Origin string  `json:"origin,omitempty"` // the preset it came from, or "auto_attack" while an attack lasts
}

// SecSpec holds the settings of a rule; which fields matter depends on the kind.
type SecSpec struct {
	// source: who may come in. Items are an address or network, "country:XX", "lan",
	// "trusted" (the machine's trusted list) or "cloud" (cloud and hosting networks).
	Allow []string `json:"allow,omitempty"`
	Deny  []string `json:"deny,omitempty"`
	// client: only these clients ("bitwarden", "jellyfin", "browser"); for Bitwarden, which
	// of its apps. DenyKinds refuses kinds of programs (scanner, tool, ai, …).
	Clients   []string `json:"clients,omitempty"`
	BWNames   []string `json:"bw_names,omitempty"`
	DenyKinds []string `json:"deny_kinds,omitempty"`
	// path: requests under Path may only come from Allow (e.g. /admin only from the LAN)
	Path string `json:"path,omitempty"`
	// rate
	Requests int `json:"requests,omitempty"`
	Window   int `json:"window,omitempty"`
	// waf
	WAFMode      string      `json:"waf_mode,omitempty"` // detect | block
	Paranoia     int         `json:"paranoia,omitempty"`
	ExcludeRules []int       `json:"exclude_rules,omitempty"`
	ExcludePaths []string    `json:"exclude_paths,omitempty"`
	Custom       []WAFCustom `json:"custom,omitempty"`
	// ban: automatic bans for this object
	BanScore int `json:"ban_score,omitempty"` // ban at this score (default 70)
}

// WAFCustom is a rule built from a form: if <field> <op> <value> then <action>.
type WAFCustom struct {
	Field  string `json:"field"` // path | query | header:<name> | method | body
	Op     string `json:"op"`    // contains | equals | prefix | regex
	Value  string `json:"value"`
	Action string `json:"action"` // block | log
	Note   string `json:"note,omitempty"`
}

// secExc: an exception — rule RuleID does not apply to Target.
type secExc struct {
	ID     int64  `json:"id"`
	Scope  string `json:"scope"`
	Target string `json:"target"`
	RuleID int64  `json:"rule_id"`
	Note   string `json:"note,omitempty"`
}

// AllowSet: the allow list one rule sets; a request must match every set.
type AllowSet struct {
	RuleID int64    `json:"rule_id"`
	Scope  string   `json:"scope"`
	Items  []string `json:"items"`
}

type PathReq struct {
	RuleID int64    `json:"rule_id"`
	Path   string   `json:"path"`
	Allow  []string `json:"allow"`
}

// Effective is what actually applies to one object once the layers are combined.
type Effective struct {
	Allow     []AllowSet          `json:"allow,omitempty"`
	Deny      []string            `json:"deny,omitempty"`
	Clients   []string            `json:"clients,omitempty"` // nil: any client
	BWNames   []string            `json:"bw_names,omitempty"`
	DenyKinds []string            `json:"deny_kinds,omitempty"`
	Paths     []PathReq           `json:"paths,omitempty"`
	Rate      *caddycfg.RateLimit `json:"rate,omitempty"`
	WAF       *caddycfg.WAF       `json:"waf,omitempty"`
	Custom    []WAFCustom         `json:"custom,omitempty"`
	BanScore  int                 `json:"ban_score,omitempty"`
	Applied   []int64             `json:"applied"`            // rules that apply
	Exempted  []int64             `json:"exempted,omitempty"` // rules switched off here by an exception
	Looser    []string            `json:"looser,omitempty"`   // kinds set looser here than above
}

func scopeRank(s string) int {
	switch s {
	case scopeMachine:
		return 0
	case scopeTag:
		return 1
	}
	return 2
}

// appliesTo: does this rule reach the object (with these tags)?
func (r SecRule) appliesTo(object string, tags []string) bool {
	switch r.Scope {
	case scopeMachine:
		return true
	case scopeTag:
		return contains(tags, r.Target)
	}
	return r.Target == object
}

// mergeEffective combines every layer for one object.
func mergeEffective(rules []SecRule, exc []secExc, object string, tags []string) Effective {
	exempt := map[int64]bool{}
	for _, e := range exc {
		if (e.Scope == scopeObject && e.Target == object) || (e.Scope == scopeTag && contains(tags, e.Target)) {
			exempt[e.RuleID] = true
		}
	}
	var rs []SecRule
	var eff Effective
	for _, r := range rules {
		if !r.appliesTo(object, tags) {
			continue
		}
		if exempt[r.ID] && r.Scope != scopeObject {
			eff.Exempted = append(eff.Exempted, r.ID)
			continue
		}
		rs = append(rs, r)
	}
	// broadest first, so "nearest wins" is simply "last one wins"
	sort.SliceStable(rs, func(i, j int) bool { return scopeRank(rs[i].Scope) < scopeRank(rs[j].Scope) })
	var rateBy, wafBy, banBy string
	for _, r := range rs {
		eff.Applied = append(eff.Applied, r.ID)
		s := r.Spec
		switch r.Kind {
		case "source":
			if len(s.Allow) > 0 {
				eff.Allow = append(eff.Allow, AllowSet{RuleID: r.ID, Scope: r.Scope, Items: s.Allow})
			}
			eff.Deny = union(eff.Deny, s.Deny)
		case "client":
			if len(s.Clients) > 0 {
				if eff.Clients == nil {
					eff.Clients = append([]string{}, s.Clients...)
				} else {
					eff.Clients = intersect(eff.Clients, s.Clients)
				}
			}
			if len(s.BWNames) > 0 {
				if eff.BWNames == nil {
					eff.BWNames = append([]string{}, s.BWNames...)
				} else {
					eff.BWNames = intersect(eff.BWNames, s.BWNames)
				}
			}
			eff.DenyKinds = union(eff.DenyKinds, s.DenyKinds)
		case "path":
			if s.Path != "" {
				eff.Paths = append(eff.Paths, PathReq{RuleID: r.ID, Path: s.Path, Allow: s.Allow})
			}
		case "rate":
			if s.Requests > 0 && s.Window > 0 {
				next := &caddycfg.RateLimit{Requests: s.Requests, Window: s.Window}
				if eff.Rate != nil && rateBy != r.Scope && perSecond(next) > perSecond(eff.Rate) {
					eff.Looser = union(eff.Looser, []string{"rate"})
				}
				// two tags on the same layer: the stricter one
				if eff.Rate == nil || rateBy != r.Scope || perSecond(next) < perSecond(eff.Rate) {
					eff.Rate = next
				}
				rateBy = r.Scope
			}
		case "waf":
			next := &caddycfg.WAF{Mode: s.WAFMode, Paranoia: s.Paranoia, ExcludeRules: s.ExcludeRules, ExcludePaths: s.ExcludePaths}
			if next.Mode == "" {
				next.Mode = "block"
			}
			if eff.WAF != nil && wafBy != r.Scope && wafLooser(next, eff.WAF) {
				eff.Looser = union(eff.Looser, []string{"waf"})
			}
			if eff.WAF == nil || wafBy != r.Scope || wafLooser(eff.WAF, next) {
				eff.WAF = next
			}
			wafBy = r.Scope
			eff.Custom = append(eff.Custom, s.Custom...)
		case "ban":
			if s.BanScore > 0 {
				if eff.BanScore != 0 && banBy != r.Scope && s.BanScore > eff.BanScore {
					eff.Looser = union(eff.Looser, []string{"ban"})
				}
				if eff.BanScore == 0 || banBy != r.Scope || s.BanScore < eff.BanScore {
					eff.BanScore = s.BanScore
				}
				banBy = r.Scope
			}
		}
	}
	return eff
}

func perSecond(r *caddycfg.RateLimit) float64 { return float64(r.Requests) / float64(max(r.Window, 1)) }

// wafLooser: a protects less than b
func wafLooser(a, b *caddycfg.WAF) bool {
	if (a.Mode == "detect") != (b.Mode == "detect") {
		return a.Mode == "detect"
	}
	return max(a.Paranoia, 1) < max(b.Paranoia, 1) || len(a.ExcludeRules) > len(b.ExcludeRules)
}

func union(a, b []string) []string {
	for _, x := range b {
		if !contains(a, x) {
			a = append(a, x)
		}
	}
	return a
}

func intersect(a, b []string) []string {
	out := []string{}
	for _, x := range a {
		if contains(b, x) {
			out = append(out, x)
		}
	}
	return out
}

// ---- judging one request against the combined rules ----

// secReq is what we know about a request (from the access log, or a live one).
type secReq struct {
	IP      net.IP
	Country string // two letters, "LAN" for private addresses
	Client  string // clientsig id, "" when not recognised
	Kind    string // "" a person in a browser, else a program kind
	Path    string
	Cloud   bool // from a cloud or hosting network
}

// srcResolver turns list items into something testable.
type srcResolver struct {
	trusted []*net.IPNet
	country func(net.IP) string // where an address is (optional; lets the checks be sure about networks vs countries)
}

var privateNets = parseNets([]string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "fc00::/7", "fe80::/10", "::1/128"})

func parseNets(l []string) []*net.IPNet {
	var out []*net.IPNet
	for _, s := range l {
		if !strings.Contains(s, "/") {
			if ip := net.ParseIP(s); ip != nil {
				if ip.To4() != nil {
					s += "/32"
				} else {
					s += "/128"
				}
			}
		}
		if _, n, err := net.ParseCIDR(s); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func inNets(ip net.IP, l []*net.IPNet) bool {
	for _, n := range l {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// matches: does the request's source fit this list item?
func (rv srcResolver) matches(item string, q secReq) bool {
	switch {
	case item == "lan":
		return q.IP != nil && inNets(q.IP, privateNets)
	case item == "trusted":
		return q.IP != nil && inNets(q.IP, rv.trusted)
	case item == "cloud":
		return q.Cloud
	case strings.HasPrefix(item, "country:"):
		return strings.EqualFold(q.Country, item[8:])
	}
	return q.IP != nil && inNets(q.IP, parseNets([]string{item}))
}

func (rv srcResolver) any(items []string, q secReq) bool {
	for _, it := range items {
		if rv.matches(it, q) {
			return true
		}
	}
	return false
}

// allowed says whether the combined rules let the request in, and if not, which rule stops it.
func (e Effective) allowed(rv srcResolver, q secReq) (bool, int64, string) {
	if rv.any(e.Deny, q) {
		return false, 0, "deny"
	}
	for _, s := range e.Allow {
		if !rv.any(s.Items, q) {
			return false, s.RuleID, "source"
		}
	}
	if contains(e.DenyKinds, q.Kind) && q.Kind != "" {
		return false, 0, "kind"
	}
	if e.Clients != nil {
		ok := contains(e.Clients, q.Client) || (q.Client == "" && q.Kind == "" && contains(e.Clients, "browser"))
		if !ok {
			return false, 0, "client"
		}
	}
	for _, p := range e.Paths {
		if strings.HasPrefix(q.Path, p.Path) && !rv.any(p.Allow, q) {
			return false, p.RuleID, "path"
		}
	}
	return true, 0, ""
}

// ---- checks before saving ----

// SecProblem is something wrong with a set of rules, shown where the person edits them.
type SecProblem struct {
	Code   string `json:"code"` // nobody | duplicate | self_locked | dead_exception | client_none
	RuleID int64  `json:"rule_id,omitempty"`
	Other  int64  `json:"other,omitempty"` // the rule it repeats
	Object string `json:"object,omitempty"`
}

// overlap: could some address match both items? Unknown combinations count as yes, so
// we only report "nobody can get in" when it is certain.
func overlap(a, b string, rv srcResolver) bool {
	kind := func(s string) string {
		switch {
		case s == "lan", s == "trusted", s == "cloud":
			return s
		case strings.HasPrefix(s, "country:"):
			return "country"
		}
		return "net"
	}
	ka, kb := kind(a), kind(b)
	if ka > kb {
		a, b, ka, kb = b, a, kb, ka
	}
	switch {
	case ka == "country" && kb == "country":
		return strings.EqualFold(a, b)
	case ka == "country" && kb == "lan":
		return strings.EqualFold(a, "country:LAN")
	case ka == "country" && kb == "net" && rv.country != nil:
		n := parseNets([]string{b})
		if len(n) != 1 {
			return true
		}
		if ones, bits := n[0].Mask.Size(); bits-ones > 16 {
			return true // too wide to tell from one address
		}
		if inNets(n[0].IP, privateNets) {
			return strings.EqualFold(a, "country:LAN")
		}
		return strings.EqualFold(a, "country:"+rv.country(n[0].IP)) // a network with no country never matches one
	case ka == "lan" && kb == "net":
		n := parseNets([]string{b})
		return len(n) == 1 && (inNets(n[0].IP, privateNets) || n[0].Contains(net.ParseIP("10.0.0.1")))
	case ka == "net" && kb == "net":
		x, y := parseNets([]string{a}), parseNets([]string{b})
		return len(x) == 1 && len(y) == 1 && (x[0].Contains(y[0].IP) || y[0].Contains(x[0].IP))
	case ka == "lan" && kb == "trusted", ka == "net" && kb == "trusted":
		for _, n := range rv.trusted {
			if overlap(n.String(), b2(ka, a, b), rv) {
				return true
			}
		}
		return false
	}
	return true
}

func b2(ka, a, b string) string {
	if ka == "lan" || ka == "net" {
		return a
	}
	return b
}

// checkRules looks for rule sets nobody can get through, repeated rules and dead
// exceptions. Self-lockout is checked separately (it needs the person's address).
func checkRules(rules []SecRule, exc []secExc, objects map[string][]string, rv srcResolver) []SecProblem {
	var out []SecProblem
	ids := map[int64]SecRule{}
	for _, r := range rules {
		ids[r.ID] = r
	}
	for _, e := range exc {
		if _, ok := ids[e.RuleID]; !ok {
			out = append(out, SecProblem{Code: "dead_exception", RuleID: e.ID})
		}
	}
	// repeats: the same kind and settings already set on a broader layer that reaches it
	for _, r := range rules {
		for _, o := range rules {
			if o.ID == r.ID || o.Kind != r.Kind || scopeRank(o.Scope) >= scopeRank(r.Scope) {
				continue
			}
			if !sameSpec(o.Spec, r.Spec) {
				continue
			}
			covered := o.Scope == scopeMachine
			if o.Scope == scopeTag && r.Scope == scopeObject {
				covered = contains(objects[r.Target], o.Target)
			}
			if covered {
				out = append(out, SecProblem{Code: "duplicate", RuleID: r.ID, Other: o.ID})
			}
		}
	}
	// per object: the allow lists must have something in common
	names := make([]string, 0, len(objects))
	for o := range objects {
		names = append(names, o)
	}
	sort.Strings(names)
	for _, obj := range names {
		eff := mergeEffective(rules, exc, obj, objects[obj])
		if r := emptyAllow(eff.Allow, rv); r != 0 {
			out = append(out, SecProblem{Code: "nobody", RuleID: r, Object: obj})
		}
		if eff.Clients != nil && len(eff.Clients) == 0 {
			out = append(out, SecProblem{Code: "client_none", Object: obj})
		}
	}
	return out
}

// emptyAllow returns the rule whose allow list shares nothing with the ones before it.
func emptyAllow(sets []AllowSet, rv srcResolver) int64 {
	for i := 1; i < len(sets); i++ {
		for j := 0; j < i; j++ {
			ok := false
			for _, a := range sets[i].Items {
				for _, b := range sets[j].Items {
					if overlap(a, b, rv) {
						ok = true
					}
				}
			}
			if !ok {
				return sets[i].RuleID
			}
		}
	}
	return 0
}

func sameSpec(a, b SecSpec) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// SecPreview: what the rules would have done to the last days of real visits.
type SecPreview struct {
	Sources int      `json:"sources"` // distinct addresses seen
	Blocked int      `json:"blocked"` // of those, how many would be refused
	Humans  int      `json:"humans"`  // blocked ones that look like people in a browser
	Self    int      `json:"self"`    // blocked ones an administrator signed in from
	Sample  []string `json:"sample,omitempty"`
}

func previewRules(eff Effective, rv srcResolver, hits []secReq, admins []string) SecPreview {
	var p SecPreview
	seen := map[string]bool{}
	for _, h := range hits {
		k := h.IP.String()
		if seen[k] {
			continue
		}
		seen[k] = true
		p.Sources++
		if ok, _, _ := eff.allowed(rv, h); ok {
			continue
		}
		p.Blocked++
		if h.Kind == "" {
			p.Humans++
		}
		if contains(admins, k) {
			p.Self++
		}
		if len(p.Sample) < 10 {
			p.Sample = append(p.Sample, k)
		}
	}
	return p
}
