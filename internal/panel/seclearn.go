package panel

// Learning what normal looks like for each object: which countries and clients usually
// come, and how many requests a minute is ordinary. Until the learning period has passed
// nothing is judged on it. Afterwards, visits that do not fit add a little to a visitor's
// score, and the habits are offered as rules ("99% come from these countries with these
// apps — allow only that?"), which the person adopts with one click. Nothing learned turns
// into a blocking rule on its own.

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
)

type secBaseline struct {
	Ready     bool               `json:"ready"`
	Since     int64              `json:"since"`
	Until     int64              `json:"until"`   // learning ends (ready after this)
	Sources   int                `json:"sources"` // distinct addresses seen
	Countries map[string]float64 `json:"countries"`
	Clients   map[string]float64 `json:"clients"` // bitwarden, jellyfin, browser, or k:<program kind>
	ReqP95    float64            `json:"req_p95"` // requests per minute, 95th percentile
	IPsP95    float64            `json:"ips_p95"` // addresses per minute, 95th percentile
}

func (b *secBaseline) knownCountry(c string) bool {
	if b == nil || !b.Ready {
		return true
	}
	return b.Countries[c] > 0
}

func clientKey(client, kind string) string {
	switch {
	case client != "":
		return client
	case kind != "":
		return "k:" + kind
	}
	return "browser"
}

func (b *secBaseline) knownClient(s secSource) bool {
	if b == nil || !b.Ready {
		return true
	}
	return b.Clients[clientKey(s.Client, s.Kind)] > 0
}

func (a *App) learnDays() int {
	return min(max(a.settingInt("security.learn_days", 7), 1), 7) // visits are kept 7 days
}

// computeBaseline learns one object's habits from the visits kept.
func (a *App) computeBaseline(host string, o secObject) *secBaseline {
	now := time.Now().Unix()
	since := now - int64(a.learnDays())*86400
	if o.LearnFrom > since {
		since = o.LearnFrom
	}
	b := &secBaseline{Since: since, Countries: map[string]float64{}, Clients: map[string]float64{}}
	var first int64
	a.db.QueryRow(`SELECT COALESCE(MIN(minute),0) FROM sec_hits WHERE host=? AND object=? AND minute>=?`, host, o.ID, since).Scan(&first)
	if first == 0 {
		b.Until = now + int64(a.learnDays())*86400
		return b
	}
	start := max(first, o.LearnFrom)
	b.Until = start + int64(a.learnDays())*86400
	type ipInfo struct{ country, client string }
	ips := map[string]ipInfo{}
	rows, err := a.db.Query(`SELECT ip, MAX(country), MAX(client), MAX(kind) FROM sec_hits WHERE host=? AND object=? AND minute>=? AND denied<req GROUP BY ip`, host, o.ID, since)
	if err == nil {
		for rows.Next() {
			var ip, c, cl, k string
			rows.Scan(&ip, &c, &cl, &k)
			ips[ip] = ipInfo{c, clientKey(cl, k)}
		}
		rows.Close()
	}
	b.Sources = len(ips)
	for _, x := range ips {
		if x.country != "" {
			b.Countries[x.country]++
		}
		b.Clients[x.client]++
	}
	for k, v := range b.Countries {
		b.Countries[k] = v / float64(max(b.Sources, 1))
	}
	for k, v := range b.Clients {
		b.Clients[k] = v / float64(max(b.Sources, 1))
	}
	var perMin, ipsMin []float64
	rows, err = a.db.Query(`SELECT SUM(req), COUNT(DISTINCT ip) FROM sec_hits WHERE host=? AND object=? AND minute>=? GROUP BY minute`, host, o.ID, since)
	if err == nil {
		for rows.Next() {
			var r, n float64
			rows.Scan(&r, &n)
			perMin = append(perMin, r)
			ipsMin = append(ipsMin, n)
		}
		rows.Close()
	}
	b.ReqP95, b.IPsP95 = p95(perMin), p95(ipsMin)
	b.Ready = now >= b.Until && b.Sources >= 3
	return b
}

func p95(l []float64) float64 {
	if len(l) == 0 {
		return 0
	}
	sort.Float64s(l)
	return l[min(len(l)-1, int(float64(len(l))*0.95))]
}

// learnAll recomputes every object's habits (hourly).
func (a *App) learnAll(host string) {
	for _, o := range a.secObjects(host) {
		if o.Type == "panel" {
			continue
		}
		b := a.computeBaseline(host, o)
		j, _ := json.Marshal(b)
		a.db.Exec(`INSERT INTO sec_learned(host, object, computed_at, baseline) VALUES(?,?,?,?)
			ON CONFLICT(host, object) DO UPDATE SET computed_at=excluded.computed_at, baseline=excluded.baseline`, host, o.ID, time.Now().Unix(), string(j))
	}
}

