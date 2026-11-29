package panel

// Reputation lists: networks known to belong to attackers, downloaded once a day (nothing
// is sent anywhere). Their networks are dropped on every host (except the trusted list and
// private networks), and a hit counts towards a visitor's score.

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
)

type secFeed struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	Home    string `json:"home"`
	Default bool   `json:"default"`
	Format  string `json:"-"` // netset (one network per line, # comments) | spamhaus (JSON lines)
}

var secFeedList = []secFeed{
	{ID: "spamhaus_drop", Name: "Spamhaus DROP", URL: "https://www.spamhaus.org/drop/drop_v4.json", Home: "https://www.spamhaus.org/drop/", Default: true, Format: "spamhaus"},
	{ID: "spamhaus_drop6", Name: "Spamhaus DROPv6", URL: "https://www.spamhaus.org/drop/drop_v6.json", Home: "https://www.spamhaus.org/drop/", Default: true, Format: "spamhaus"},
	{ID: "firehol_level1", Name: "FireHOL Level 1", URL: "https://raw.githubusercontent.com/firehol/blocklist-ipsets/master/firehol_level1.netset", Home: "https://iplists.firehol.org/?ipset=firehol_level1", Default: true, Format: "netset"},
	{ID: "abusech_feodo", Name: "abuse.ch Feodo Tracker", URL: "https://feodotracker.abuse.ch/downloads/ipblocklist.txt", Home: "https://feodotracker.abuse.ch/", Default: true, Format: "netset"},
}

// parseFeed reads one list. Private and reserved networks are left out (some lists carry
// bogons, which would cut off the LAN).
func parseFeed(format string, r io.Reader) []string {
	var out []string
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		cand := line
		if format == "spamhaus" {
			var rec struct {
				CIDR string `json:"cidr"`
			}
			if json.Unmarshal([]byte(line), &rec) != nil || rec.CIDR == "" {
				continue
			}
			cand = rec.CIDR
		} else if i := strings.IndexAny(cand, " \t;#"); i > 0 {
			cand = cand[:i]
		}
		nets := parseNets([]string{cand})
		if len(nets) != 1 {
			continue
		}
		n := nets[0]
		if inNets(n.IP, privateNets) || n.IP.IsUnspecified() || n.IP.IsMulticast() {
			continue
		}
		if ones, _ := n.Mask.Size(); ones < 8 { // a list that blocks a /0–/7 is broken; skip the entry
			continue
		}
		out = append(out, n.String())
	}
	return out
}

// secRep: the enabled lists' networks, for lookups while scoring visitors.
var secRep struct {
	sync.RWMutex
	by map[string][]*net.IPNet
}

// repOf: which reputation lists an address is on.
func repOf(ip net.IP) []string {
	secRep.RLock()
	defer secRep.RUnlock()
	var out []string
	for id, nets := range secRep.by {
		if inNets(ip, nets) {
			out = append(out, id)
		}
	}
	return out
}

func (a *App) feedEnabled(id string) bool {
	var en int
	if a.db.QueryRow(`SELECT enabled FROM sec_feeds WHERE id=?`, id).Scan(&en) != nil {
		for _, f := range secFeedList {
			if f.ID == id {
				return f.Default
			}
		}
		return false
	}
	return en == 1
}

// refreshFeeds downloads the enabled lists that are a day old or more.
func (a *App) refreshFeeds(ctx context.Context, force bool) {
	for _, f := range secFeedList {
		if !a.feedEnabled(f.ID) {
			continue
		}
		var updated int64
		a.db.QueryRow(`SELECT updated_at FROM sec_feeds WHERE id=?`, f.ID).Scan(&updated)
		if !force && time.Since(time.Unix(updated, 0)) < 23*time.Hour {
			continue
		}
		nets, err := fetchFeed(ctx, f)
		if err != nil {
			a.db.Exec(`INSERT INTO sec_feeds(id, enabled, error) VALUES(?,1,?) ON CONFLICT(id) DO UPDATE SET error=excluded.error`, f.ID, err.Error())
			log.Printf("reputation list %s: %v (keeping the previous copy)", f.ID, err)
			continue
		}
		a.db.Exec(`INSERT INTO sec_feeds(id, enabled, updated_at, count, error, nets) VALUES(?,1,?,?,'',?)
			ON CONFLICT(id) DO UPDATE SET updated_at=excluded.updated_at, count=excluded.count, error='', nets=excluded.nets`,
			f.ID, time.Now().Unix(), len(nets), strings.Join(nets, "\n"))
	}
	a.loadRep()
}

func fetchFeed(ctx context.Context, f secFeed) ([]string, error) {
	c, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(c, "GET", f.URL, nil)
	req.Header.Set("User-Agent", "berth")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errs.New(502, "sec.feed_http", "status", resp.StatusCode)
	}
	nets := parseFeed(f.Format, io.LimitReader(resp.Body, 32<<20))
	if len(nets) == 0 {
		return nil, errs.New(502, "sec.feed_empty")
	}
	return nets, nil
}

