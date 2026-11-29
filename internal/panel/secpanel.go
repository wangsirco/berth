package panel

// The security rules that apply to the panel itself (machine-wide source rules, and the
// rules on the panel object or its tags), checked on every request. The endpoints other
// machines call (Wharf, linked panels, joining hosts, hooks) are left alone: each of them
// checks a signature or one-time code, and blocking them would break those links.

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

var secPanel struct {
	sync.Mutex
	at        time.Time
	eff       Effective
	rv        srcResolver
	needGeo   bool
	countries map[string]countryAt
}

type countryAt struct {
	code string
	at   time.Time
}

// secPanelEffective: the combined rules for the panel, recomputed at most every 30 seconds.
func (a *App) secPanelEffective() (Effective, srcResolver, bool) {
	secPanel.Lock()
	defer secPanel.Unlock()
	if time.Since(secPanel.at) < 30*time.Second {
		return secPanel.eff, secPanel.rv, secPanel.needGeo
	}
	var src []SecRule
	for _, r := range a.secRules("local") {
		if r.Kind == "source" {
			src = append(src, r)
		}
	}
	eff := mergeEffective(src, a.secExceptions("local"), "panel", a.secMeta("local")["panel"].Tags)
	secPanel.eff, secPanel.rv, secPanel.at = eff, a.secResolver(), time.Now()
	secPanel.needGeo = len(countryCodes(eff)) > 0
	return secPanel.eff, secPanel.rv, secPanel.needGeo
}

// secPanelForget makes the next request recompute (after a rule change).
func secPanelForget() {
	secPanel.Lock()
	secPanel.at = time.Time{}
	secPanel.Unlock()
}

func (a *App) secPanelAllowed(r *http.Request) bool {
	eff, rv, needGeo := a.secPanelEffective()
	if len(eff.Allow) == 0 && len(eff.Deny) == 0 {
		return true
	}
	for _, p := range bypassPaths {
		if strings.HasPrefix(r.URL.Path, p) {
			return true
		}
	}
	ip := net.ParseIP(a.clientIP(r))
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	q := secReq{IP: ip}
	if needGeo {
		q.Country = a.cachedCountry(ip)
	}
	ok, _, _ := eff.allowed(rv, q)
	return ok
}

// cachedCountry: an address's country, remembered for an hour.
func (a *App) cachedCountry(ip net.IP) string {
	k := ip.String()
	secPanel.Lock()
	if secPanel.countries == nil {
		secPanel.countries = map[string]countryAt{}
	}
	if c, ok := secPanel.countries[k]; ok && time.Since(c.at) < time.Hour {
		secPanel.Unlock()
		return c.code
	}
	secPanel.Unlock()
	code := a.countryOrLAN(ip)
	secPanel.Lock()
	if len(secPanel.countries) > 5000 {
		secPanel.countries = map[string]countryAt{}
	}
	secPanel.countries[k] = countryAt{code, time.Now()}
	secPanel.Unlock()
	return code
}
