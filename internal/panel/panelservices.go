package panel

// Panel services (面板服务): what Berth itself runs, known by name so the lists group them,
// say what each is for, and refuse to stop the ones the panel cannot live without. They can
// be restarted (a stuck page), like Explorer in the Windows task manager. Panel extensions
// (Xray, the Cloudflare tunnel, the remote desktop gateway) can stop: only their feature goes.

import (
	"context"
	"net/http"
	"strings"

	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
)

type panelService struct {
	Key     string `json:"key"`
	Group   string `json:"group"` // core | extension
	Unit    string `json:"unit,omitempty"`
	Project string `json:"project,omitempty"` // compose project
	Page    string `json:"page,omitempty"`    // where its feature is managed
	// filled in by the list
	State    string `json:"state"`
	MemBytes int64  `json:"mem_bytes"`
}

var panelServices = []panelService{
	{Key: "panel", Group: "core", Unit: "berth-panel.service"},
	{Key: "agent", Group: "core", Unit: "berth-agent.service"},
	{Key: "firewall", Group: "core", Unit: "berth-nft.service", Page: "network"},
	{Key: "edge", Group: "core", Project: "berth-edge", Page: "sites"},
	{Key: "registry", Group: "core", Project: "berth-registry", Page: "pipeline"},
	{Key: "xray", Group: "extension", Project: "berth-proxy", Page: "proxy"},
	{Key: "tunnel", Group: "extension", Project: "berth-tunnel", Page: "cloudflare"},
	{Key: "guacd", Group: "extension", Project: "berth-guacd", Page: "remote"},
}

// panelServiceOf: the panel service a unit or compose project (or one of its containers) is
func panelServiceOf(unit, project string) *panelService {
	for i := range panelServices {
		s := &panelServices[i]
		if (unit != "" && s.Unit == unit) || (project != "" && s.Project == project) {
			return s
		}
	}
	return nil
}

// panelGuard: stopping or removing a panel service is refused; an extension may stop (high
// risk, the panel says what goes); restarting a panel service is allowed, as a high-risk step
func panelGuard(unit, project, action string) (change.Risk, error) {
	s := panelServiceOf(unit, project)
	if s == nil {
		return "", nil
	}
	stopping := action == "stop" || action == "remove" || action == "down" || action == "disable"
	switch {
	case s.Group == "core" && stopping:
		return "", errs.New(409, "panelsvc.cannot_stop")
	case stopping:
		return change.RiskHigh, nil
	case action == "restart" && s.Group == "core":
		return change.RiskHigh, nil
	}
	return "", nil
}

func init() {
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/hosts/{host}/panel-services", a.authed("containers.view", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, 200, map[string]any{"items": a.panelServicesState(r.Context(), r.PathValue("host"))})
		}))
	})
}

// panelServicesState: each panel service with its state; extensions that are not installed
// are left out
func (a *App) panelServicesState(ctx context.Context, host string) []panelService {
	var svcs struct {
		Items []struct {
			Name     string `json:"name"`
			Active   string `json:"active"`
			MemBytes int64  `json:"mem_bytes"`
		} `json:"items"`
	}
	var ctrs []struct {
		Name     string `json:"name"`
		Project  string `json:"project"`
		State    string `json:"state"`
		MemBytes int64  `json:"mem_bytes"`
	}
	done := make(chan struct{}) // both lists at once
	go func() { a.call(ctx, host, "GET", "/v1/system/services", nil, &svcs); close(done) }()
	a.call(ctx, host, "GET", "/v1/docker/containers", nil, &ctrs)
	<-done
	out := []panelService{}
	for _, s := range panelServices {
		found := false
		if s.Unit != "" {
			for _, u := range svcs.Items {
				if u.Name == s.Unit {
					s.State, s.MemBytes, found = u.Active, u.MemBytes, true
				}
			}
		} else {
			idle := true // every stopped container of it was stopped on purpose
			for _, c := range ctrs {
				if c.Project == s.Project {
					found = true
					s.MemBytes += c.MemBytes
					if s.State == "" || c.State != "running" {
						s.State = map[bool]string{true: "active", false: "inactive"}[c.State == "running"]
					}
					if c.State != "running" && !a.stoppedOnPurpose(host, c.Name) {
						idle = false
					}
				}
			}
			// an extension Berth or a person stopped on purpose (Xray with no nodes) is not "down"
			if found && s.Group == "extension" && s.State == "inactive" && idle {
				s.State = "standby"
			}
		}
		if !found {
			if s.Group == "extension" {
				continue
			}
			s.State = a.notThereYet(host, s.Key)
		}
		out = append(out, s)
	}
	return out
}

func isPanelProject(name string) bool { return panelServiceOf("", name) != nil }

func isPanelUnit(name string) bool {
	return panelServiceOf(name, "") != nil || strings.HasPrefix(name, "berth-plugin-")
}

// notThereYet: why a core panel service is not on the machine. Some are only made when first
// needed — the firewall service with the first firewall rule, the image registry with the
// first deployment, the website entry with the first site — so on a new server they are
// "standby", not broken. The website entry being installed right now says so.
func (a *App) notThereYet(host, key string) string {
	switch key {
	case "edge":
		var n int
		a.db.QueryRow(`SELECT COUNT(*) FROM changes WHERE host=? AND kind IN ('edge.install','edge.upgrade') AND status IN ('running','queued','planned')`, host).Scan(&n)
		if n > 0 {
			return "installing"
		}
		if sites, _ := a.sites(host); len(sites) == 0 {
			return "standby"
		}
	case "firewall":
		var n int
		a.db.QueryRow(`SELECT COUNT(*) FROM fw_rules WHERE host=?`, host).Scan(&n)
		if n == 0 {
			return "standby"
		}
	case "registry":
		return "standby" // made with the first deployment that needs it
	}
	return "missing"
}
