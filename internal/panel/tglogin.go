package panel

// Signing in with Telegram: instead of a password, the person confirms in their own bot.
// The login page sends the user name; every Telegram channel of that account that allows it
// gets "someone wants to sign in — from where, which browser — [it's me] [not me]". The page
// waits; when the owner confirms, the browser gets a session exactly as after a password: an
// account that needs a second step still takes it, and a Passkey-only account is refused.
// The page learns nothing about whether the account exists or has Telegram.

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wangsirco/berth/internal/errs"
	"github.com/wangsirco/berth/internal/panel/notify"
	"github.com/wangsirco/berth/internal/sign"
)

const tgLoginTTL = 2 * time.Minute

type tgLoginReq struct {
	secret  string
	uid     int64 // 0: no such account or no channel (the page cannot tell)
	ip, ua  string
	created time.Time
	state   string // pending | approved | denied | used
	by      string // the channel that answered
}

var tgLogins = struct {
	sync.Mutex
	m map[string]*tgLoginReq
}{m: map[string]*tgLoginReq{}}

// loginChannels: the account's Telegram channels that may confirm a sign-in.
func (a *App) loginChannels(uid int64) []notifyChannel {
	var out []notifyChannel
	for _, ch := range a.telegramChannels() {
		if ch.UserID == uid && ch.Prefs.control() && ch.Prefs.Login {
			out = append(out, ch)
		}
	}
	return out
}

func init() {
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("POST /api/v1/auth/telegram", a.handleTgLoginStart)
		mux.HandleFunc("POST /api/v1/auth/telegram/{id}", a.handleTgLoginPoll)
	})
}

func (a *App) handleTgLoginStart(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username string }
	if err := readJSON(r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	ip := a.clientIP(r)
	keys := []string{"ip:" + ip, "user:" + in.Username}
	if a.limiter.blocked(keys...) || in.Username == "" {
		a.recordLogin(r, in.Username, 0, false, "telegram", "rate_limited")
		a.fail(w, r, errs.New(429, "auth.rate_limited"))
		return
	}
	a.limiter.record(keys...) // every request counts: it pings someone's phone
	req := &tgLoginReq{secret: sign.RandomHex(16), ip: ip, ua: truncate(r.UserAgent(), 200), created: time.Now(), state: "pending"}
	id := sign.RandomHex(8)
	var uid int64
	var disabled bool
	if a.db.QueryRow(`SELECT id, disabled FROM users WHERE username=?`, in.Username).Scan(&uid, &disabled) == nil && !disabled {
		if chans := a.loginChannels(uid); len(chans) > 0 {
			req.uid = uid
			go a.sendLoginRequest(id, req, chans)
		}
	}
	tgLogins.Lock()
	for k, v := range tgLogins.m {
		if time.Since(v.created) > tgLoginTTL {
			delete(tgLogins.m, k)
		}
	}
	tgLogins.m[id] = req
	tgLogins.Unlock()
	// the same answer whether or not anything was sent
	writeJSON(w, 200, map[string]any{"id": id, "secret": req.secret, "expires_in": int(tgLoginTTL.Seconds())})
}

func (a *App) sendLoginRequest(id string, req *tgLoginReq, chans []notifyChannel) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	where := req.ip
	if c := a.countryOf(ctx, req.ip); c != "" {
		where += " · " + c
	}
	for _, ch := range chans {
		l := ch.locale
		text := "🔐 " + b(T(l, "bot.login_title", nil)) + "\n" + e(T(l, "bot.login_body", map[string]any{"where": where, "browser": uaShort(req.ua), "at": time.Now().Format("15:04:05")})) +
			"\n\n<i>" + e(T(l, "bot.login_warn", nil)) + "</i>"
		acts := []notify.Action{a.button(ch.cfg.ChatID, "✅ "+T(l, "bot.login_yes", nil), "tglogin", map[string]string{"id": id, "v": "y", "uid": strconv.FormatInt(req.uid, 10)}, 0),
			a.button(ch.cfg.ChatID, "⛔ "+T(l, "bot.login_no", nil), "tglogin", map[string]string{"id": id, "v": "n", "uid": strconv.FormatInt(req.uid, 10)}, 0)}
		notify.TelegramShow(ctx, ch.cfg.BotToken, ch.cfg.ChatID, 0, text, acts)
	}
	a.wakeTelegram()
}

