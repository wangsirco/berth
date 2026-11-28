package panel

// Share links, second round: a download page or a direct link (resumable, multi-threaded:
// HTTP ranges, so browsers, IDM, Thunder, Motrix, aria2, wget all work), a .torrent with the
// link as its web seed, upload links (people send files into a folder without seeing it),
// a speed limit, a note when someone downloads, and a record of every download for the
// statistics: who (address, country, client), how much, how long, and whether the address
// looks clean.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
	"github.com/wangsirco/berth/internal/panel/notify"
)

const shareForever = 87600 // hours (ten years)

type shareParams struct {
	Path     string
	Hours    int
	Max      int `json:"max_downloads"`
	Password string
	Mode     string
	Kind     string
	RateKbps int `json:"rate_kbps"`
	Notify   bool
	Base     string
	MaxMB    int `json:"max_mb"`
}

// shareBase: which address the link starts with — the LAN name keeps a link inside the house
func (a *App) shareBase(which string) string {
	switch which {
	case "lan":
		if n := a.mainLAN(); n != "" {
			return a.nameURL(n)
		}
	case "public":
		if n := a.mainPublic(); n != "" {
			return a.nameURL(n)
		}
	}
	return a.publicURL()
}

// clientOf: which program downloads (from its User-Agent)
var clients = []struct {
	name string
	re   *regexp.Regexp
}{
	{"aria2", regexp.MustCompile(`(?i)aria2`)}, {"curl", regexp.MustCompile(`(?i)^curl/`)}, {"wget", regexp.MustCompile(`(?i)wget`)},
	{"thunder", regexp.MustCompile(`(?i)thunder|xunlei|xl\b`)}, {"idm", regexp.MustCompile(`(?i)internet download manager|\bidm\b`)},
	{"motrix", regexp.MustCompile(`(?i)motrix`)}, {"bt", regexp.MustCompile(`(?i)transmission|qbittorrent|libtorrent|utorrent|bittorrent|deluge|bitcomet`)},
	{"python", regexp.MustCompile(`(?i)python|requests/`)}, {"go", regexp.MustCompile(`(?i)go-http-client`)}, {"bot", regexp.MustCompile(`(?i)bot|crawler|spider|preview`)},
	{"edge", regexp.MustCompile(`Edg/`)}, {"chrome", regexp.MustCompile(`Chrome/`)}, {"safari", regexp.MustCompile(`Safari/`)}, {"firefox", regexp.MustCompile(`Firefox/`)},
}

func clientOf(ua string) string {
	for _, c := range clients {
		if c.re.MatchString(ua) {
			return c.name
		}
	}
	if ua == "" {
		return "unknown"
	}
	return "other"
}