func (a *App) baselines(host string) map[string]*secBaseline {
	out := map[string]*secBaseline{}
	rows, err := a.db.Query(`SELECT object, baseline FROM sec_learned WHERE host=?`, host)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var o, j string
		rows.Scan(&o, &j)
		var b secBaseline
		if json.Unmarshal([]byte(j), &b) == nil {
			out[o] = &b
		}
	}
	return out
}

// SecSuggestion: a rule the habits point to.
type SecSuggestion struct {
	Object string   `json:"object"`
	Rule   SecRule  `json:"rule"`
	Share  float64  `json:"share"`   // how many of the visitors it covers
	Keys   []string `json:"keys"`    // the countries or clients
	Sources int     `json:"sources"` // visitors the habit was learned from
}

// topCover: the fewest keys that together cover at least `want` of the visitors.
func topCover(m map[string]float64, want float64, maxKeys int) ([]string, float64) {
	type kv struct {
		k string
		v float64
	}
	var l []kv
	for k, v := range m {
		l = append(l, kv{k, v})
	}
	sort.Slice(l, func(i, j int) bool { return l[i].v > l[j].v || (l[i].v == l[j].v && l[i].k < l[j].k) })
	var keys []string
	total := 0.0
	for _, x := range l {
		if total >= want || len(keys) >= maxKeys {
			break
		}
		keys = append(keys, x.k)
		total += x.v
	}
	if total < want {
		return nil, total
	}
	return keys, total
}

// suggestions: country and client rules for objects whose habits are clear and that do not
// already have such a rule of their own.
func (a *App) suggestions(host string) []SecSuggestion {
	out := []SecSuggestion{}
	learned := a.baselines(host)
	rules := a.secRules(host)
	exc := a.secExceptions(host)
	for _, o := range a.secObjects(host) {
		b := learned[o.ID]
		if b == nil || !b.Ready || b.Sources < 5 {
			continue
		}
		eff := mergeEffective(rules, exc, o.ID, o.Tags)
		if len(eff.Allow) == 0 {
			var lan []string
			cs := map[string]float64{}
			for k, v := range b.Countries {
				if k == "LAN" {
					lan = append(lan, "lan")
					continue
				}
				cs[k] = v
			}
			lanShare := b.Countries["LAN"]
			if keys, share := topCover(cs, 0.99-lanShare, 3); keys != nil && len(keys) > 0 {
				items := append([]string{"lan", "trusted"}, func() []string {
					var l []string
					for _, k := range keys {
						l = append(l, "country:"+k)
					}
					return l
				}()...)
				out = append(out, SecSuggestion{Object: o.ID, Keys: keys, Share: share + lanShare, Sources: b.Sources,
					Rule: SecRule{Scope: scopeObject, Target: o.ID, Kind: "source", Spec: SecSpec{Allow: items}, Origin: "learned"}})
			}
		}
		if eff.Clients == nil {
			known := map[string]float64{}
			for k, v := range b.Clients {
				if k == "bitwarden" || k == "jellyfin" || k == "browser" {
					known[k] = v
				}
			}
			if keys, share := topCover(known, 0.99, 3); keys != nil && !(len(keys) == 1 && keys[0] == "browser") {
				out = append(out, SecSuggestion{Object: o.ID, Keys: keys, Share: share, Sources: b.Sources,
					Rule: SecRule{Scope: scopeObject, Target: o.ID, Kind: "client", Spec: SecSpec{Clients: keys, DenyKinds: []string{"scanner", "tool"}}, Origin: "learned"}})
			}
		}
	}
	return out
}

func init() {
	change.Register(change.Kind{
		Name: "sec.object.relearn", Perm: "network.manage", Scope: "system:write", Title: "kind.sec.object.relearn",
		Params: change.ParamSchema{Props: map[string]change.Prop{"object": {Type: "string"}}, Required: []string{"object"}},
		CLI:    "berth security relearn {{.object}}",
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p struct{ Object string }
			json.Unmarshal(raw, &p)
			if !objectIDRe.MatchString(p.Object) {
				return change.Plan{}, errs.New(400, "sec.bad_object", "object", p.Object)
			}
			return change.Plan{Summary: "plan.sec.object.relearn", SummaryP: map[string]any{"object": p.Object, "days": svc(env).learnDays()}, Risk: change.RiskLow}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ Object string }
			json.Unmarshal(raw, &p)
			a.db.Exec(`INSERT INTO sec_objects(host, object, learn_from) VALUES(?,?,?) ON CONFLICT(host, object) DO UPDATE SET learn_from=excluded.learn_from`,
				env.Host, p.Object, time.Now().Unix())
			a.db.Exec(`DELETE FROM sec_learned WHERE host=? AND object=?`, env.Host, p.Object)
			return nil, nil, nil
		},
	})
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/hosts/{host}/security/learned", a.authed("network.view", func(w http.ResponseWriter, r *http.Request) {
			host := r.PathValue("host")
			writeJSON(w, 200, map[string]any{"baselines": a.baselines(host), "suggestions": a.suggestions(host), "days": a.learnDays()})
		}))
	})
}

var _ = strconv.Itoa
