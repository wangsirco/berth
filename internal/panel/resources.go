package panel

// Resource monitor (资源监视器): memory and CPU by who uses them, like macOS's Activity Monitor
// — panel services, panel extensions, plugins, my apps, sites and projects, virtual machines,
// the system (each common service with a line on what it does) and the rest.

import (
	"net/http"
	"sort"
	"strings"

	"github.com/wangsirco/berth/internal/nativeapp"
)

type resItem struct {
	ID      string  `json:"id"`             // what an action needs (unit, project, app id, guest)
	Name    string  `json:"name"`           // shown
	Desc    string  `json:"desc,omitempty"` // i18n key of the one-line explanation
	Kind    string  `json:"kind"`           // unit | container | guest
	Mem     int64   `json:"mem"`
	CPU     float64 `json:"cpu"`
	Tasks   int64   `json:"tasks"`
	Paused  bool    `json:"paused,omitempty"`
	Stop    string  `json:"stop"` // can | no (not advised) | never
	Restart bool    `json:"restart,omitempty"`
	Page    string  `json:"page,omitempty"` // where it is managed
}

type resGroup struct {
	Key   string    `json:"key"`
	Mem   int64     `json:"mem"`
	CPU   float64   `json:"cpu"`
	Items []resItem `json:"items"`
}

// systemUnits: common system services and what they do (i18n res.sys.<key>)
var systemUnits = map[string]string{
	"sshd": "sshd", "NetworkManager": "nm", "systemd-journald": "journald", "systemd-logind": "logind", "systemd-resolved": "resolved",
	"systemd-udevd": "udevd", "firewalld": "firewalld", "avahi-daemon": "avahi", "chronyd": "chronyd", "dbus-broker": "dbus", "dbus": "dbus",
	"polkit": "polkit", "docker": "docker", "containerd": "containerd", "incus": "incus", "auditd": "auditd", "udisks2": "udisks",
	"tuned": "tuned", "rsyslog": "rsyslog", "crond": "crond", "smartd": "smartd", "upower": "upower", "tailscaled": "tailscaled",
	"systemd-oomd": "oomd", "irqbalance": "irqbalance", "gssproxy": "gssproxy", "sssd": "sssd", "ModemManager": "modem",
	"bluetooth": "bluetooth", "cups": "cups", "smb": "smb", "nmb": "smb", "lxcfs": "lxcfs", "systemd-homed": "homed",
	"systemd-userdbd": "userdbd", "rtkit-daemon": "rtkit", "abrtd": "abrt", "accounts-daemon": "accounts", "switcheroo-control": "switcheroo",
	"fwupd": "fwupd", "packagekit": "packagekit", "mariadb": "mariadb", "postgresql": "postgresql", "redis": "redis", "valkey": "redis",
}

