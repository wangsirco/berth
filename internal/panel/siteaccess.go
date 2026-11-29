package panel

// How a site is reached from outside ("接入方式"), in one place: what each of its names
// points at now, what this server can offer (DDNS names, public addresses, a Cloudflare
// Tunnel, a paired Wharf router), which way fits best, and one change, site.access.set,
// that moves a site from one way to another — DNS records, tunnel route, router port and
// the site's own options together, with one preview and one undo.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
	"github.com/wangsirco/berth/internal/panel/caddycfg"
	"github.com/wangsirco/berth/internal/panel/dns"
)

type accessMode string

const (
	accTunnel  accessMode = "tunnel"     // CNAME to this host's Cloudflare Tunnel; no open ports
	accDDNS    accessMode = "cname_ddns" // CNAME to a DDNS name that follows the address
	accA       accessMode = "a_record"   // A record to a public address
	accLAN     accessMode = "lan"        // a local name (.lan …): only inside
	accNone    accessMode = "none"       // no record yet
	accOther   accessMode = "elsewhere"  // points somewhere that is not this server
	accMixed   accessMode = "mixed"      // the names disagree
	accUnknown accessMode = "unknown"    // could not be looked up
)

type ddnsName struct {
	Name string `json:"name"`
	By   string `json:"by"` // berth | wharf
	IP   string `json:"ip,omitempty"`
}

type pubIP struct {
	IP  string `json:"ip"`
	Via string `json:"via"` // an interface name, "wharf" (the router's WAN) or "auto"
}

type accessOpts struct {
	DDNS      []ddnsName `json:"ddns"`
	IPs       []pubIP    `json:"ips"`
	Tunnel    bool       `json:"tunnel"`
	CFAccount bool       `json:"cf_account"`
	ZoneCF    bool       `json:"zone_cf"`   // the main name's zone is in a Cloudflare account here
	ZoneAcct  bool       `json:"zone_acct"` // the main name's zone is in some DNS account here
	Wharf     bool       `json:"wharf"`
	LANIP     string     `json:"lan_ip,omitempty"` // where a router forwards to
	Recommend accessMode `json:"recommend"`
}

type nameAccess struct {
	Name     string       `json:"name"`
	Mode     accessMode   `json:"mode"`
	Proxied  bool         `json:"proxied"`
	Target   string       `json:"target,omitempty"`
	Account  string       `json:"account,omitempty"`
	ZoneID   string       `json:"zone_id,omitempty"`
	Provider string       `json:"provider,omitempty"`
	Records  []dns.Record `json:"records"`
	// LANDNS: for a local name, whether the paired router answers it ("ok", "missing");
	// empty when there is no router to ask
	LANDNS string `json:"lan_dns,omitempty"`
}

type siteAccess struct {
	Mode      accessMode   `json:"mode"`
	Proxied   bool         `json:"proxied"`
	Target    string       `json:"target,omitempty"`
	Names     []nameAccess `json:"names"`
	Published string       `json:"published,omitempty"` // forward | sni: the router sends the site's traffic here
	RealIP    bool         `json:"real_ip"`
	TLS       string       `json:"tls,omitempty"`
	Options   accessOpts   `json:"options"`
}

var localSuffixes = []string{".lan", ".local", ".home.arpa", ".internal", ".test", ".localhost"}

func isLocalName(n string) bool {
	n = strings.ToLower(strings.TrimSuffix(n, "."))
	for _, s := range localSuffixes {
		if strings.HasSuffix(n, s) {
			return true
		}
	}
	return false
}

