package shares

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/wangsirco/berth/internal/agent"
	"github.com/wangsirco/berth/internal/errs"
)

func Register(s *agent.Server) {
	s.Handle("GET /v1/shares/smb", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		agent.WriteJSON(w, 200, Status(r.Context()))
	})
	stream := func(path string, fn func(ctx context.Context, body []byte, log func(string)) error) {
		s.Handle("POST "+path, func(w http.ResponseWriter, r *http.Request, body []byte) {
			st := agent.NewStream(w)
			log := func(l string) { st.Send(map[string]string{"l": l}) }
			err := fn(r.Context(), body, log)
			if err != nil {
				err = errs.New(400, "shares.failed", "detail", err.Error())
			}
			st.End(err)
		})
	}
	stream("/v1/shares/smb/apply", func(ctx context.Context, body []byte, log func(string)) error {
		var p struct {
			Shares []SMBShare `json:"shares"`
			Users  []SMBUser  `json:"users"`
		}
		json.Unmarshal(body, &p)
		return ApplySMB(ctx, p.Shares, p.Users, log)
	})
	stream("/v1/shares/smb/user-remove", func(ctx context.Context, body []byte, log func(string)) error {
		var p struct{ Name string }
		json.Unmarshal(body, &p)
		return RemoveUser(ctx, p.Name)
	})
	stream("/v1/shares/webdav/apply", func(ctx context.Context, body []byte, log func(string)) error {
		var p DAVShare
		json.Unmarshal(body, &p)
		return ApplyDAV(ctx, p, log)
	})
	stream("/v1/shares/webdav/remove", func(ctx context.Context, body []byte, log func(string)) error {
		var p struct{ Name, Path string }
		json.Unmarshal(body, &p)
		return RemoveDAV(ctx, p.Name, p.Path)
	})
}
