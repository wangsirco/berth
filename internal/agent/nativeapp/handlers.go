package nativeapp

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/wangsirco/berth/internal/agent"
	"github.com/wangsirco/berth/internal/errs"
)

func Register(s *agent.Server) {
	s.Handle("GET /v1/native-apps", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		agent.WriteJSON(w, 200, map[string]any{"items": List(r.Context())})
	})
	stream := func(path string, fn func(ctx context.Context, body []byte, log func(string)) error) {
		s.Handle("POST "+path, func(w http.ResponseWriter, r *http.Request, body []byte) {
			st := agent.NewStream(w)
			log := func(l string) { st.Send(map[string]string{"l": l}) }
			err := fn(r.Context(), body, log)
			if err != nil {
				err = errs.New(400, "native.failed", "detail", err.Error())
			}
			st.End(err)
		})
	}
	stream("/v1/native-apps/install", func(ctx context.Context, body []byte, log func(string)) error {
		var s Spec
		json.Unmarshal(body, &s)
		return Install(ctx, s, log)
	})
	stream("/v1/native-apps/remove", func(ctx context.Context, body []byte, log func(string)) error {
		var p struct {
			ID       string `json:"id"`
			KeepData bool   `json:"keep_data"`
		}
		json.Unmarshal(body, &p)
		return Remove(ctx, p.ID, p.KeepData, log)
	})
	stream("/v1/native-apps/rollback", func(ctx context.Context, body []byte, log func(string)) error {
		var p struct{ ID string }
		json.Unmarshal(body, &p)
		return Rollback(ctx, p.ID, log)
	})
	s.Handle("POST /v1/native-apps/power", func(w http.ResponseWriter, r *http.Request, body []byte) {
		var p struct{ ID, Action string }
		json.Unmarshal(body, &p)
		if !idRe.MatchString(p.ID) || (p.Action != "start" && p.Action != "stop" && p.Action != "restart") {
			agent.WriteJSON(w, 400, map[string]string{"error": "bad request"})
			return
		}
		out, err := run(r.Context(), "systemctl", p.Action, Unit(p.ID))
		if err != nil {
			agent.WriteJSON(w, 500, map[string]string{"error": out})
			return
		}
		agent.WriteJSON(w, 200, map[string]bool{"ok": true})
	})
}