// accessOptions: what this server can offer for these names.
func (a *App) accessOptions(ctx context.Context, host string, names []string, looked []nameLookup) accessOpts {
	o := accessOpts{DDNS: []ddnsName{}, IPs: []pubIP{}}
	var wg sync.WaitGroup
	var mu sync.Mutex
	wg.Add(3)
	go func() { // DDNS names Berth keeps
		defer wg.Done()
		list, _ := a.ddnsList()
		for _, d := range list {
			if d.Host == host && d.Enabled && d.LastError == "" {
				mu.Lock()
				o.DDNS = append(o.DDNS, ddnsName{Name: d.Name, By: "berth", IP: d.LastIP})
				mu.Unlock()
			}
		}
	}()
	go func() { // and the ones the paired router keeps, with its WAN address
		defer wg.Done()
		c, _, err := a.wharfClient("ddns")
		if err != nil {
			return
		}
		c2, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		list, err := c.DDNS(c2)
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, d := range list {
			if d.Status == "disabled" {
				continue
			}
			o.DDNS = append(o.DDNS, ddnsName{Name: d.Domain, By: "wharf", IP: d.IP})
			if d.IP != "" && !slices.ContainsFunc(o.IPs, func(x pubIP) bool { return x.IP == d.IP }) {
				o.IPs = append(o.IPs, pubIP{IP: d.IP, Via: "wharf"})
			}
		}
	}()
	go func() { // each network card's own way out
		defer wg.Done()
		var ips []struct {
			Iface string `json:"iface"`
			IP    string `json:"ip"`
		}
		c2, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if a.call(c2, host, "GET", "/v1/net/public-ips", nil, &ips) != nil || len(ips) == 0 {
			if ip, err := a.publicIP(c2, host, "A"); err == nil && ip != "" {
				ips = append(ips, struct {
					Iface string `json:"iface"`
					IP    string `json:"ip"`
				}{"", ip})
			}
		}
		mu.Lock()
		defer mu.Unlock()
		for _, x := range ips {
			if i := slices.IndexFunc(o.IPs, func(y pubIP) bool { return y.IP == x.IP }); i >= 0 {
				if x.Iface != "" {
					o.IPs[i].Via = x.Iface // the card it leaves through says more than "wharf"
				}
				continue
			}
			o.IPs = append(o.IPs, pubIP{IP: x.IP, Via: firstNonEmpty(x.Iface, "auto")})
		}
	}()
	wg.Wait()
	// the DDNS names under the same registered domain first: shop.example.com → ip.example.com
	if len(names) > 0 {
		root := registrable(names[0])
		slices.SortStableFunc(o.DDNS, func(x, y ddnsName) int {
			return b2i(registrable(y.Name) == root) - b2i(registrable(x.Name) == root)
		})
	}
	_, _, o.Tunnel = a.tunnelOf(host)
	ins, _ := a.integrations()
	for _, in := range ins {
		if in.Kind == "cloudflare" {
			o.CFAccount = true
		}
	}
	if len(looked) > 0 {
		o.ZoneAcct = looked[0].Account != ""
		o.ZoneCF = looked[0].Provider == "cloudflare"
	}
	if _, l, err := a.wharfClient("forwards"); err == nil {
		o.Wharf = true
		if len(l.TargetIPs) > 0 {
			o.LANIP = l.TargetIPs[0]
		}
	}
	o.Recommend = recommendAccess(names, o)
	return o
}

// recommendAccess: local names stay inside; a Cloudflare zone goes through the tunnel (no
// ports to open); a DDNS name follows a changing address; else an A record.
func recommendAccess(names []string, o accessOpts) accessMode {
	switch {
	case len(names) > 0 && isLocalName(names[0]):
		return accLAN
	case o.ZoneCF && (o.Tunnel || o.CFAccount):
		return accTunnel
	case len(o.DDNS) > 0:
		return accDDNS
	default:
		return accA
	}
}

// classifyName: what one name's records amount to.
func classifyName(x nameLookup, o accessOpts, tunnelID string) nameAccess {
	n := nameAccess{Name: x.Name, Account: x.Account, ZoneID: x.ZoneID, Provider: x.Provider, Records: x.Records, Mode: accNone}
	if isLocalName(x.Name) {
		n.Mode = accLAN
		return n
	}
	if x.Points == "unknown" {
		n.Mode = accUnknown
		return n
	}
	for _, r := range x.Records {
		switch {
		case r.Type == "CNAME" && tunnelID != "" && strings.EqualFold(strings.TrimSuffix(r.Content, "."), dns.TunnelTarget(tunnelID)):
			n.Mode, n.Proxied, n.Target = accTunnel, true, ""
			return n
		case r.Type == "CNAME" && slices.ContainsFunc(o.DDNS, func(d ddnsName) bool { return strings.EqualFold(d.Name, strings.TrimSuffix(r.Content, ".")) }):
			n.Mode, n.Proxied, n.Target = accDDNS, r.Proxied, strings.TrimSuffix(r.Content, ".")
			return n
		case (r.Type == "A" || r.Type == "AAAA") && (x.Points == "here" || slices.ContainsFunc(o.IPs, func(p pubIP) bool { return p.IP == r.Content })):
			n.Mode, n.Proxied, n.Target = accA, r.Proxied, r.Content
			return n
		}
	}
	if len(x.Records) > 0 {
		n.Mode = accOther
	}
	return n
}

