package panel

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/wangsirco/berth/internal/errs"
)

// The home page each person arranges for themselves: which widgets, in what order and size,
// the pages they starred and the shortcuts they added. Kept on the server so it follows them
// to every browser; the panel does not read inside it beyond checking it is JSON and small.
func init() {
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/me/home", a.authed("", a.handleHomeGet))
		mux.HandleFunc("PUT /api/v1/me/home", a.authed("", a.handleHomePut))
	})
}

func homeKey(uid int64) string { return "home." + strconv.FormatInt(uid, 10) }

func (a *App) handleHomeGet(w http.ResponseWriter, r *http.Request) {
	v := a.setting(homeKey(currentUser(r).ID))
	if v == "" {
		writeJSON(w, 200, map[string]any{"layout": nil})
		return
	}
	writeJSON(w, 200, map[string]json.RawMessage{"layout": json.RawMessage(v)})
}

func (a *App) handleHomePut(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Layout json.RawMessage `json:"layout"`
	}
	if err := readJSON(r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(in.Layout) > 64<<10 {
		a.fail(w, r, errs.New(413, "params.too_large"))
		return
	}
	v := ""
	if len(in.Layout) > 0 && string(in.Layout) != "null" {
		var probe map[string]any
		if json.Unmarshal(in.Layout, &probe) != nil {
			a.fail(w, r, errs.New(400, "params.invalid_json"))
			return
		}
		v = string(in.Layout)
	}
	if err := a.setSetting(homeKey(currentUser(r).ID), v); err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
