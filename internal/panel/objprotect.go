package panel

// What protects and connects one object — a site, a container app, a native app, a
// database: whether a backup job covers it (and how the last run went), whether an uptime
// check watches its sites, which security rules sit on them, and which sites it is reached
// through. Every object page shows the same four things with a direct action each, so
// "back this up" or "watch this" is never a trip to another page.

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/wangsirco/berth/internal/errs"
)

type protectBackup struct {
	JobID  int64  `json:"job_id"`
	Job    string `json:"job"`
	Last   int64  `json:"last,omitempty"`
	Status string `json:"status,omitempty"`
}

type protectUptime struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Up   *bool  `json:"up,omitempty"`
}

type protectSite struct {
	ID     int64  `json:"id"`
	Domain string `json:"domain"`
	Preset string `json:"preset,omitempty"`
}

type objProtect struct {
	Backup *protectBackup   `json:"backup,omitempty"`
	Source *backupSource    `json:"source,omitempty"` // what a new backup job would back up
	Uptime []protectUptime  `json:"uptime"`
	Sites  []protectSite    `json:"sites"`
	Hint   string           `json:"hint,omitempty"` // why something is not offered (vm: snapshots)
	Extra  map[string]int64 `json:"extra,omitempty"`
	LAN    []string         `json:"lan,omitempty"` // addresses on the LAN (an app published on its port, no site)
}

// objectSites: the sites an object is reached through.
func (a *App) objectSites(ctx context.Context, host, typ, id string) []Site {
	sites, _ := a.sites(host)
	project := map[string]string{} // container → compose project
	if typ == "compose" {
		if cs, err := a.containers(ctx, host); err == nil {
			for _, c := range cs {
				project[c.Name] = c.Project
			}
		}
	}
	var out []Site
	for _, s := range sites {
		switch typ {
		case "site":
			if strconv.FormatInt(s.ID, 10) == id {
				out = append(out, s)
			}
		case "compose":
			if s.Target.Type == "container" && project[s.Target.Container] == id {
				out = append(out, s)
			}
		case "project":
			if s.Target.Type == "project" && s.Target.Project == id {
				out = append(out, s)
			}
		case "napp":
			for _, x := range a.nativeAppsSites(host) {
				if x.id == id && x.site == s.ID {
					out = append(out, s)
				}
			}
		}
	}
	return out
}

// protectSource: what a backup job for this object backs up.
func protectSource(typ, id string, sites []Site) *backupSource {
	switch typ {
	case "compose":
		return &backupSource{Type: "app", Ref: id}
	case "project":
		return &backupSource{Type: "project", Ref: id}
	case "db":
		return &backupSource{Type: "database", Ref: id}
	case "napp":
		return &backupSource{Type: "path", Ref: "/srv/apps/" + id}
	case "site":
		for _, s := range sites {
			switch s.Target.Type {
			case "static", "php":
				return &backupSource{Type: "path", Ref: "/srv/berth/caddy/sites/" + s.Primary()}
			case "project":
				return &backupSource{Type: "project", Ref: s.Target.Project}
			}
		}
	}
	return nil
}

func covers(j backupJob, src backupSource) bool {
	for _, s := range j.Sources {
		if s.Type == src.Type && (s.Ref == src.Ref || src.Type == "path" && strings.HasPrefix(src.Ref, strings.TrimSuffix(s.Ref, "/")+"/")) {
			return true
		}
	}
	return false
}

func (a *App) objectProtect(ctx context.Context, host, typ, id string) objProtect {
	out := objProtect{Uptime: []protectUptime{}, Sites: []protectSite{}}
	sites := a.objectSites(ctx, host, typ, id)
	if typ == "vm" {
		out.Hint = "vm_snapshots"
	}
	out.Source = protectSource(typ, id, sites)
	if out.Source != nil {
		jobs, _ := a.backupJobs()
		for _, j := range jobs {
			if j.Host == host && covers(j, *out.Source) {
				out.Backup = &protectBackup{JobID: j.ID, Job: j.Name}
				if j.LastRun != nil {
					out.Backup.Last, out.Backup.Status = j.LastRun.Started, j.LastRun.Status
				}
				break
			}
		}
	}
	if typ == "compose" {
		out.LAN = a.lanAddresses(ctx, host, id)
	}
	meta := a.secMeta(host)
	checks, _ := a.uptimeChecks(false)
	for _, s := range sites {
		out.Sites = append(out.Sites, protectSite{ID: s.ID, Domain: s.Primary(), Preset: meta["site:"+strconv.FormatInt(s.ID, 10)].Preset})
		for _, c := range checks {
			if u, err := url.Parse(c.Target); err == nil && slices.Contains(s.Domains, u.Hostname()) {
				out.Uptime = append(out.Uptime, protectUptime{ID: c.ID, Name: c.Name, Up: c.Up})
			}
		}
	}
	return out
}

func init() {
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/hosts/{host}/objects/{type}/{id}/protect", a.authed("overview.view", func(w http.ResponseWriter, r *http.Request) {
			typ := r.PathValue("type")
			if !slices.Contains([]string{"site", "compose", "project", "napp", "db", "vm"}, typ) {
				a.fail(w, r, errs.New(400, "params.invalid", "name", "type"))
				return
			}
			writeJSON(w, 200, a.objectProtect(r.Context(), r.PathValue("host"), typ, r.PathValue("id")))
		}))
	})
}

// lanAddresses: the web addresses a compose project answers on from the LAN — its TCP
// ports published on every address (not only 127.0.0.1).
func (a *App) lanAddresses(ctx context.Context, host, project string) []string {
	cs, err := a.containers(ctx, host)
	if err != nil {
		return nil
	}
	var lan struct {
		IP string `json:"ip"`
	}
	if a.call(ctx, host, "GET", "/v1/net/lan-ip", nil, &lan) != nil || lan.IP == "" {
		return nil
	}
	var out []string
	for _, c := range cs {
		if c.Project != project {
			continue
		}
		for _, p := range c.Ports {
			if p.Public == 0 || p.Proto == "udp" || p.IP == "127.0.0.1" || p.IP == "::1" || strings.Contains(p.IP, ":") {
				continue
			}
			u := "http://" + lan.IP + ":" + strconv.Itoa(p.Public)
			if !slices.Contains(out, u) {
				out = append(out, u)
			}
		}
	}
	return out
}