// siteAccessOf looks it all up for a site (or for names not yet a site).
func (a *App) siteAccessOf(ctx context.Context, host string, names []string, s *Site) siteAccess {
	looked := a.lookupNames(ctx, host, names)
	o := a.accessOptions(ctx, host, names, looked)
	tunnelID := ""
	if t, _, ok := a.tunnelOf(host); ok {
		tunnelID = t.TunnelID
	}
	out := siteAccess{Options: o, Names: []nameAccess{}}
	lan, _, routerDNS := a.lanNamesAt(ctx)
	for _, x := range looked {
		n := classifyName(x, o, tunnelID)
		if n.Mode == accLAN && routerDNS {
			n.LANDNS = "missing"
			if ip := lan[strings.ToLower(n.Name)]; ip != "" {
				n.LANDNS, n.Target = "ok", ip
			}
		}
		out.Names = append(out.Names, n)
	}
	out.Mode = accNone
	for i, n := range out.Names {
		switch {
		case i == 0:
			out.Mode, out.Proxied, out.Target = n.Mode, n.Proxied, n.Target
		case n.Mode != out.Mode || n.Proxied != out.Proxied:
			out.Mode = accMixed
		}
	}
	if s != nil {
		out.RealIP, out.TLS = s.Options.RealIPCF, s.TLS.Mode
		for _, p := range a.wharfPublished(host) {
			if p.SiteID == s.ID {
				out.Published = p.Mode
			}
		}
	}
	return out
}

// ---- moving a site to another way ----

type accessParams struct {
	ID        int64      `json:"id"`
	Mode      accessMode `json:"mode"`
	Proxied   bool       `json:"proxied,omitempty"`
	DDNS      string     `json:"ddns,omitempty"`
	IP        string     `json:"ip,omitempty"`
	OpenPorts bool       `json:"open_ports,omitempty"` // have the paired Wharf send 443 here
	KeepPorts bool       `json:"keep_ports,omitempty"` // going through the tunnel, leave the router mapping as it is
}

// accessStep is one existing change the move is made of.
type accessStep struct {
	Kind   string          `json:"kind"`
	Params json.RawMessage `json:"params"`
	Line   string          `json:"-"` // for the preview
}

func step(kind string, params any, line string) accessStep {
	b, _ := json.Marshal(params)
	return accessStep{Kind: kind, Params: b, Line: line}
}

