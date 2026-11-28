package panel

// The server's downloader (离线下载): links, magnets and torrents downloaded by the server
// itself (aria2, see internal/agent/downloader) into a chosen folder; when one finishes it gets
// the owner and permissions asked for, and optionally is unpacked and scanned for viruses.
// Thunder, FlashGet and QQ links are only ordinary links wrapped once: unwrapped here.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
	"github.com/wangsirco/berth/internal/sign"
)

const ariaURL = "http://127.0.0.1:6800/jsonrpc"

func (a *App) ariaSecret() string {
	enc, _ := base64.StdEncoding.DecodeString(a.setting("downloader.secret"))
	if b, err := a.open(enc); err == nil {
		return string(b)
	}
	return ""
}

// aria calls aria2's JSON-RPC (only on this machine)
func (a *App) aria(ctx context.Context, method string, out any, params ...any) error {
	sec := a.ariaSecret()
	if sec == "" {
		return errs.New(409, "download.not_setup")
	}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "berth", "method": method, "params": append([]any{"token:" + sec}, params...)})
	req, _ := http.NewRequestWithContext(ctx, "POST", ariaURL, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return errs.New(502, "download.not_running")
	}
	defer resp.Body.Close()
	var r struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	json.NewDecoder(resp.Body).Decode(&r)
	if r.Error != nil {
		return errs.New(400, "download.aria_error", "detail", r.Error.Message)
	}
	if out != nil {
		return json.Unmarshal(r.Result, out)
	}
	return nil
}

var wrapped = regexp.MustCompile(`(?i)^(thunder|flashget|qqdl)://([A-Za-z0-9+/=_-]+)`)

// unwrapLink: thunder://, flashget:// and qqdl:// links are base64 around a normal link
func unwrapLink(u string) string {
	u = strings.TrimSpace(u)
	m := wrapped.FindStringSubmatch(u)
	if m == nil {
		return u
	}
	raw := m[2]
	b, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		b, err = base64.URLEncoding.DecodeString(raw)
		if err != nil {
			return u
		}
	}
	s := string(b)
	switch strings.ToLower(m[1]) {
	case "thunder":
		s = strings.TrimSuffix(strings.TrimPrefix(s, "AA"), "ZZ")
	case "flashget":
		s = strings.TrimSuffix(strings.TrimPrefix(s, "[FLASHGET]"), "[FLASHGET]")
	}
	return strings.TrimSpace(s)
}

type ariaTask struct {
	GID             string `json:"gid"`
	Status          string `json:"status"` // active | waiting | paused | error | complete | removed
	TotalLength     string `json:"totalLength"`
	CompletedLength string `json:"completedLength"`
	DownloadSpeed   string `json:"downloadSpeed"`
	UploadSpeed     string `json:"uploadSpeed"`
	Connections     string `json:"connections"`
	NumSeeders      string `json:"numSeeders"`
	ErrorMessage    string `json:"errorMessage"`
	Dir             string `json:"dir"`
	Files           []struct {
		Path string `json:"path"`
		URIs []struct {
			URI string `json:"uri"`
		} `json:"uris"`
	} `json:"files"`
	BitTorrent *struct {
		Info *struct {
			Name string `json:"name"`
		} `json:"info"`
	} `json:"bittorrent,omitempty"`
	FollowedBy []string `json:"followedBy,omitempty"`
}

func (t ariaTask) name() string {
	if t.BitTorrent != nil && t.BitTorrent.Info != nil && t.BitTorrent.Info.Name != "" {
		return t.BitTorrent.Info.Name
	}
	if len(t.Files) > 0 && t.Files[0].Path != "" {
		return filepath.Base(t.Files[0].Path)
	}
	if len(t.Files) > 0 && len(t.Files[0].URIs) > 0 {
		return t.Files[0].URIs[0].URI
	}
	return t.GID
}

func (a *App) ariaTasks(ctx context.Context) ([]ariaTask, error) {
	keys := []string{"gid", "status", "totalLength", "completedLength", "downloadSpeed", "uploadSpeed", "connections", "numSeeders", "errorMessage", "dir", "files", "bittorrent", "followedBy"}
	var all []ariaTask
	var act, wait, stop []ariaTask
	if err := a.aria(ctx, "aria2.tellActive", &act, keys); err != nil {
		return nil, err
	}
	a.aria(ctx, "aria2.tellWaiting", &wait, 0, 200, keys)
	a.aria(ctx, "aria2.tellStopped", &stop, 0, 200, keys)
	all = append(append(append(all, act...), wait...), stop...)
	return all, nil
}