// loadRep reads the enabled lists from the database into memory.
func (a *App) loadRep() {
	by := map[string][]*net.IPNet{}
	for _, f := range secFeedList {
		if !a.feedEnabled(f.ID) {
			continue
		}
		var nets string
		a.db.QueryRow(`SELECT nets FROM sec_feeds WHERE id=?`, f.ID).Scan(&nets)
		if nets != "" {
			by[f.ID] = parseNets(strings.Split(nets, "\n"))
		}
	}
	secRep.Lock()
	secRep.by = by
	secRep.Unlock()
}

// repForHosts: the networks to drop — every enabled list, minus anything overlapping the
// trusted list (a trusted address must never be cut off by someone else's list).
func (a *App) repForHosts() []string {
	trusted := parseNets(a.trustedList())
	seen := map[string]bool{}
	var out []string
	secRep.RLock()
	defer secRep.RUnlock()
	for _, nets := range secRep.by {
		for _, n := range nets {
			s := n.String()
			if seen[s] {
				continue
			}
			clash := false
			for _, t := range trusted {
				if t.Contains(n.IP) || n.Contains(t.IP) {
					clash = true
				}
			}
			if !clash {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// pushRep sends the list to a host's agent when it changed since the last push there.
func (a *App) pushRep(ctx context.Context, host string, force bool) {
	nets := a.repForHosts()
	sum := tokenHash(strings.Join(nets, ","))
	key := "security.rep_pushed." + host
	if !force && a.setting(key) == sum {
		return
	}
	if err := a.call(ctx, host, "POST", "/v1/firewall/reputation", nets, nil); err != nil {
		log.Printf("reputation lists on %s: %v", host, err)
		return
	}
	a.setSetting(key, sum)
}

// refreshCloud keeps the cloud networks for "cloud" rules (from the local agent).
func (a *App) refreshCloud(ctx context.Context) {
	var nets []string
	c, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if a.call(c, "local", "GET", "/v1/geo/cloud", nil, &nets) == nil && len(nets) > 0 {
		cloudCache.Lock()
		cloudCache.nets = nets
		cloudCache.Unlock()
	}
}

func (a *App) usesCloud() bool {
	for _, h := range a.connectedHosts() {
		for _, r := range a.secRules(h) {
			for _, l := range [][]string{r.Spec.Allow, r.Spec.Deny} {
				if contains(l, "cloud") {
					return true
				}
			}
		}
	}
	return false
}

// secFeedsLoop: lists once a day, pushed to every host; cloud networks when rules use them.
func (a *App) secFeedsLoop(ctx context.Context) {
	a.loadRep()
	time.Sleep(20 * time.Second)
	for {
		a.refreshFeeds(ctx, false)
		if a.usesCloud() {
			a.refreshCloud(ctx)
		}
		for _, h := range a.connectedHosts() {
			c, cancel := context.WithTimeout(ctx, time.Minute)
			a.pushRep(c, h, false)
			cancel()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Minute):
		}
	}
}

func init() {
	change.Register(change.Kind{
		Name: "sec.feed.set", Perm: "network.manage", Scope: "system:write", Title: "kind.sec.feed.set",
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "string", Desc: "spamhaus_drop | spamhaus_drop6 | firehol_level1 | abusech_feodo"},
			"enabled": {Type: "boolean"}}, Required: []string{"id", "enabled"}},
		CLI: "berth security feed {{.id}} --enabled={{.enabled}}",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p struct {
				ID      string
				Enabled bool
			}
			json.Unmarshal(raw, &p)
			for _, f := range secFeedList {
				if f.ID == p.ID {
					return change.Plan{Summary: "plan.sec.feed.set", SummaryP: map[string]any{"name": f.Name, "enabled": p.Enabled}, Risk: change.RiskLow, Undoable: true}, nil
				}
			}
			return change.Plan{}, errs.New(404, "sec.no_feed")
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct {
				ID      string
				Enabled bool
			}
			json.Unmarshal(raw, &p)
			was := a.feedEnabled(p.ID)
			en := 0
			if p.Enabled {
				en = 1
			}
			a.db.Exec(`INSERT INTO sec_feeds(id, enabled) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET enabled=excluded.enabled`, p.ID, en)
			if p.Enabled {
				a.refreshFeeds(env.Ctx, false)
			} else {
				a.loadRep()
			}
			for _, h := range a.connectedHosts() {
				a.pushRep(env.Ctx, h, false)
			}
			return nil, &change.UndoRecipe{Kind: "sec.feed.set", Params: mustJSON(map[string]any{"id": p.ID, "enabled": was})}, nil
		},
	})
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/security/feeds", a.authed("network.view", func(w http.ResponseWriter, r *http.Request) {
			type out struct {
				secFeed
				Enabled   bool   `json:"enabled"`
				UpdatedAt int64  `json:"updated_at"`
				Count     int    `json:"count"`
				Error     string `json:"error,omitempty"`
			}
			l := []out{}
			for _, f := range secFeedList {
				o := out{secFeed: f, Enabled: a.feedEnabled(f.ID)}
				a.db.QueryRow(`SELECT updated_at, count, error FROM sec_feeds WHERE id=?`, f.ID).Scan(&o.UpdatedAt, &o.Count, &o.Error)
				l = append(l, o)
			}
			writeJSON(w, 200, map[string]any{"items": l, "dropping": len(a.repForHosts())})
		}))
	})
}