// accessSteps works out what moving site s to p takes. Names outside every DNS account
// here come back in manual: records the person has to set at their DNS provider.
func (a *App) accessSteps(ctx context.Context, host string, s Site, p accessParams) (steps []accessStep, manual []string, err error) {
	cur := a.siteAccessOf(ctx, host, s.Domains, &s)
	o := cur.Options
	var routed bool
	for _, r := range a.tunnelRoutes(host) {
		if r.SiteID == s.ID {
			routed = true
		}
	}
	tunnelID := ""
	if t, _, ok := a.tunnelOf(host); ok {
		tunnelID = t.TunnelID
	}
	switch p.Mode {
	case accTunnel:
		if tunnelID == "" {
			return nil, nil, errs.New(409, "access.need_tunnel")
		}
		for _, n := range s.Domains {
			if isLocalName(n) {
				return nil, nil, errs.New(400, "access.lan_no_tunnel", "name", n)
			}
		}
	case accDDNS:
		if p.DDNS == "" {
			if len(o.DDNS) == 0 {
				return nil, nil, errs.New(409, "access.need_ddns")
			}
			p.DDNS = o.DDNS[0].Name
		}
	case accA:
		if p.IP == "" {
			if len(o.IPs) == 0 {
				return nil, nil, errs.New(502, "access.no_public_ip")
			}
			p.IP = o.IPs[0].IP
		}
	case accLAN:
	default:
		return nil, nil, errs.New(400, "access.bad_mode")
	}
	// 1. leave the tunnel (its route owns the CNAMEs it made)
	if routed && p.Mode != accTunnel {
		steps = append(steps, step("cf.tunnel.route", map[string]any{"site_id": s.ID, "on": false}, "tunnel: stop routing "+strings.Join(s.Domains, ", ")))
	}
	// 2. DNS for every public name
	for _, n := range cur.Names {
		if n.Mode == accLAN || isLocalName(n.Name) || p.Mode == accLAN {
			continue // "only inside" leaves public records alone
		}
		want := wantRecord(p, n.Name, n.Provider)
		if n.Account == "" {
			if want != nil {
				manual = append(manual, want.Type+" "+want.Name+" → "+want.Content)
			}
			continue
		}
		var keep *dns.Record
		for _, r := range n.Records {
			r := r
			switch {
			case p.Mode == accTunnel && routed:
				// already routed: the route's own records stay
			case want != nil && keep == nil && r.Type == want.Type && strings.EqualFold(strings.TrimSuffix(r.Content, "."), want.Content) && r.Proxied == want.Proxied:
				keep = &r // already right
			case want != nil && keep == nil && (r.Type == want.Type || r.Type != "CNAME" && want.Type != "CNAME"):
				up := *want
				up.ID = r.ID
				steps = append(steps, step("dns.record.update", recordParams{Integration: n.Account, ZoneID: n.ZoneID, Record: up}, "DNS "+r.Type+" "+r.Name+" "+r.Content+" → "+up.Type+" "+up.Content+proxiedMark(up.Proxied)))
				keep = &up
			case routed && p.Mode != accTunnel && strings.HasSuffix(strings.ToLower(r.Content), ".cfargotunnel.com"):
				// removed with the route in step 1
			default:
				steps = append(steps, step("dns.record.delete", recordParams{Integration: n.Account, ZoneID: n.ZoneID, ID: r.ID, Record: r}, "DNS remove "+r.Type+" "+r.Name+" "+r.Content))
			}
		}
		if want != nil && keep == nil {
			steps = append(steps, step("dns.record.create", recordParams{Integration: n.Account, ZoneID: n.ZoneID, Record: *want}, "DNS "+want.Type+" "+want.Name+" → "+want.Content+proxiedMark(want.Proxied)))
		}
	}
	// 2b. local names: the router has to answer them, or nobody inside can open the site
	if names, sfx, ok := a.lanNamesAt(ctx); ok || p.Mode == accLAN {
		for _, n := range s.Domains {
			if !isLocalName(n) || strings.HasPrefix(n, "*.") {
				continue
			}
			switch {
			case ok && names[strings.ToLower(n)] != "":
				// already answered
			case ok && suffixIn(strings.ToLower(n), sfx):
				steps = append(steps, step("wharf.lan_name.set", lanNameParams{Name: n}, "Wharf LAN DNS: "+n+" → "+a.lanIP()))
			default:
				manual = append(manual, "LAN DNS "+n+" → "+a.lanIP())
			}
		}
	}
	// 3. join the tunnel
	if p.Mode == accTunnel && !routed {
		steps = append(steps, step("cf.tunnel.route", map[string]any{"site_id": s.ID, "on": true}, "tunnel: route "+strings.Join(s.Domains, ", ")+" (CNAME, proxied)"))
	}
	// 4. the router
	published := cur.Published != ""
	switch {
	case (p.Mode == accDDNS || p.Mode == accA) && p.OpenPorts && !published:
		if !o.Wharf {
			return nil, nil, errs.New(409, "access.no_wharf", "ip", firstNonEmpty(o.LANIP, agentLANIP(a, ctx, host)))
		}
		steps = append(steps, step("wharf.publish", map[string]any{"site_id": s.ID, "mode": "forward", "wan_port": "443"}, "Wharf: WAN 443/tcp → "+o.LANIP+":443"))
	case (p.Mode == accTunnel || p.Mode == accLAN) && published && !p.KeepPorts:
		steps = append(steps, step("wharf.unpublish", map[string]any{"site_id": s.ID}, "Wharf: close the router port for "+s.Primary()))
	}
	// 5. the site's own options follow the way in
	if ns := accessSiteOptions(s, p); ns.Options.RealIPCF != s.Options.RealIPCF || ns.TLS.Mode != s.TLS.Mode {
		steps = append(steps, step("site.update", ns, "site: certificate "+ns.TLS.Mode+", visitor address from Cloudflare "+strconv.FormatBool(ns.Options.RealIPCF)))
	}
	return steps, manual, nil
}

// accessSiteOptions: the site's own settings that go with a way in — the visitor's real
// address from Cloudflare when Cloudflare is in front, and a certificate that fits
// (Cloudflare's or local inside; a public one straight from the internet).
func accessSiteOptions(s Site, p accessParams) Site {
	ns := s
	ns.Options.RealIPCF = p.Mode == accTunnel || p.Proxied
	switch p.Mode {
	case accTunnel, accLAN:
		if ns.TLS.Mode == "auto" || ns.TLS.Mode == "off" {
			ns.TLS = caddycfg.TLS{Mode: "internal"}
		}
	default:
		if ns.TLS.Mode == "internal" || ns.TLS.Mode == "off" {
			ns.TLS = caddycfg.TLS{Mode: "auto"}
		}
	}
	return ns
}