// downloadFinisher: finished downloads get their owner, permissions, unpacking and scan
func (a *App) downloadFinisher(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if a.ariaSecret() == "" {
			continue
		}
		c, cancel := context.WithTimeout(ctx, 20*time.Second)
		var stop []ariaTask
		err := a.aria(c, "aria2.tellStopped", &stop, 0, 200, []string{"gid", "status", "files", "dir", "followedBy", "bittorrent"})
		cancel()
		if err != nil {
			continue
		}
		for _, tk := range stop {
			if tk.Status != "complete" || len(tk.FollowedBy) > 0 { // a torrent file leads to the real download
				continue
			}
			var dir, owner, grp, mode string
			var extract, scan int
			if a.db.QueryRow(`SELECT dir, owner, grp, mode, extract, scan FROM downloads WHERE gid=? AND done=0`, tk.GID).Scan(&dir, &owner, &grp, &mode, &extract, &scan) != nil {
				continue
			}
			var paths []string
			for _, f := range tk.Files {
				if f.Path != "" && strings.HasPrefix(f.Path, dir) {
					paths = append(paths, f.Path)
				}
			}
			if tk.BitTorrent != nil && tk.BitTorrent.Info != nil && tk.BitTorrent.Info.Name != "" {
				paths = []string{filepath.Join(dir, tk.BitTorrent.Info.Name)}
			}
			fc, cancel := context.WithTimeout(ctx, 2*time.Minute)
			a.call(fc, "local", "POST", "/v1/downloader/finish", map[string]any{"paths": paths, "owner": owner, "group": grp, "mode": mode}, nil)
			if extract == 1 {
				for _, p := range paths {
					if regexp.MustCompile(`(?i)\.(zip|tar|tar\.gz|tgz|tar\.xz|tar\.bz2|7z|rar)$`).MatchString(p) {
						if ag, err := a.agent("local"); err == nil {
							if rc, err := ag.Stream(fc, "POST", "/v1/files/extract", map[string]any{"root": "/", "path": p, "dest": filepath.Dir(p)}); err == nil {
								io.Copy(io.Discard, rc)
								rc.Close()
							}
						}
					}
				}
			}
			cancel()
			if scan == 1 && len(paths) > 0 {
				raw, _ := json.Marshal(map[string]any{"paths": paths})
				go func() {
					sc, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
					defer cancel()
					if _, err := a.pipe.Run(sc, change.Actor{Type: "system", ID: "downloader", Name: "Berth", Via: "system", IP: "127.0.0.1"}, "local", "av.scan", raw); err != nil {
						log.Printf("download scan: %v", err)
					}
				}()
			}
			a.db.Exec(`UPDATE downloads SET done=1 WHERE gid=?`, tk.GID)
		}
	}
}