func init() {
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/hosts/{host}/resources", a.authed("system.view", func(w http.ResponseWriter, r *http.Request) {
			host := r.PathValue("host")
			var raw struct {
				Cores    int   `json:"cores"`
				MemTotal int64 `json:"mem_total"`
				MemUsed  int64 `json:"mem_used"`
				MemCache int64 `json:"mem_cache"`
				Entries  []struct {
					Kind   string  `json:"kind"`
					Name   string  `json:"name"`
					Mem    int64   `json:"mem"`
					CPU    float64 `json:"cpu"`
					Tasks  int64   `json:"tasks"`
					Paused bool    `json:"paused"`
				} `json:"entries"`
			}
			if err := a.call(r.Context(), host, "GET", "/v1/system/resources", nil, &raw); err != nil {
				a.fail(w, r, err)
				return
			}
			var ctrs []struct {
				ID      string `json:"id"`
				Name    string `json:"name"`
				Project string `json:"project"`
			}
			a.call(r.Context(), host, "GET", "/v1/docker/containers", nil, &ctrs)
			groups := map[string]*resGroup{}
			add := func(g string, it resItem) {
				if groups[g] == nil {
					groups[g] = &resGroup{Key: g, Items: []resItem{}}
				}
				// containers of one project become one line
				for i := range groups[g].Items {
					x := &groups[g].Items[i]
					if x.ID == it.ID && x.Kind == it.Kind {
						x.Mem += it.Mem
						x.CPU += it.CPU
						x.Tasks += it.Tasks
						return
					}
				}
				groups[g].Items = append(groups[g].Items, it)
			}
			for _, e := range raw.Entries {
				it := resItem{Kind: e.Kind, Mem: e.Mem, CPU: e.CPU, Tasks: e.Tasks, Paused: e.Paused, Stop: "no"}
				switch e.Kind {
				case "container":
					name, project := e.Name[:min(12, len(e.Name))], ""
					for _, c := range ctrs {
						if strings.HasPrefix(c.ID, e.Name) || strings.HasPrefix(e.Name, c.ID) {
							name, project = c.Name, c.Project
						}
					}
					if s := panelServiceOf("", project); s != nil {
						it.ID, it.Name, it.Desc, it.Page = s.Project, "panelsvc."+s.Key, "panelsvc."+s.Key+"_d", s.Page
						if s.Group == "core" {
							it.Stop, it.Restart = "never", true
							add("core", it)
						} else {
							it.Stop = "can"
							add("extension", it)
						}
						continue
					}
					if len(project) > 4 && project[:4] == "ext-" { // a container plugin
						it.ID, it.Name, it.Stop, it.Page, it.Paused = project, project[4:], "can", "plugins", it.Paused || pluginAsleep(project[4:])
						add("plugins", it)
						continue
					}
					it.ID, it.Name, it.Stop, it.Page = firstNonEmpty(project, name), firstNonEmpty(project, name), "can", "containers"
					add("apps", it)
				case "guest":
					it.ID, it.Name, it.Stop, it.Page = e.Name, e.Name, "can", "vms"
					add("vms", it)
				case "user":
					it.ID, it.Name, it.Desc = "user.slice", "res.user", "res.user_d"
					add("system", it)
				default: // a systemd unit
					u := e.Name
					base := strings.TrimSuffix(u, ".service")
					it.ID, it.Name = u, base
					switch {
					case panelServiceOf(u, "") != nil:
						s := panelServiceOf(u, "")
						it.Name, it.Desc, it.Stop, it.Restart = "panelsvc."+s.Key, "panelsvc."+s.Key+"_d", "never", true
						add("core", it)
					case strings.HasPrefix(base, "berth-plugin-"):
						it.Name, it.Stop, it.Page = strings.TrimPrefix(base, "berth-plugin-"), "can", "plugins"
						add("plugins", it)
					case strings.HasPrefix(base, "berth-native-"):
						id := strings.TrimPrefix(base, "berth-native-")
						it.ID, it.Name, it.Stop, it.Page = id, id, "can", "store/app/"+id
						if m, ok := nativeapp.Get(id); ok {
							it.Name = m.Name
						}
						add("apps", it)
					case strings.HasPrefix(base, "berth-php-"), strings.HasPrefix(base, "berth-proj-"), strings.HasPrefix(base, "berth-app-"):
						it.Stop, it.Page = "can", "sites"
						if strings.HasPrefix(base, "berth-app-") || strings.HasPrefix(base, "berth-proj-") {
							it.Page = "projects"
						}
						add("sites", it)
					default:
						key := systemUnits[strings.SplitN(base, "@", 2)[0]]
						if key != "" {
							it.Desc = "res.sys." + key
						}
						add("system", it)
					}
				}
			}
			order := []string{"core", "extension", "plugins", "apps", "sites", "vms", "system"}
			out := []resGroup{}
			var counted int64
			for _, k := range order {
				g := groups[k]
				if g == nil {
					continue
				}
				sort.Slice(g.Items, func(i, j int) bool { return g.Items[i].Mem > g.Items[j].Mem })
				for _, it := range g.Items {
					g.Mem += it.Mem
					g.CPU += it.CPU
				}
				counted += g.Mem
				out = append(out, *g)
			}
			writeJSON(w, 200, map[string]any{"cores": raw.Cores, "mem_total": raw.MemTotal, "mem_used": raw.MemUsed, "mem_cache": raw.MemCache,
				"mem_other": max(0, raw.MemUsed-counted), "groups": out})
		}))
	})
}