func proxiedMark(p bool) string {
	if p {
		return " (proxied)"
	}
	return ""
}

// wantRecord: the record one name needs for mode p (nil: none — tunnel and lan).
func wantRecord(p accessParams, name, provider string) *dns.Record {
	proxied := p.Proxied && provider == "cloudflare"
	switch p.Mode {
	case accDDNS:
		return &dns.Record{Type: "CNAME", Name: name, Content: p.DDNS, TTL: 1, Proxied: proxied, Comment: "Berth site"}
	case accA:
		return &dns.Record{Type: "A", Name: name, Content: p.IP, TTL: 1, Proxied: proxied, Comment: "Berth site"}
	}
	return nil
}

func agentLANIP(a *App, ctx context.Context, host string) string {
	var out struct {
		IP string `json:"ip"`
	}
	a.call(ctx, host, "GET", "/v1/net/lan-ip", nil, &out)
	return out.IP
}

// runSteps applies each step's own change in turn. When one fails, the ones already done
// are undone in reverse and the error comes back. The undos, newest first, are returned.
func runSteps(env change.Env, steps []accessStep) ([]change.UndoRecipe, error) {
	var undos []change.UndoRecipe
	rollback := func() {
		for i := len(undos) - 1; i >= 0; i-- {
			if k, ok := change.Get(undos[i].Kind); ok {
				if _, _, err := k.Apply(env, undos[i].Params); err != nil {
					env.Log("rolling back %s failed: %v", undos[i].Kind, err)
				}
			}
		}
	}
	for _, st := range steps {
		k, ok := change.Get(st.Kind)
		if !ok || !slices.Contains(accessKinds, st.Kind) {
			rollback()
			return nil, errs.New(400, "access.bad_step", "kind", st.Kind)
		}
		if _, err := k.Plan(env, st.Params); err != nil {
			rollback()
			return nil, err
		}
		_, u, err := k.Apply(env, st.Params)
		if err != nil {
			rollback()
			return nil, err
		}
		env.Log("done: %s", st.Kind)
		if u != nil {
			undos = append(undos, *u)
		}
	}
	slices.Reverse(undos)
	return undos, nil
}

// the changes a move may be made of (and so the only ones its undo may run)
var accessKinds = []string{"wharf.lan_name.set", "wharf.lan_name.delete", "dns.record.create", "dns.record.update", "dns.record.delete", "cf.tunnel.route", "wharf.publish", "wharf.unpublish", "site.update"}

// signSteps: the undo carries the steps to run, sealed with the panel's key so a
// request cannot hand in steps of its own.
func (a *App) signSteps(steps []change.UndoRecipe) string {
	b, _ := json.Marshal(steps)
	m := hmac.New(sha256.New, append([]byte("site.access.undo:"), a.masterKey...))
	m.Write(b)
	return hex.EncodeToString(m.Sum(nil))
}