// botLoginAnswer handles the press in the bot.
func (a *App) botLoginAnswer(ctx context.Context, s *botSession, args map[string]string) string {
	if strconv.FormatInt(s.owner.ID, 10) != args["uid"] || !s.ch.Prefs.Login {
		return s.t("bot.forbidden", nil)
	}
	tgLogins.Lock()
	req := tgLogins.m[args["id"]]
	ok := req != nil && req.state == "pending" && time.Since(req.created) < tgLoginTTL && req.uid == s.owner.ID
	if ok {
		req.state = map[bool]string{true: "approved", false: "denied"}[args["v"] == "y"]
		req.by = channelTag(s.ch.id)
	}
	tgLogins.Unlock()
	if !ok {
		notify.TelegramShow(ctx, s.token, s.chat, s.msg, "⌛ "+e(s.t("bot.login_expired", nil)), nil)
		return s.t("bot.expired", nil)
	}
	approved := args["v"] == "y"
	a.recordChannel(s.actor(), s.ch.id, map[bool]string{true: "plan.notify.login_ok", false: "plan.notify.login_no"}[approved], map[string]any{"ip": req.ip, "browser": uaShort(req.ua)})
	if approved {
		notify.TelegramShow(ctx, s.token, s.chat, s.msg, "✅ "+e(s.t("bot.login_done", map[string]any{"where": req.ip})), nil)
		return "✓"
	}
	notify.TelegramShow(ctx, s.token, s.chat, s.msg, "⛔ "+e(s.t("bot.login_refused", map[string]any{"where": req.ip})), nil)
	return "✓"
}

// handleTgLoginPoll: the page asks how it went; once confirmed it gets the session.
func (a *App) handleTgLoginPoll(w http.ResponseWriter, r *http.Request) {
	var in struct{ Secret string }
	readJSON(r, &in)
	tgLogins.Lock()
	req := tgLogins.m[r.PathValue("id")]
	if req == nil || subtle.ConstantTimeCompare([]byte(req.secret), []byte(in.Secret)) != 1 || req.ip != a.clientIP(r) {
		tgLogins.Unlock()
		a.fail(w, r, errs.New(404, "auth.tg_login_gone"))
		return
	}
	state := req.state
	if state == "pending" && time.Since(req.created) > tgLoginTTL {
		state = "expired"
	}
	if state == "approved" {
		req.state = "used" // one session per confirmation
	}
	uid := req.uid
	tgLogins.Unlock()
	switch state {
	case "pending":
		writeJSON(w, 200, map[string]any{"stage": "waiting"})
		return
	case "approved":
	case "denied":
		a.recordLogin(r, "", uid, false, "telegram", "denied")
		a.fail(w, r, errs.New(401, "auth.tg_login_denied"))
		return
	default:
		a.fail(w, r, errs.New(410, "auth.tg_login_expired"))
		return
	}
	u, err := a.userByID(uid)
	if err != nil || u.Disabled {
		a.fail(w, r, errs.New(401, "auth.bad_credentials"))
		return
	}
	stage, err := a.passwordLoginStage(r, u) // the same rules as a password: second step, Passkey-only
	if err != nil {
		a.recordLogin(r, u.Username, u.ID, false, "telegram", errs.From(err).Code)
		a.fail(w, r, err)
		return
	}
	a.limiter.reset("user:" + u.Username)
	csrf, err := a.createSession(w, r, u, "telegram", stage)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.recordLogin(r, u.Username, u.ID, stage == "full", "telegram", stage)
	out := map[string]any{"stage": stage, "csrf": csrf}
	if stage == "full" {
		a.forgiveFailures(a.clientIP(r), u.Username)
		out["user"] = u
	} else {
		out["methods"] = a.secondStepMethods(r, u)
		out["passkey_names"] = a.passkeyNames(u.ID)
		out["reason"] = map[bool]string{true: "exposed", false: "account"}[u.LoginMode == LoginPassword]
	}
	writeJSON(w, 200, out)
}

// uaShort: "Chrome · macOS" from a user agent.
func uaShort(ua string) string {
	b := "Browser"
	for _, x := range [][2]string{{"Edg/", "Edge"}, {"Firefox/", "Firefox"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"}} {
		if strings.Contains(ua, x[0]) {
			b = x[1]
			break
		}
	}
	for _, x := range [][2]string{{"iPhone", "iOS"}, {"iPad", "iPadOS"}, {"Android", "Android"}, {"Mac OS X", "macOS"}, {"Windows", "Windows"}, {"Linux", "Linux"}} {
		if strings.Contains(ua, x[0]) {
			return b + " · " + x[1]
		}
	}
	return b
}