// shareHit records one download or upload (country looked up afterwards, locally)
func (a *App) shareHit(s share, r *http.Request, bytes int64, started time.Time, status, name string) {
	ip := a.clientIP(r)
	ua := r.UserAgent()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		country := a.countryOf(ctx, ip)
		a.db.Exec(`INSERT INTO share_hits(share_id, at, ip, country, ua, client, bytes, ms, status, name) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			s.ID, started.Unix(), ip, country, ua, clientOf(ua), bytes, time.Since(started).Milliseconds(), status, name)
		if s.Notify && (status == "done" || status == "upload") {
			a.notifyShare(s, ip, country, name, status)
		}
	}()
}

func (a *App) notifyShare(s share, ip, country, name, status string) {
	chans, err := a.channelsFor("shares", s.Host)
	if err != nil {
		return
	}
	for _, ch := range chans {
		if ch.UserID != s.byID {
			continue
		}
		key := map[bool]string{true: "notify.share_upload", false: "notify.share_download"}[status == "upload"]
		m := notify.Message{Title: T(ch.locale, key, map[string]any{"name": firstNonEmpty(name, path.Base(s.Path))}), Body: strings.TrimSpace(ip + " " + country),
			Severity: "info", Tag: "berth-share-" + s.ID, URL: a.publicURL() + "/" + s.Host + "/shares"}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		notify.Send(ctx, ch.cfg, a.vapid(), m)
		cancel()
	}
}

// throttled: at most kbps per download
type throttled struct {
	w     io.Writer
	kbps  int
	start time.Time
	n     int64
}

func (t *throttled) Write(p []byte) (int, error) {
	n, err := t.w.Write(p)
	t.n += int64(n)
	if t.kbps > 0 {
		want := time.Duration(float64(t.n) / float64(t.kbps*1024) * float64(time.Second))
		if d := want - time.Since(t.start); d > 0 {
			time.Sleep(d)
		}
	}
	return n, err
}

var rangeRe = regexp.MustCompile(`^bytes=(\d*)-(\d*)$`)

// serveShareFile: the file itself, whole or a range; counts a download when it starts at 0
func (a *App) serveShareFile(w http.ResponseWriter, r *http.Request, s share) {
	started := time.Now()
	var st struct {
		Size  int64 `json:"size"`
		Mtime int64 `json:"mtime"`
		Dir   bool  `json:"dir"`
	}
	if err := a.call(r.Context(), s.Host, "POST", "/v1/files/stat", map[string]string{"root": s.root, "path": s.Path}, &st); err != nil {
		http.Error(w, "file unavailable", 404)
		return
	}
	if st.Dir { // a folder: one zip, made as it is sent
		res, err := a.db.Exec(`UPDATE shares SET downloads=downloads+1 WHERE id=? AND (max_downloads=0 OR downloads<max_downloads) AND expires_at>? AND revoked_at=0`, s.ID, time.Now().Unix())
		if n, _ := res.RowsAffected(); err != nil || n == 0 {
			http.Error(w, "this link has expired", 404)
			return
		}
		ag, err := a.agent(s.Host)
		if err != nil {
			http.Error(w, "host offline", 502)
			return
		}
		rc, err := ag.Stream(r.Context(), "POST", "/v1/files/zip", map[string]any{"root": s.root, "paths": []string{s.Path}})
		if err != nil {
			http.Error(w, "folder unavailable", 404)
			return
		}
		defer rc.Close()
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(path.Base(s.Path)+".zip"))
		n, _ := io.Copy(&throttled{w: w, kbps: s.RateKbps, start: time.Now()}, rc)
		a.shareHit(s, r, n, started, "done", path.Base(s.Path)+".zip")
		return
	}
	off, length, partial := int64(0), st.Size, false
	if m := rangeRe.FindStringSubmatch(r.Header.Get("Range")); m != nil {
		a1, e1 := strconv.ParseInt(m[1], 10, 64)
		a2, e2 := strconv.ParseInt(m[2], 10, 64)
		switch {
		case e1 == nil && e2 == nil && a1 <= a2:
			off, length = a1, a2-a1+1
		case e1 == nil && m[2] == "":
			off, length = a1, st.Size-a1
		case m[1] == "" && e2 == nil:
			off, length = max(0, st.Size-a2), min(a2, st.Size)
		}
		if off >= st.Size && st.Size > 0 {
			w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(st.Size, 10))
			http.Error(w, "range", 416)
			return
		}
		length = min(length, st.Size-off)
		partial = true
	}
	if off == 0 { // a new download (not the next piece of one): counted, and limited
		res, err := a.db.Exec(`UPDATE shares SET downloads=downloads+1 WHERE id=? AND (max_downloads=0 OR downloads<max_downloads) AND expires_at>? AND revoked_at=0`, s.ID, time.Now().Unix())
		if n, _ := res.RowsAffected(); err != nil || n == 0 {
			http.Error(w, "this link has expired", 404)
			return
		}
	}
	ag, err := a.agent(s.Host)
	if err != nil {
		http.Error(w, "host offline", 502)
		return
	}
	rc, err := ag.Stream(r.Context(), "POST", "/v1/files/download", map[string]any{"root": s.root, "path": s.Path, "offset": off, "length": length})
	if err != nil {
		http.Error(w, "file unavailable", 404)
		return
	}
	defer rc.Close()
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(path.Base(s.Path)))
	h.Set("Accept-Ranges", "bytes")
	h.Set("Last-Modified", time.Unix(st.Mtime, 0).UTC().Format(http.TimeFormat))
	h.Set("Content-Length", strconv.FormatInt(length, 10))
	if partial {
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", off, off+length-1, st.Size))
		w.WriteHeader(206)
	}
	if r.Method == "HEAD" {
		return
	}
	t := &throttled{w: w, kbps: s.RateKbps, start: time.Now()}
	n, _ := io.Copy(t, rc)
	status := "done"
	if n < length {
		status = "partial"
	} else if partial && off > 0 {
		status = "part"
	}
	a.shareHit(s, r, n, started, status, path.Base(s.Path))
}

// handleShareDirect: GET /s/{id}/{name} — the link is the file (a password as ?pw= or HTTP Basic)
func (a *App) handleShareDirect(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	s, err := a.shareByID(r.PathValue("id"))
	if err != nil || !s.usable() || s.Kind != "download" {
		http.Error(w, "this link has expired", 404)
		return
	}
	if s.Password {
		pw := r.URL.Query().Get("pw")
		if _, p, ok := r.BasicAuth(); ok {
			pw = p
		}
		key := "share:" + a.clientIP(r)
		if a.limiter.blocked(key) || !checkPasswordHash(s.pwHash, pw) {
			a.limiter.record(key)
			a.shareHit(s, r, 0, time.Now(), "denied", "")
			w.Header().Set("WWW-Authenticate", `Basic realm="Berth"`)
			http.Error(w, "password", 401)
			return
		}
	}
	a.serveShareFile(w, r, s)
}

// ---- .torrent with an HTTP web seed (BEP 19): BT clients fetch from the link itself ----

func bencode(b *bytes.Buffer, v any) {
	switch x := v.(type) {
	case string:
		fmt.Fprintf(b, "%d:%s", len(x), x)
	case []byte:
		fmt.Fprintf(b, "%d:", len(x))
		b.Write(x)
	case int64:
		fmt.Fprintf(b, "i%de", x)
	case int:
		fmt.Fprintf(b, "i%de", x)
	case []any:
		b.WriteByte('l')
		for _, y := range x {
			bencode(b, y)
		}
		b.WriteByte('e')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteByte('d')
		for _, k := range keys {
			bencode(b, k)
			bencode(b, x[k])
		}
		b.WriteByte('e')
	}
}

func (a *App) handleShareTorrent(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSuffix(r.PathValue("id"), ".torrent")
	s, err := a.shareByID(id)
	if err != nil || !s.usable() || s.Kind != "download" || s.Password {
		http.Error(w, "no torrent for this link", 404)
		return
	}
	var st struct {
		Size int64 `json:"size"`
	}
	if err := a.call(r.Context(), s.Host, "POST", "/v1/files/stat", map[string]string{"root": s.root, "path": s.Path}, &st); err != nil {
		http.Error(w, "file unavailable", 404)
		return
	}
	piece := int64(256 << 10)
	for st.Size/piece > 1500 && piece < 16<<20 {
		piece *= 2
	}
	var pc struct {
		Pieces []byte `json:"pieces"`
	}
	key := fmt.Sprintf("share.pieces.%s.%d.%d", s.ID, st.Size, piece)
	if c := a.setting(key); c != "" {
		json.Unmarshal([]byte(c), &pc)
	} else {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
		defer cancel()
		if err := a.call(ctx, s.Host, "POST", "/v1/files/pieces", map[string]any{"root": s.root, "path": s.Path, "piece_len": piece}, &pc); err != nil {
			http.Error(w, "could not read the file", 502)
			return
		}
		b, _ := json.Marshal(pc)
		a.setSetting(key, string(b))
	}
	name := path.Base(s.Path)
	base := firstNonEmpty(s.Base, a.publicURL())
	var b bytes.Buffer
	bencode(&b, map[string]any{
		"created by": "Berth", "creation date": time.Now().Unix(),
		"url-list": []any{base + "/s/" + s.ID + "/" + url.PathEscape(name)},
		"info":     map[string]any{"name": name, "length": st.Size, "piece length": piece, "pieces": pc.Pieces},
	})
	w.Header().Set("Content-Type", "application/x-bittorrent")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name+".torrent"))
	w.Write(b.Bytes())
}

// ---- upload links ----

var inboxPage = `<!doctype html><html lang="%s"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>%s</title>
<style>body{font:15px system-ui,-apple-system,"PingFang SC",sans-serif;margin:0;display:grid;place-items:center;min-height:100vh;background:#f6f8fa;color:#1f2328}
@media(prefers-color-scheme:dark){body{background:#0d1117;color:#e6edf3}.c{background:#161b22!important;border-color:#30363d!important}input{background:#0d1117;color:#e6edf3;border-color:#30363d}}
.c{background:#fff;border:1px solid #d1d9e0;border-radius:12px;padding:28px;max-width:400px;width:calc(100%% - 48px)}h1{font-size:17px;margin:0 0 4px}p{color:#656d76;font-size:13px;margin:0 0 16px}
input{width:100%%;box-sizing:border-box;padding:8px 10px;border:1px solid #d1d9e0;border-radius:6px;font:inherit;margin-bottom:10px}
button{display:block;width:100%%;padding:9px;border:0;border-radius:6px;background:#0b6e66;color:#fff;font:inherit;cursor:pointer}.ok{color:#1a7f37}.e{color:#cf222e}</style>
<div class="c"><h1>%s</h1><p>%s</p>%s<form method="post" enctype="multipart/form-data">%s<input type="file" name="files" multiple required><button>%s</button></form></div></html>`

func (a *App) handleInbox(w http.ResponseWriter, r *http.Request, s share, lang string) {
	tr := func(k string, p map[string]any) string { return T(lang, "share."+k, p) }
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	pwField := ""
	if s.Password {
		pwField = `<input type="password" name="password" placeholder="` + tr("password", nil) + `" required>`
	}
	limit := ""
	if s.MaxMB > 0 {
		limit = " · " + tr("inbox_left", map[string]any{"mb": max(0, int64(s.MaxMB)-s.UsedBytes>>20)})
	}
	show := func(code int, msg string) {
		w.WriteHeader(code)
		fmt.Fprintf(w, inboxPage, lang, tr("inbox_title", nil), tr("inbox_title", nil), tr("inbox_hint", map[string]any{"at": time.Unix(s.ExpiresAt, 0).Format("2006-01-02 15:04")})+limit, msg, pwField, tr("inbox_send", nil))
	}
	if r.Method != "POST" {
		show(200, "")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<30)
	mr, err := r.MultipartReader()
	if err != nil {
		show(400, `<p class="e">`+tr("inbox_bad", nil)+`</p>`)
		return
	}
	okPw := !s.Password
	var got []string
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			show(400, `<p class="e">`+tr("inbox_bad", nil)+`</p>`)
			return
		}
		if part.FormName() == "password" {
			b, _ := io.ReadAll(io.LimitReader(part, 512))
			key := "share:" + a.clientIP(r)
			okPw = !a.limiter.blocked(key) && checkPasswordHash(s.pwHash, string(b))
			if !okPw {
				a.limiter.record(key)
				a.shareHit(s, r, 0, time.Now(), "denied", "")
				show(403, `<p class="e">`+tr("wrong", nil)+`</p>`)
				return
			}
			continue
		}
		if part.FormName() != "files" || part.FileName() == "" {
			continue
		}
		if !okPw {
			show(403, `<p class="e">`+tr("wrong", nil)+`</p>`)
			return
		}
		name, n, err := a.inboxSave(r.Context(), s, part)
		if err != nil {
			show(400, `<p class="e">`+err.Error()+`</p>`)
			return
		}
		got = append(got, name)
		a.shareHit(s, r, n, time.Now(), "upload", name)
	}
	show(200, `<p class="ok">`+tr("inbox_done", map[string]any{"n": len(got)})+`</p>`)
}

var unsafeName = regexp.MustCompile(`[/\\\x00-\x1f:*?"<>|]`)

// inboxSave streams one uploaded file into the folder, in 8 MB pieces, under a name that
// never overwrites anything (a time prefix)
func (a *App) inboxSave(ctx context.Context, s share, part *multipart.Part) (string, int64, error) {
	base := unsafeName.ReplaceAllString(path.Base(part.FileName()), "_")
	if base == "" || base == "." || base == ".." {
		base = "file"
	}
	name := time.Now().Format("20060102-150405") + "_" + base
	target := strings.TrimRight(s.Path, "/") + "/" + name
	var begin struct {
		ID string `json:"id"`
	}
	if err := a.call(ctx, s.Host, "POST", "/v1/files/upload/begin", map[string]any{"root": s.root, "path": target, "size": -1}, &begin); err != nil {
		return "", 0, err
	}
	buf := make([]byte, uploadChunkMax)
	var off int64
	for {
		n, err := io.ReadFull(part, buf)
		if n > 0 {
			if s.MaxMB > 0 && s.UsedBytes+off+int64(n) > int64(s.MaxMB)<<20 {
				return "", 0, errs.New(413, "share.inbox_full")
			}
			if e := a.call(ctx, s.Host, "POST", "/v1/files/upload/chunk", map[string]any{"id": begin.ID, "offset": off, "content": buf[:n]}, nil); e != nil {
				return "", 0, e
			}
			off += int64(n)
		}
		if err != nil {
			break
		}
	}
	if err := a.call(ctx, s.Host, "POST", "/v1/files/upload/finish", map[string]any{"id": begin.ID}, nil); err != nil {
		return "", 0, err
	}
	a.db.Exec(`UPDATE shares SET used_bytes=used_bytes+? WHERE id=?`, off, s.ID)
	// a look for viruses, when the scanner is there
	go func() {
		raw, _ := json.Marshal(map[string]any{"paths": []string{target}})
		c, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		a.pipe.Run(c, change.Actor{Type: "system", ID: "inbox", Name: "Berth", Via: "system", IP: "127.0.0.1"}, s.Host, "av.scan", raw)
	}()
	return name, off, nil
}

// ---- statistics ----

type shareHitView struct {
	At      int64    `json:"at"`
	IP      string   `json:"ip"`
	Country string   `json:"country"`
	Client  string   `json:"client"`
	UA      string   `json:"ua"`
	Bytes   int64    `json:"bytes"`
	MS      int64    `json:"ms"`
	Status  string   `json:"status"`
	Name    string   `json:"name"`
	Verdict string   `json:"verdict"` // clean | watch | bad
	Why     []string `json:"why,omitempty"`
}

// ipVerdict: is this address clean? Local signals only (Berth's own bans, failed sign-ins, a
// bot's User-Agent, many downloads in a short time); an outside reputation service only when
// the person gave a key of their own
func (a *App) ipVerdict(ip, client string, burst int) (string, []string) {
	var why []string
	var n int
	a.db.QueryRow(`SELECT COUNT(*) FROM bans WHERE addr=? AND revoked_at=0 AND (expires_at=0 OR expires_at>?)`, ip, time.Now().Unix()).Scan(&n)
	if n > 0 {
		why = append(why, "banned")
	}
	a.db.QueryRow(`SELECT COUNT(*) FROM logins WHERE ip=? AND ok=0 AND ts>?`, ip, time.Now().Add(-24*time.Hour).Unix()).Scan(&n)
	if n >= 3 {
		why = append(why, "failed_logins")
	}
	if client == "bot" || client == "python" || client == "go" {
		why = append(why, "script")
	}
	if burst >= 20 {
		why = append(why, "burst")
	}
	if rep := a.reputation(ip); rep != "" {
		why = append(why, rep)
	}
	switch {
	case contains(why, "banned") || contains(why, "failed_logins") || contains(why, "reported"):
		return "bad", why
	case len(why) > 0:
		return "watch", why
	}
	return "clean", nil
}

// reputation: the optional outside check (AbuseIPDB), cached a day; "" when not configured
func (a *App) reputation(ip string) string {
	key := a.setting("reputation.abuseipdb_key")
	if key == "" || privateIP(net.ParseIP(ip)) {
		return ""
	}
	ck := "reputation.cache." + ip
	if c := a.setting(ck); c != "" {
		if at, v, ok := strings.Cut(c, "|"); ok {
			if t, _ := strconv.ParseInt(at, 10, 64); time.Since(time.Unix(t, 0)) < 24*time.Hour {
				return v
			}
		}
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.abuseipdb.com/api/v2/check?ipAddress="+url.QueryEscape(ip)+"&maxAgeInDays=90", nil)
		req.Header.Set("Key", key)
		req.Header.Set("Accept", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		var out struct {
			Data struct {
				Score int `json:"abuseConfidenceScore"`
			} `json:"data"`
		}
		json.NewDecoder(resp.Body).Decode(&out)
		v := ""
		if out.Data.Score >= 50 {
			v = "reported"
		}
		a.setSetting(ck, strconv.FormatInt(time.Now().Unix(), 10)+"|"+v)
	}()
	return ""
}

func init() {
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /s/{id}/{name}", a.handleShareDirect)
		mux.HandleFunc("HEAD /s/{id}/{name}", a.handleShareDirect)
		mux.HandleFunc("GET /t/{id}", a.handleShareTorrent)
		mux.HandleFunc("GET /api/v1/hosts/{host}/share-stats", a.authed("files.read", func(w http.ResponseWriter, r *http.Request) {
			u := currentUser(r)
			now := time.Now().Unix()
			type linkView struct {
				share
				State string `json:"state"` // active | expiring | expired | used_up | revoked
				Bytes int64  `json:"bytes"`
				Hits  int    `json:"hits"`
			}
			links := []linkView{}
			ids := []any{}
			for _, s := range a.shares(r.PathValue("host")) {
				if u.Role != RoleSuper && s.byID != u.ID {
					continue
				}
				v := linkView{share: s, State: "active"}
				switch {
				case s.RevokedAt > 0:
					v.State = "revoked"
				case s.ExpiresAt <= now:
					v.State = "expired"
				case s.Max > 0 && s.Downloads >= s.Max:
					v.State = "used_up"
				case s.ExpiresAt-now < 86400:
					v.State = "expiring"
				}
				a.db.QueryRow(`SELECT COALESCE(SUM(bytes),0), COUNT(*) FROM share_hits WHERE share_id=?`, s.ID).Scan(&v.Bytes, &v.Hits)
				links = append(links, v)
				ids = append(ids, s.ID)
			}
			hits := []shareHitView{}
			perShare := map[string][]shareHitView{}
			var days [30]struct {
				Downloads int   `json:"downloads"`
				Bytes     int64 `json:"bytes"`
			}
			if len(ids) > 0 {
				q := `SELECT share_id, at, ip, country, ua, client, bytes, ms, status, name FROM share_hits WHERE share_id IN (?` + strings.Repeat(",?", len(ids)-1) + `) ORDER BY at DESC LIMIT 2000`
				rows, err := a.db.Query(q, ids...)
				if err == nil {
					burst := map[string]int{}
					var raw []struct {
						sid string
						h   shareHitView
					}
					for rows.Next() {
						var sid string
						var h shareHitView
						rows.Scan(&sid, &h.At, &h.IP, &h.Country, &h.UA, &h.Client, &h.Bytes, &h.MS, &h.Status, &h.Name)
						if now-h.At < 600 {
							burst[h.IP]++
						}
						raw = append(raw, struct {
							sid string
							h   shareHitView
						}{sid, h})
					}
					rows.Close()
					for _, x := range raw {
						x.h.Verdict, x.h.Why = a.ipVerdict(x.h.IP, x.h.Client, burst[x.h.IP])
						if d := int((now - x.h.At) / 86400); d < 30 && (x.h.Status == "done" || x.h.Status == "partial") {
							days[29-d].Downloads++
							days[29-d].Bytes += x.h.Bytes
						}
						if len(hits) < 300 {
							hits = append(hits, x.h)
						}
						if len(perShare[x.sid]) < 100 {
							perShare[x.sid] = append(perShare[x.sid], x.h)
						}
					}
				}
			}
			writeJSON(w, 200, map[string]any{"links": links, "hits": hits, "per_link": perShare, "days": days, "reputation": a.setting("reputation.abuseipdb_key") != ""})
		}))
	})
	change.Register(change.Kind{
		Name: "file.share.extend", Perm: "files.read", Scope: "files:write", Title: "kind.file.share.extend", CLI: "berth file share extend {{.id}}",
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "string"}, "hours": {Type: "integer"}}, Required: []string{"id", "hours"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			var p struct {
				ID    string
				Hours int
			}
			json.Unmarshal(raw, &p)
			s, err := svc(env).shareByID(p.ID)
			if err != nil || s.RevokedAt > 0 {
				return change.Plan{}, errs.New(404, "share.not_found")
			}
			return change.Plan{Summary: "plan.file.share_extend", SummaryP: map[string]any{"path": s.Path, "hours": p.Hours}, Risk: change.RiskLow, Undoable: true}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct {
				ID    string
				Hours int
			}
			json.Unmarshal(raw, &p)
			s, _ := a.shareByID(p.ID)
			uid, _ := strconv.ParseInt(env.ActorID, 10, 64)
			if u, err := a.userByID(uid); err != nil || u.Role != RoleSuper && s.byID != uid {
				return nil, nil, errs.New(403, "share.not_yours")
			}
			at := max(s.ExpiresAt, time.Now().Unix()) + int64(p.Hours)*3600
			a.db.Exec(`UPDATE shares SET expires_at=? WHERE id=?`, at, p.ID)
			return nil, nil, nil
		},
	})
	settingDefs["reputation.abuseipdb_key"] = settingDef{validate: func(v string) error { return nil }, secret: true}
}