func init() {
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		names := func(r *http.Request) []string {
			var out []string
			for _, n := range strings.Split(r.URL.Query().Get("names"), ",") {
				if n = strings.ToLower(strings.TrimSpace(n)); n != "" && !strings.HasPrefix(n, "*.") && !slices.Contains(out, n) && len(out) < 20 {
					out = append(out, n)
				}
			}
			return out
		}
		mux.HandleFunc("GET /api/v1/hosts/{host}/sites/access", a.authed("sites.view", func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
			defer cancel()
			writeJSON(w, 200, a.siteAccessOf(ctx, r.PathValue("host"), names(r), nil))
		}))
		mux.HandleFunc("GET /api/v1/hosts/{host}/sites/{id}/access", a.authed("sites.view", func(w http.ResponseWriter, r *http.Request) {
			id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
			s, err := a.site(r.PathValue("host"), id)
			if err != nil {
				a.fail(w, r, err)
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
			defer cancel()
			var ns []string
			for _, d := range s.Domains {
				if !strings.HasPrefix(d, "*.") {
					ns = append(ns, d)
				}
			}
			writeJSON(w, 200, a.siteAccessOf(ctx, r.PathValue("host"), ns, &s))
		}))
	})

	props := map[string]change.Prop{"id": {Type: "integer"}, "mode": {Type: "string", Enum: []string{"tunnel", "cname_ddns", "a_record", "lan"}},
		"proxied": {Type: "boolean"}, "ddns": {Type: "string"}, "ip": {Type: "string"}, "open_ports": {Type: "boolean"}, "keep_ports": {Type: "boolean"}}
	change.Register(change.Kind{
		Name: "site.access.set", Perm: "sites.manage", Scope: "sites:write", Title: "kind.site.access.set",
		Params: change.ParamSchema{Props: props, Required: []string{"id", "mode"}},
		CLI:    "berth site access {{.id}} --mode {{.mode}}",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			a := svc(env)
			var p accessParams
			json.Unmarshal(raw, &p)
			s, err := a.site(env.Host, p.ID)
			if err != nil {
				return change.Plan{}, err
			}
			steps, manual, err := a.accessSteps(env.Ctx, env.Host, s, p)
			if err != nil {
				return change.Plan{}, err
			}
			var cmds []string
			for _, st := range steps {
				cmds = append(cmds, st.Line)
			}
			for _, m := range manual {
				cmds = append(cmds, "# at your DNS provider: "+m)
			}
			if len(cmds) == 0 {
				cmds = append(cmds, "# nothing to change")
			}
			return change.Plan{Summary: "plan.site.access." + string(p.Mode), SummaryP: map[string]any{"domain": s.Primary(), "target": firstNonEmpty(p.DDNS, p.IP), "n": len(steps)},
				Risk: change.RiskMedium, Undoable: true, Commands: cmds, Affected: []change.Object{siteObj(s, env.Host)}}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p accessParams
			json.Unmarshal(raw, &p)
			s, err := a.site(env.Host, p.ID)
			if err != nil {
				return nil, nil, err
			}
			steps, manual, err := a.accessSteps(env.Ctx, env.Host, s, p)
			if err != nil {
				return nil, nil, err
			}
			undos, err := runSteps(env, steps)
			if err != nil {
				return nil, nil, err
			}
			u, _ := json.Marshal(map[string]any{"id": s.ID, "steps": undos, "sig": a.signSteps(undos)})
			return map[string]any{"steps": len(steps), "manual": manual}, &change.UndoRecipe{Kind: "site.access.undo", Params: u}, nil
		},
	})
	change.Register(change.Kind{
		Name: "site.access.undo", Perm: "sites.manage", Scope: "sites:write", Title: "kind.site.access.undo",
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "integer"}, "steps": {Type: "array"}, "sig": {Type: "string"}}, Required: []string{"id", "steps", "sig"}},
		CLI:    "berth site access {{.id}} --undo",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			a := svc(env)
			var p struct {
				ID    int64               `json:"id"`
				Steps []change.UndoRecipe `json:"steps"`
				Sig   string              `json:"sig"`
			}
			json.Unmarshal(raw, &p)
			if !hmac.Equal([]byte(p.Sig), []byte(a.signSteps(p.Steps))) {
				return change.Plan{}, errs.New(400, "access.bad_undo")
			}
			s, err := a.site(env.Host, p.ID)
			if err != nil {
				return change.Plan{}, err
			}
			var cmds []string
			for _, st := range p.Steps {
				cmds = append(cmds, st.Kind+" "+string(st.Params))
			}
			return change.Plan{Summary: "plan.site.access.undo", SummaryP: map[string]any{"domain": s.Primary()}, Risk: change.RiskMedium, Undoable: true, Commands: cmds,
				Affected: []change.Object{siteObj(s, env.Host)}}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct {
				ID    int64               `json:"id"`
				Steps []change.UndoRecipe `json:"steps"`
				Sig   string              `json:"sig"`
			}
			json.Unmarshal(raw, &p)
			if !hmac.Equal([]byte(p.Sig), []byte(a.signSteps(p.Steps))) {
				return nil, nil, errs.New(400, "access.bad_undo")
			}
			var steps []accessStep
			for _, st := range p.Steps {
				steps = append(steps, accessStep{Kind: st.Kind, Params: st.Params})
			}
			undos, err := runSteps(env, steps)
			if err != nil {
				return nil, nil, err
			}
			u, _ := json.Marshal(map[string]any{"id": p.ID, "steps": undos, "sig": a.signSteps(undos)})
			return nil, &change.UndoRecipe{Kind: "site.access.undo", Params: u}, nil
		},
	})
}
