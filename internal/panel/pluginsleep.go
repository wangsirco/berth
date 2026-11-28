package panel

// Plugins sleep when nobody uses them (插件休眠): each plugin runs "sleep" (default: stopped
// after N idle minutes, woken by the first request to its page or an event for it), "always"
// (a plugin that works in the background says so in its manifest: keep_running) or "off".
// Pages and events reach plugins through the panel, so the panel knows when one is used.

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
)

const defaultIdleMinutes = 15

var pluginUse = struct {
	sync.Mutex
	last   map[string]time.Time
	asleep map[string]bool
	waking map[string]*sync.Mutex
}{last: map[string]time.Time{}, asleep: map[string]bool{}, waking: map[string]*sync.Mutex{}}

// pluginRun: how a plugin runs and after how many idle minutes it sleeps
func (a *App) pluginRun(id string) (mode string, idle int) {
	mode = a.setting("plugin.run." + id)
	if mode == "" {
		mode = "sleep"
		if _, _, _, m, _ := a.pluginRow(id); m != nil && (m.Runtime.KeepRunning || m.Webhook != "") {
			mode = "always" // works in the background, or listens for events
		}
	}
	idle, _ = strconv.Atoi(a.setting("plugin.idle." + id))
	if idle <= 0 {
		idle = defaultIdleMinutes
	}
	return mode, idle
}

func pluginTouch(id string) {
	pluginUse.Lock()
	pluginUse.last[id] = time.Now()
	pluginUse.Unlock()
}

func pluginAsleep(id string) bool {
	pluginUse.Lock()
	defer pluginUse.Unlock()
	return pluginUse.asleep[id]
}

// pluginPower starts or stops a plugin without a change record (sleeping is not a change)
func (a *App) pluginPower(ctx context.Context, id string, on bool) error {
	kind, _, _, _, _ := a.pluginRow(id)
	act := map[bool]string{true: "start", false: "stop"}[on]
	if kind == "native" {
		return a.call(ctx, "local", "POST", "/v1/system/services/berth-plugin-"+id+".service/"+act, nil, nil)
	}
	var ctrs []struct {
		ID      string `json:"id"`
		Project string `json:"project"`
	}
	if err := a.call(ctx, "local", "GET", "/v1/docker/containers", nil, &ctrs); err != nil {
		return err
	}
	for _, c := range ctrs {
		if c.Project == "ext-"+id {
			if err := a.call(ctx, "local", "POST", "/v1/docker/containers/"+c.ID+"/"+act, map[string]bool{"force": true}, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

// pluginWake: a sleeping plugin is started and its page waited for (up to 20 s)
func (a *App) pluginWake(ctx context.Context, id string, port int) {
	pluginTouch(id)
	if !pluginAsleep(id) {
		return
	}
	pluginUse.Lock()
	mu := pluginUse.waking[id]
	if mu == nil {
		mu = &sync.Mutex{}
		pluginUse.waking[id] = mu
	}
	pluginUse.Unlock()
	mu.Lock() // one wake at a time; the others wait for it
	defer mu.Unlock()
	if !pluginAsleep(id) {
		return
	}
	if err := a.pluginPower(ctx, id, true); err != nil {
		return
	}
	for i := 0; i < 40 && port > 0; i++ {
		if c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 300*time.Millisecond); err == nil {
			c.Close()
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	pluginUse.Lock()
	pluginUse.asleep[id] = false
	pluginUse.Unlock()
}

// pluginSleepLoop: every minute, idle plugins go to sleep; "off" ones stop; "always" ones the
// loop had put to sleep start again
func (a *App) pluginSleepLoop(ctx context.Context) {
	start := time.Now()
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for _, e := range a.extensions() {
			kind, _, _, _, _ := a.pluginRow(e.ID)
			if kind != "native" && kind != "container" {
				continue
			}
			mode, idle := a.pluginRun(e.ID)
			pluginUse.Lock()
			last, asleep := pluginUse.last[e.ID], pluginUse.asleep[e.ID]
			pluginUse.Unlock()
			if last.IsZero() {
				last = start
			}
			c, cancel := context.WithTimeout(ctx, 30*time.Second)
			switch {
			case (mode == "sleep" && time.Since(last) > time.Duration(idle)*time.Minute || mode == "off") && !asleep:
				if a.pluginPower(c, e.ID, false) == nil {
					pluginUse.Lock()
					pluginUse.asleep[e.ID] = true
					pluginUse.Unlock()
				}
			case mode == "always" && asleep:
				if a.pluginPower(c, e.ID, true) == nil {
					pluginUse.Lock()
					pluginUse.asleep[e.ID] = false
					pluginUse.Unlock()
				}
			}
			cancel()
		}
	}
}

func init() {
	startHooks = append(startHooks, func(a *App, ctx context.Context) { go a.pluginSleepLoop(ctx) })
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/plugins/{id}/run", a.authed("extensions.use", func(w http.ResponseWriter, r *http.Request) {
			id := r.PathValue("id")
			mode, idle := a.pluginRun(id)
			writeJSON(w, 200, map[string]any{"mode": mode, "idle_minutes": idle, "asleep": pluginAsleep(id)})
		}))
	})
	change.Register(change.Kind{
		Name: "plugin.run", Perm: "extensions.manage", Scope: "settings:write", Title: "kind.plugin.run", CLI: "berth plugin run {{.id}} {{.mode}}",
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "string"}, "mode": {Type: "string", Enum: []string{"sleep", "always", "off"}},
			"idle_minutes": {Type: "integer", Desc: "sleep after this many idle minutes (1–1440)"}}, Required: []string{"id", "mode"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p struct {
				ID          string
				Mode        string
				IdleMinutes int `json:"idle_minutes"`
			}
			json.Unmarshal(raw, &p)
			if _, ok := svc(env).extension(p.ID); !ok {
				return change.Plan{}, errs.New(404, "ext.not_found")
			}
			if p.IdleMinutes < 0 || p.IdleMinutes > 1440 {
				return change.Plan{}, errs.New(400, "plugin.bad_idle")
			}
			return change.Plan{Summary: "plan.plugin.run_" + p.Mode, SummaryP: map[string]any{"name": p.ID, "minutes": max(p.IdleMinutes, defaultIdleMinutes*boolInt(p.IdleMinutes == 0))}, Risk: change.RiskLow, Undoable: true}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct {
				ID          string
				Mode        string
				IdleMinutes int `json:"idle_minutes"`
			}
			json.Unmarshal(raw, &p)
			oldMode, oldIdle := a.pluginRun(p.ID)
			a.setSetting("plugin.run."+p.ID, p.Mode)
			if p.IdleMinutes > 0 {
				a.setSetting("plugin.idle."+p.ID, strconv.Itoa(p.IdleMinutes))
			}
			pluginTouch(p.ID)
			if p.Mode != "off" && pluginAsleep(p.ID) {
				if e, ok := a.extension(p.ID); ok {
					a.pluginWake(env.Ctx, p.ID, e.Port)
				}
			}
			u, _ := json.Marshal(map[string]any{"id": p.ID, "mode": oldMode, "idle_minutes": oldIdle})
			return nil, &change.UndoRecipe{Kind: "plugin.run", Params: u}, nil
		},
	})
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