func init() {
	startHooks = append(startHooks, func(a *App, ctx context.Context) { go a.downloadFinisher(ctx) })
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/downloads", a.authed("files.write", func(w http.ResponseWriter, r *http.Request) {
			var st map[string]any
			a.call(r.Context(), "local", "GET", "/v1/downloader", nil, &st)
			type view struct {
				ariaTask
				Name   string `json:"name"`
				Owner  string `json:"owner,omitempty"`
				Mode   string `json:"mode,omitempty"`
				By     string `json:"added_by,omitempty"`
				At     int64  `json:"added_at,omitempty"`
				Done   bool   `json:"finished,omitempty"`
				Source string `json:"source,omitempty"`
			}
			out := []view{}
			var err error
			if a.ariaSecret() != "" {
				var tasks []ariaTask
				tasks, err = a.ariaTasks(r.Context())
				for _, t := range tasks {
					v := view{ariaTask: t, Name: t.name()}
					var done int
					a.db.QueryRow(`SELECT owner, mode, added_by, added_at, done, source FROM downloads WHERE gid=?`, t.GID).Scan(&v.Owner, &v.Mode, &v.By, &v.At, &done, &v.Source)
					v.Done = done == 1
					out = append(out, v)
				}
			}
			res := map[string]any{"status": st, "tasks": out, "ready": a.ariaSecret() != "" && err == nil}
			if err != nil {
				res["error"] = errs.From(err).Code
			}
			writeJSON(w, 200, res)
		}))
	})

	reg := func(k change.Kind) {
		k.Perm, k.Scope, k.Title = "files.write", "files:write", "kind."+k.Name
		change.Register(k)
	}
	reg(change.Kind{Name: "download.setup", CLI: "berth download setup", Heavy: true,
		Params: change.ParamSchema{Props: map[string]change.Prop{"seed_ratio": {Type: "string", Desc: "BT: share back this much after finishing (0 = stop at once)"}}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			if env.Host != "local" {
				return change.Plan{}, errs.New(400, "download.local_only")
			}
			return change.Plan{Summary: "plan.download.setup", Risk: change.RiskLow,
				Commands: []string{"install aria2 (system package)", "berth-downloader.service as user berth-dl, RPC on 127.0.0.1:6800 with a secret", "writes only folders downloads are sent to"}}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct {
				SeedRatio string `json:"seed_ratio"`
			}
			json.Unmarshal(raw, &p)
			sec := a.ariaSecret()
			if sec == "" {
				sec = sign.RandomHex(24)
			}
			if err := agentOp(env, "/v1/downloader/setup", map[string]string{"secret": sec, "seed_ratio": p.SeedRatio}); err != nil {
				return nil, nil, err
			}
			enc, err := a.seal([]byte(sec))
			if err != nil {
				return nil, nil, err
			}
			a.setSetting("downloader.secret", base64.StdEncoding.EncodeToString(enc))
			return nil, nil, nil
		}})
	addProps := map[string]change.Prop{"urls": {Type: "array", Desc: "http(s), ftp, sftp, magnet, thunder:// … one per item"}, "torrent": {Type: "string", Desc: "a .torrent file, base64"},
		"dir": {Type: "string"}, "owner": {Type: "string"}, "group": {Type: "string"}, "mode": {Type: "string", Desc: "e.g. 755 (applied when finished)"},
		"extract": {Type: "boolean"}, "scan": {Type: "boolean"}, "limit_kbps": {Type: "integer"}, "seed": {Type: "boolean"}}
	reg(change.Kind{Name: "download.add", CLI: "berth download add", Params: change.ParamSchema{Props: addProps, Required: []string{"dir"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p struct {
				URLs    []string
				Torrent string
				Dir     string
			}
			json.Unmarshal(raw, &p)
			if env.Host != "local" {
				return change.Plan{}, errs.New(400, "download.local_only")
			}
			if len(p.URLs) == 0 && p.Torrent == "" {
				return change.Plan{}, errs.New(400, "download.nothing")
			}
			var cmds []string
			for _, u := range p.URLs {
				u2 := unwrapLink(u)
				if strings.HasPrefix(strings.ToLower(u2), "ed2k://") {
					return change.Plan{}, errs.New(400, "download.ed2k")
				}
				cmds = append(cmds, "download "+u2)
			}
			if p.Torrent != "" {
				cmds = append(cmds, "download the torrent's files")
			}
			cmds = append(cmds, "into "+filepath.Clean(p.Dir))
			return change.Plan{Summary: "plan.download.add", SummaryP: map[string]any{"n": len(p.URLs) + boolInt(p.Torrent != ""), "dir": filepath.Clean(p.Dir)}, Risk: change.RiskLow, Commands: cmds}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct {
				URLs                    []string
				Torrent                 string
				Dir, Owner, Group, Mode string
				Extract, Scan, Seed     bool
				LimitKbps               int `json:"limit_kbps"`
			}
			json.Unmarshal(raw, &p)
			p.Dir = filepath.Clean(p.Dir)
			if err := a.call(env.Ctx, "local", "POST", "/v1/downloader/grant", map[string]string{"dir": p.Dir}, nil); err != nil {
				return nil, nil, err
			}
			opts := map[string]string{"dir": p.Dir}
			if p.LimitKbps > 0 {
				opts["max-download-limit"] = strconv.Itoa(p.LimitKbps) + "K"
			}
			if !p.Seed {
				opts["seed-time"] = "0"
			}
			var gids []string
			add := func(method string, arg any, src string) error {
				var gid string
				if err := a.aria(env.Ctx, method, &gid, arg, opts); err != nil {
					return err
				}
				gids = append(gids, gid)
				a.db.Exec(`INSERT OR REPLACE INTO downloads(gid, host, dir, owner, grp, mode, extract, scan, source, added_by, added_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
					gid, "local", p.Dir, p.Owner, p.Group, p.Mode, boolInt(p.Extract), boolInt(p.Scan), src, env.ActorName, time.Now().Unix())
				return nil
			}
			for _, u := range p.URLs {
				u2 := unwrapLink(u)
				if u2 == "" {
					continue
				}
				if err := add("aria2.addUri", []string{u2}, u2); err != nil {
					return nil, nil, err
				}
			}
			if p.Torrent != "" {
				if _, err := base64.StdEncoding.DecodeString(p.Torrent); err != nil {
					return nil, nil, errs.New(400, "download.bad_torrent")
				}
				if err := a.aria(env.Ctx, "aria2.addTorrent", nil, p.Torrent, []string{}, opts); err != nil {
					return nil, nil, err
				}
			}
			return map[string]any{"gids": gids}, nil, nil
		}})
	reg(change.Kind{Name: "download.control", CLI: "berth download {{.action}} {{.gid}}",
		Params: change.ParamSchema{Props: map[string]change.Prop{"gid": {Type: "string"}, "action": {Type: "string", Enum: []string{"pause", "resume", "remove", "clear"}}}, Required: []string{"action"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p struct{ GID, Action string }
			json.Unmarshal(raw, &p)
			return change.Plan{Summary: "plan.download." + p.Action, SummaryP: map[string]any{"gid": p.GID}, Risk: change.RiskLow}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ GID, Action string }
			json.Unmarshal(raw, &p)
			var err error
			switch p.Action {
			case "pause":
				err = a.aria(env.Ctx, "aria2.pause", nil, p.GID)
			case "resume":
				err = a.aria(env.Ctx, "aria2.unpause", nil, p.GID)
			case "remove": // the task goes; what was downloaded stays
				if e := a.aria(env.Ctx, "aria2.remove", nil, p.GID); e != nil {
					a.aria(env.Ctx, "aria2.removeDownloadResult", nil, p.GID)
				}
			case "clear":
				err = a.aria(env.Ctx, "aria2.purgeDownloadResult", nil)
			}
			return nil, nil, err
		}})
}
