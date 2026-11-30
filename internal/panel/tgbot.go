package panel

// The Telegram bot: a notification channel that answers. Its owner can look at the
// servers, alerts, sites, apps, plugins, containers, bans and backups, act on them with
// buttons (restart, stop, ban, run a backup, approve…), and change what the channel is told,
// without opening the panel. Everything it does is an ordinary change: it runs as the
// channel's owner with their permissions, is recorded with "via telegram", waits for
// approval where the panel would, and asks again before stopping or banning anything.
// Only the chat the channel was set up for is heard.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wangsirco/berth/internal/agent/docker"
	"github.com/wangsirco/berth/internal/agent/metrics"
	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
	"github.com/wangsirco/berth/internal/nativeapp"
	"github.com/wangsirco/berth/internal/panel/notify"
)

// ---- state ----

type botAction struct {
	chat string
	verb string
	args map[string]string
	exp  time.Time
}

type botWait struct {
	token, chat, locale string
}

type botState struct {
	mu      sync.Mutex
	actions map[string]botAction // button id → what it does
	polling map[string]bool      // bot token → a poller runs
	offsets map[string]int64
	waits   map[string]botWait // change id → where to report the outcome
	names   map[string]string  // bot token → its user name
	cmds    map[string]bool    // bot token → command menu set
}

var botStates sync.Map

func (a *App) bot() *botState {
	v, _ := botStates.LoadOrStore(a, &botState{actions: map[string]botAction{}, polling: map[string]bool{}, offsets: map[string]int64{},
		waits: map[string]botWait{}, names: map[string]string{}, cmds: map[string]bool{}})
	return v.(*botState)
}

const botButtonTTL = 48 * time.Hour

// button makes a button that does verb with args when pressed in chat.
func (a *App) button(chat, title, verb string, args map[string]string, row int) notify.Action {
	b := make([]byte, 6)
	rand.Read(b)
	id := hex.EncodeToString(b)
	st := a.bot()
	st.mu.Lock()
	now := time.Now()
	if len(st.actions) > 2000 {
		for k, v := range st.actions {
			if now.After(v.exp) {
				delete(st.actions, k)
			}
		}
	}
	st.actions[id] = botAction{chat: chat, verb: verb, args: args, exp: now.Add(botButtonTTL)}
	st.mu.Unlock()
	return notify.Action{Title: title, Data: "x:" + id, Row: row}
}

// botName: the bot's @name for a token (looked up once).
func (a *App) botName(token string) string {
	st := a.bot()
	st.mu.Lock()
	n, ok := st.names[token]
	st.mu.Unlock()
	if ok {
		return n
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	n, err := notify.TelegramMe(ctx, token)
	if err != nil {
		return ""
	}
	st.mu.Lock()
	st.names[token] = n
	st.mu.Unlock()
	return n
}

// telegramChannels: every Telegram channel of an active user.
func (a *App) telegramChannels() []notifyChannel {
	rows, err := a.db.Query(`SELECT c.id, c.user_id, c.cfg_enc, c.categories, c.prefs, u.locale FROM notify_channels c JOIN users u ON u.id = c.user_id
		WHERE u.disabled = 0 AND c.kind = 'telegram'`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []notifyChannel
	for rows.Next() {
		var c notifyChannel
		var enc []byte
		var cats, prefs string
		rows.Scan(&c.id, &c.UserID, &enc, &cats, &prefs, &c.locale)
		c.ID, c.Kind = c.id, "telegram"
		json.Unmarshal([]byte(cats), &c.Categories)
		json.Unmarshal([]byte(prefs), &c.Prefs)
		plain, err := a.open(enc)
		if err != nil || json.Unmarshal(plain, &c.cfg) != nil || c.cfg.BotToken == "" {
			continue
		}
		c.locale = firstNonEmpty(c.locale, "zh-CN")
		out = append(out, c)
	}
	return out
}

// ---- polling ----

func init() {
	startHooks = append(startHooks, func(a *App, ctx context.Context) { go a.botLoop(ctx) })
}

// botLoop starts one poller per bot token and keeps approvals from waiting forever.
func (a *App) botLoop(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		a.expireApprovals()
		st := a.bot()
		for _, ch := range a.telegramChannels() {
			tok := ch.cfg.BotToken
			st.mu.Lock()
			busy := st.polling[tok]
			st.polling[tok] = true
			st.mu.Unlock()
			if !busy {
				go a.pollBot(ctx, tok)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-tgWake:
		}
	}
}

func (a *App) pollBot(ctx context.Context, token string) {
	st := a.bot()
	defer func() { st.mu.Lock(); delete(st.polling, token); st.mu.Unlock() }()
	fails := 0
	for ctx.Err() == nil {
		byChat := map[string]notifyChannel{}
		for _, ch := range a.telegramChannels() {
			if ch.cfg.BotToken == token {
				byChat[ch.cfg.ChatID] = ch
			}
		}
		if len(byChat) == 0 {
			return // the channel was removed
		}
		st.mu.Lock()
		setCmds := !st.cmds[token]
		st.cmds[token] = true
		off := st.offsets[token]
		st.mu.Unlock()
		if setCmds {
			for _, ch := range byChat {
				a.botSetCommands(ctx, token, ch.locale)
				break
			}
		}
		for _, ch := range byChat { // a new bot introduces itself with its menu
			if !ch.Prefs.Welcomed && ch.Prefs.control() {
				if owner, err := a.userByID(ch.UserID); err == nil {
					p := a.channelPrefsOf(ch.id)
					p.Welcomed = true
					a.saveChannelPrefs(ch.id, p)
					a.botShow(ctx, &botSession{token: token, chat: ch.cfg.ChatID, ch: ch, owner: owner, l: ch.locale}, "home", nil)
				}
			}
		}
		ups, next, err := notify.TelegramPoll(ctx, token, off)
		if err != nil {
			fails++
			if fails == 3 {
				for _, ch := range byChat {
					a.db.Exec(`UPDATE notify_channels SET last_error=? WHERE id=?`, truncate("telegram: "+err.Error(), 300), ch.id)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Duration(min(fails, 10)) * 15 * time.Second):
			}
			continue
		}
		fails = 0
		st.mu.Lock()
		st.offsets[token] = next
		st.mu.Unlock()
		for _, u := range ups {
			a.botHandle(ctx, token, byChat, u)
		}
	}
}

var botCommands = []string{"menu", "status", "alerts", "approvals", "sites", "apps", "containers", "plugins", "bans", "ban", "backups", "mute", "settings", "help"}

func (a *App) botSetCommands(ctx context.Context, token, locale string) {
	cmds := func(l string) [][2]string {
		var out [][2]string
		for _, c := range botCommands {
			out = append(out, [2]string{c, T(l, "bot.cmd_"+c, nil)})
		}
		return out
	}
	notify.TelegramCommands(ctx, token, cmds("en"), "")
	notify.TelegramCommands(ctx, token, cmds("zh-CN"), "zh")
	_ = locale
}

// ---- one update ----

// botSession: who is talking, through which channel.
type botSession struct {
	token, chat string
	ch          notifyChannel
	owner       *User
	l           string
	msg         int64 // the message being edited (0: send a new one)
}

func (s *botSession) t(key string, p map[string]any) string { return T(s.l, key, p) }

// actor: the channel's owner, through this channel (its log lists what was done this way).
func (s *botSession) actor() change.Actor {
	return change.Actor{Type: "user", ID: strconv.FormatInt(s.owner.ID, 10), Name: s.owner.Username, Via: "telegram", IP: channelTag(s.ch.id)}
}

func channelTag(id int64) string { return "telegram#" + strconv.FormatInt(id, 10) }

func (a *App) botHandle(ctx context.Context, token string, byChat map[string]notifyChannel, u notify.Update) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	chat := ""
	if u.Message != nil {
		chat = u.Message.ChatID
	} else {
		chat = u.Callback.ChatID
	}
	ch, ok := byChat[chat]
	if !ok {
		// a chat nobody set up: tell it its id (that is what goes into the panel), nothing more
		if u.Message != nil && strings.HasPrefix(u.Message.Text, "/start") {
			notify.TelegramShow(ctx, token, chat, 0, notify.EscapeHTML(T("zh-CN", "bot.unknown_chat", map[string]any{"id": chat})+"\n\n"+T("en", "bot.unknown_chat", map[string]any{"id": chat})), nil)
		}
		if u.Callback != nil {
			notify.TelegramAnswer(ctx, token, u.Callback.ID, "✗")
		}
		return
	}
	owner, err := a.userByID(ch.UserID)
	if err != nil || owner.Disabled {
		return
	}
	s := &botSession{token: token, chat: chat, ch: ch, owner: owner, l: ch.locale}
	if u.Callback != nil {
		cb := u.Callback
		if strings.HasPrefix(cb.Data, "ap:") { // approval buttons, signed
			if owner.Role == RoleSuper {
				a.telegramDecision(ctx, ch, owner, *cb)
			} else {
				notify.TelegramAnswer(ctx, token, cb.ID, s.t("bot.forbidden", nil))
			}
			return
		}
		if !ch.Prefs.control() {
			notify.TelegramAnswer(ctx, token, cb.ID, s.t("bot.control_off", nil))
			return
		}
		st := a.bot()
		st.mu.Lock()
		act, ok := st.actions[strings.TrimPrefix(cb.Data, "x:")]
		st.mu.Unlock()
		if !ok || act.chat != chat || time.Now().After(act.exp) {
			notify.TelegramAnswer(ctx, token, cb.ID, s.t("bot.expired", nil))
			return
		}
		s.msg = cb.MessageID
		toast := a.botDo(ctx, s, act.verb, act.args)
		notify.TelegramAnswer(ctx, token, cb.ID, toast)
		return
	}
	if !ch.Prefs.control() {
		notify.TelegramShow(ctx, token, chat, 0, notify.EscapeHTML(s.t("bot.control_off", nil)), nil)
		return
	}
	text := strings.TrimSpace(u.Message.Text)
	cmd, rest, _ := strings.Cut(text, " ")
	cmd = strings.ToLower(strings.TrimPrefix(cmd, "/"))
	if i := strings.Index(cmd, "@"); i >= 0 {
		cmd = cmd[:i]
	}
	rest = strings.TrimSpace(rest)
	switch cmd {
	case "start", "menu":
		a.botShow(ctx, s, "home", nil)
	case "ban":
		a.botBanCommand(ctx, s, rest)
	case "status", "alerts", "approvals", "sites", "apps", "containers", "plugins", "bans", "backups", "mute", "settings", "help":
		a.botShow(ctx, s, cmd, map[string]string{"q": rest})
	default:
		a.botShow(ctx, s, "help", nil)
	}
}

// botDo carries out a button; it returns the short toast shown on the button.
func (a *App) botDo(ctx context.Context, s *botSession, verb string, args map[string]string) string {
	switch verb {
	case "page":
		a.botShow(ctx, s, args["p"], args)
		return ""
	case "run":
		return a.botRun(ctx, s, args)
	case "tglogin":
		return a.botLoginAnswer(ctx, s, args)
	case "logs":
		a.botLogs(ctx, s, args["host"], args["name"])
		return ""
	case "snooze":
		a.recordChannel(s.actor(), s.ch.id, "plan.notify.snooze", map[string]any{"rule": T(s.l, "monitor.rule_"+args["rule"], nil), "hours": firstNonEmpty(args["hours"], "1")})
		p := a.channelPrefsOf(s.ch.id)
		if p.Snooze == nil {
			p.Snooze = map[string]int64{}
		}
		h, _ := strconv.Atoi(firstNonEmpty(args["hours"], "1"))
		p.Snooze[args["rule"]] = time.Now().Add(time.Duration(h) * time.Hour).Unix()
		for k, v := range p.Snooze {
			if v < time.Now().Unix() {
				delete(p.Snooze, k)
			}
		}
		a.saveChannelPrefs(s.ch.id, p)
		return s.t("bot.snoozed", map[string]any{"hours": h})
	case "pause":
		p := a.channelPrefsOf(s.ch.id)
		h, _ := strconv.Atoi(args["hours"])
		a.recordChannel(s.actor(), s.ch.id, map[bool]string{true: "plan.notify.resume", false: "plan.notify.pause"}[h == 0], map[string]any{"hours": h})
		if h == 0 {
			p.PausedUntil = 0
		} else {
			p.PausedUntil = time.Now().Add(time.Duration(h) * time.Hour).Unix()
		}
		a.saveChannelPrefs(s.ch.id, p)
		a.botShow(ctx, s, "mute", nil)
		if h == 0 {
			return s.t("bot.resumed", nil)
		}
		return s.t("bot.paused", map[string]any{"hours": h})
	case "pref":
		a.botPref(s, args)
		a.recordChannel(s.actor(), s.ch.id, "plan.notify.channel_set", map[string]any{"name": s.ch.cfg.ChatID})
		a.botShow(ctx, s, firstNonEmpty(args["back"], "settings"), args)
		return "✓"
	}
	return ""
}

// ---- running a change ----

func (a *App) botRun(ctx context.Context, s *botSession, args map[string]string) string {
	kind, host := args["kind"], firstNonEmpty(args["host"], "local")
	k, ok := change.Get(kind)
	if !ok {
		return "✗"
	}
	if (k.Perm != "" && !s.owner.Can(k.Perm)) || (len(s.owner.Scope.Hosts) > 0 && !contains(s.owner.Scope.Hosts, host) && s.owner.Role != RoleSuper) {
		if s.msg == 0 { // a typed command: no button to show a toast on
			notify.TelegramShow(ctx, s.token, s.chat, 0, "🚫 "+e(s.t("bot.forbidden", nil)), nil)
		}
		return s.t("bot.forbidden", nil)
	}
	label := firstNonEmpty(args["label"], T(s.l, "kind."+kind, nil))
	if args["confirm"] == "1" { // ask once more, in place
		yes := map[string]string{}
		for k, v := range args {
			yes[k] = v
		}
		delete(yes, "confirm")
		acts := []notify.Action{a.button(s.chat, "✅ "+s.t("bot.confirm", nil), "run", yes, 0),
			a.button(s.chat, s.t("bot.cancel", nil), "page", map[string]string{"p": firstNonEmpty(args["back"], "home"), "host": host, "name": args["name"], "id": args["id"]}, 0)}
		notify.TelegramShow(ctx, s.token, s.chat, s.msg, "⚠️ "+notify.EscapeHTML(s.t("bot.confirm_q", map[string]any{"what": label})), acts)
		return ""
	}
	actor := s.actor()
	c, err := a.pipe.Run(ctx, actor, host, kind, json.RawMessage(args["params"]))
	back := []notify.Action{a.button(s.chat, "↩︎ "+s.t("bot.back", nil), "page", map[string]string{"p": firstNonEmpty(args["back"], "home"), "host": host, "name": args["name"], "id": args["id"]}, 0)}
	if err != nil && c == nil {
		e := errs.From(err)
		notify.TelegramShow(ctx, s.token, s.chat, 0, "❌ "+notify.EscapeHTML(label+"\n"+T(s.l, e.Code, e.Params)), back)
		return "✗"
	}
	switch c.Status {
	case "pending_approval":
		notify.TelegramShow(ctx, s.token, s.chat, 0, "✋ "+notify.EscapeHTML(s.t("bot.pending", map[string]any{"what": label})), back)
		return s.t("bot.pending_short", nil)
	case "running", "queued":
		st := a.bot()
		st.mu.Lock()
		st.waits[c.ID] = botWait{token: s.token, chat: s.chat, locale: s.l}
		st.mu.Unlock()
		notify.TelegramShow(ctx, s.token, s.chat, 0, "⏳ "+notify.EscapeHTML(s.t("bot.running", map[string]any{"what": label})), nil)
		return s.t("bot.started", nil)
	}
	a.botReport(ctx, s.token, s.chat, s.l, c, back)
	return map[bool]string{true: "✓", false: "✗"}[c.Status == "done"]
}

// botReport says how a change ended.
func (a *App) botReport(ctx context.Context, token, chat, l string, c *change.Change, acts []notify.Action) {
	v := viewOf(c)
	text := "✅ " + notify.EscapeHTML(v.Title[l]) + "\n" + notify.EscapeHTML(v.Summary[l])
	if c.Status != "done" {
		text = "❌ " + notify.EscapeHTML(v.Title[l]) + "\n" + notify.EscapeHTML(firstNonEmpty(v.ErrorText[l], T(l, "status_change."+c.Status, nil)))
	}
	notify.TelegramShow(ctx, token, chat, 0, text, acts)
}

// botChangeDone reports a long change the bot started (a backup, a heavy install).
func (a *App) botChangeDone(c *change.Change) {
	st := a.bot()
	st.mu.Lock()
	w, ok := st.waits[c.ID]
	delete(st.waits, c.ID)
	st.mu.Unlock()
	if ok {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			a.botReport(ctx, w.token, w.chat, w.locale, c, nil)
		}()
	}
}

func runArgs(kind, host, label, back string, params any, confirm bool, extra map[string]string) map[string]string {
	b, _ := json.Marshal(params)
	m := map[string]string{"kind": kind, "host": host, "params": string(b), "label": label, "back": back}
	if confirm {
		m["confirm"] = "1"
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

// ---- pages ----

func (a *App) botShow(ctx context.Context, s *botSession, page string, args map[string]string) {
	if args == nil {
		args = map[string]string{}
	}
	html, acts := a.botPage(ctx, s, page, args)
	if page != "home" && page != "help" {
		acts = append(acts, a.button(s.chat, "🔄 "+s.t("bot.refresh", nil), "page", mergeArgs(args, "p", page), 99),
			a.button(s.chat, "🏠 "+s.t("bot.menu", nil), "page", map[string]string{"p": "home"}, 99))
	}
	if err := notify.TelegramShow(ctx, s.token, s.chat, s.msg, html, acts); err != nil {
		log.Printf("panel: telegram bot: %v", err)
	}
}

func mergeArgs(m map[string]string, kv ...string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		if k != "q" {
			out[k] = v
		}
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i]] = kv[i+1]
	}
	return out
}

func (a *App) botHosts(s *botSession) []string {
	var out []string
	for _, h := range a.connectedHosts() {
		if s.owner.Role == RoleSuper || len(s.owner.Scope.Hosts) == 0 || contains(s.owner.Scope.Hosts, h) {
			out = append(out, h)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] == "local" || out[j] != "local" && out[i] < out[j] })
	if len(out) == 0 {
		out = []string{"local"}
	}
	return out
}

func (s *botSession) hostName(h string) string {
	if h == "local" {
		return s.t("bot.this_server", nil)
	}
	return h
}

// hostButtons: one button per server when there is more than one.
func (a *App) hostButtons(s *botSession, page, cur string) []notify.Action {
	hs := a.botHosts(s)
	if len(hs) < 2 {
		return nil
	}
	var out []notify.Action
	for _, h := range hs {
		mark := ""
		if h == cur {
			mark = "• "
		}
		out = append(out, a.button(s.chat, mark+s.hostName(h), "page", map[string]string{"p": page, "host": h}, 50))
	}
	return out
}

func b(s string) string { return "<b>" + notify.EscapeHTML(s) + "</b>" }
func e(s string) string { return notify.EscapeHTML(s) }

func (a *App) botPage(ctx context.Context, s *botSession, page string, args map[string]string) (string, []notify.Action) {
	host := firstNonEmpty(args["host"], "local")
	can := func(perm string) bool { return perm == "" || s.owner.Can(perm) }
	btn := func(title, p string, row int, kv ...string) notify.Action {
		m := map[string]string{"p": p, "host": host}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return a.button(s.chat, title, "page", m, row)
	}
	switch page {
	case "home":
		firing := 0
		a.db.QueryRow(`SELECT COUNT(*) FROM alert_events WHERE state='firing'`).Scan(&firing)
		pend, _ := a.pipe.List(change.ListFilter{Status: "pending_approval", Limit: 100})
		var sb strings.Builder
		sb.WriteString(b(s.t("bot.hello", map[string]any{"name": firstNonEmpty(s.owner.DisplayName, s.owner.Username)})) + "\n")
		sb.WriteString(e(a.statusLine(s, "local")) + "\n")
		if firing > 0 {
			sb.WriteString("🚨 " + e(s.t("bot.firing_n", map[string]any{"n": firing})) + "\n")
		} else {
			sb.WriteString("✅ " + e(s.t("bot.no_alerts", nil)) + "\n")
		}
		if len(pend) > 0 {
			sb.WriteString("✋ " + e(s.t("bot.pending_n", map[string]any{"n": len(pend)})) + "\n")
		}
		if p := a.channelPrefsOf(s.ch.id); p.PausedUntil > time.Now().Unix() {
			sb.WriteString("🔕 " + e(s.t("bot.paused_until", map[string]any{"at": time.Unix(p.PausedUntil, 0).Format("01-02 15:04")})) + "\n")
		}
		sb.WriteString("\n" + e(s.t("bot.home_hint", nil)))
		acts := []notify.Action{btn("📊 "+s.t("bot.cmd_status", nil), "status", 0), btn("🚨 "+s.t("bot.cmd_alerts", nil), "alerts", 0), btn("✋ "+s.t("bot.cmd_approvals", nil), "approvals", 0),
			btn("🌐 "+s.t("bot.cmd_sites", nil), "sites", 1), btn("🧩 "+s.t("bot.cmd_apps", nil), "apps", 1), btn("📦 "+s.t("bot.cmd_containers", nil), "containers", 1),
			btn("🔌 "+s.t("bot.cmd_plugins", nil), "plugins", 2), btn("🛡 "+s.t("bot.cmd_bans", nil), "bans", 2), btn("💾 "+s.t("bot.cmd_backups", nil), "backups", 2),
			btn("🔕 "+s.t("bot.cmd_mute", nil), "mute", 3), btn("⚙️ "+s.t("bot.cmd_settings", nil), "settings", 3), btn("❔ "+s.t("bot.cmd_help", nil), "help", 3)}
		return sb.String(), acts

	case "help":
		var sb strings.Builder
		sb.WriteString(b(s.t("bot.help_title", nil)) + "\n\n")
		for _, c := range botCommands {
			sb.WriteString("/" + c + " — " + e(s.t("bot.cmd_"+c, nil)) + "\n")
		}
		sb.WriteString("\n" + e(s.t("bot.help_more", nil)))
		return sb.String(), []notify.Action{btn("🏠 "+s.t("bot.menu", nil), "home", 0)}

	case "status":
		var sb strings.Builder
		sb.WriteString(b(s.t("bot.cmd_status", nil)) + "\n")
		for _, h := range a.botHosts(s) {
			sb.WriteString("\n" + b(s.hostName(h)) + "\n" + e(a.statusDetail(ctx, s, h)) + "\n")
		}
		return sb.String(), nil

	case "alerts":
		rows, _ := a.db.Query(`SELECT key, rule, category, severity, host, params, state, started, count FROM alert_events WHERE state='firing' ORDER BY id DESC LIMIT 15`)
		var evs []alertEvent
		for rows != nil && rows.Next() {
			var ev alertEvent
			var pj string
			rows.Scan(&ev.Key, &ev.Rule, &ev.Category, &ev.Severity, &ev.Host, &pj, &ev.State, &ev.Started, &ev.Count)
			json.Unmarshal([]byte(pj), &ev.Params)
			evs = append(evs, ev)
		}
		if rows != nil {
			rows.Close()
		}
		if len(evs) == 0 {
			return "✅ " + e(s.t("bot.no_alerts", nil)), nil
		}
		var sb strings.Builder
		sb.WriteString(b(s.t("bot.firing_n", map[string]any{"n": len(evs)})) + "\n")
		var acts []notify.Action
		for i, ev := range evs {
			title, body := a.eventText(ev, s.l)
			icon := map[string]string{"critical": "🔴", "warn": "🟠"}[ev.Severity]
			sb.WriteString("\n" + firstNonEmpty(icon, "🔵") + " " + b(title) + "\n" + e(body) + "\n<i>" + e(ago(s.l, ev.Started)) + "</i>\n")
			if i < 6 {
				acts = append(acts, a.button(s.chat, "🔕 "+truncate(title, 18), "snooze", map[string]string{"rule": ev.Rule, "hours": "1"}, 10+i/2))
			}
		}
		return sb.String(), acts

	case "approvals":
		pend, _ := a.pipe.List(change.ListFilter{Status: "pending_approval", Limit: 10})
		if len(pend) == 0 {
			return "✅ " + e(s.t("bot.no_pending", nil)), nil
		}
		var sb strings.Builder
		sb.WriteString(b(s.t("bot.pending_n", map[string]any{"n": len(pend)})) + "\n")
		var acts []notify.Action
		for i, c := range pend {
			v := viewOf(c)
			sb.WriteString(fmt.Sprintf("\n%d. %s\n%s\n<i>%s · %s</i>\n", i+1, b(v.Title[s.l]), e(v.Summary[s.l]), e(c.Actor.Name), e(T(s.l, "risk."+string(c.Plan.Risk), nil))))
			if s.owner.Role == RoleSuper {
				acts = append(acts, notify.Action{Title: fmt.Sprintf("✅ %d", i+1), Data: "ap:" + c.ID + ":y:" + a.approvalToken(c.ID, "y"), Row: 10 + i},
					notify.Action{Title: fmt.Sprintf("❌ %d", i+1), Data: "ap:" + c.ID + ":n:" + a.approvalToken(c.ID, "n"), Row: 10 + i})
			}
		}
		return sb.String(), acts

	case "sites":
		if !can("sites.view") {
			return e(s.t("bot.forbidden", nil)), nil
		}
		sites, _ := a.sites(host)
		checks, _ := a.uptimeChecks(false)
		var sb strings.Builder
		sb.WriteString(b(s.t("bot.cmd_sites", nil)+" · "+s.hostName(host)) + "\n\n")
		var acts []notify.Action
		for i, st := range sites {
			icon := "⚪️"
			if up := siteUp(st, checks); up != nil {
				icon = map[bool]string{true: "🟢", false: "🔴"}[*up]
			}
			sb.WriteString(icon + " " + e(st.Primary()) + " → " + e(siteTargetText(st)) + "\n")
			if i < 30 {
				acts = append(acts, btn(icon+" "+truncate(st.Primary(), 22), "site", 10+i/2, "id", strconv.FormatInt(st.ID, 10)))
			}
		}
		if len(sites) == 0 {
			sb.WriteString(e(s.t("bot.none", nil)))
		}
		return sb.String(), append(acts, a.hostButtons(s, "sites", host)...)

	case "site":
		id, _ := strconv.ParseInt(args["id"], 10, 64)
		sites, _ := a.sites(host)
		var st *Site
		for i := range sites {
			if sites[i].ID == id {
				st = &sites[i]
			}
		}
		if st == nil {
			return e(s.t("bot.gone", nil)), []notify.Action{btn("↩︎ "+s.t("bot.back", nil), "sites", 0)}
		}
		checks, _ := a.uptimeChecks(false)
		var sb strings.Builder
		sb.WriteString("🌐 " + b(st.Primary()) + "\n")
		if len(st.Domains) > 1 {
			sb.WriteString(e(strings.Join(st.Domains[1:], ", ")) + "\n")
		}
		sb.WriteString(e(s.t("bot.site_target", map[string]any{"target": siteTargetText(*st)})) + "\n")
		watched := false
		for _, c := range checks {
			if u, err := url.Parse(c.Target); err == nil && contains(st.Domains, u.Hostname()) {
				watched = true
				state := s.t("bot.unknown", nil)
				if c.Up != nil {
					state = map[bool]string{true: s.t("bot.up", nil), false: s.t("bot.down", nil)}[*c.Up]
				}
				sb.WriteString(e(s.t("bot.site_uptime", map[string]any{"state": state, "ms": c.LastMS, "pct": fmt.Sprintf("%.2f", c.Uptime*100)})) + "\n")
				if c.LastErr != "" && c.Up != nil && !*c.Up {
					sb.WriteString("⚠️ " + e(plainDetail(s.l, c.LastErr)) + "\n")
				}
			}
		}
		meta := a.secMeta(host)["site:"+args["id"]]
		sb.WriteString(e(s.t("bot.site_preset", map[string]any{"preset": firstNonEmpty(T(s.l, "secu.preset_"+meta.Preset, nil), s.t("bot.none", nil))})) + "\n")
		var acts []notify.Action
		if !watched && can("monitor.manage") {
			acts = append(acts, a.button(s.chat, "📈 "+s.t("bot.add_uptime", nil), "run",
				runArgs("uptime.set", "local", s.t("bot.add_uptime", nil), "site", map[string]any{"name": st.Primary(), "kind": "http", "target": "https://" + st.Primary(), "interval": 60}, false, map[string]string{"id": args["id"]}), 0))
		}
		if st.Target.Type == "container" && st.Target.Container != "" {
			acts = append(acts, btn("📦 "+st.Target.Container, "container", 0, "name", st.Target.Container))
		}
		return sb.String(), append(acts, btn("↩︎ "+s.t("bot.back", nil), "sites", 1))

	case "containers":
		if !can("containers.view") {
			return e(s.t("bot.forbidden", nil)), nil
		}
		cs, err := a.containers(ctx, host)
		if err != nil {
			e2 := errs.From(err)
			return "❌ " + e(T(s.l, e2.Code, e2.Params)), a.hostButtons(s, "containers", host)
		}
		sort.Slice(cs, func(i, j int) bool {
			if (cs[i].State == "running") != (cs[j].State == "running") {
				return cs[i].State != "running" // the stopped ones first: they need a look
			}
			return cs[i].Name < cs[j].Name
		})
		run := 0
		for _, c := range cs {
			if c.State == "running" {
				run++
			}
		}
		var sb strings.Builder
		sb.WriteString(b(s.t("bot.cmd_containers", nil)+" · "+s.hostName(host)) + "\n" + e(s.t("bot.running_of", map[string]any{"n": run, "total": len(cs)})) + "\n")
		var acts []notify.Action
		for i, c := range cs {
			if i >= 40 {
				sb.WriteString("\n" + e(s.t("bot.more_in_panel", map[string]any{"n": len(cs) - 40})))
				break
			}
			acts = append(acts, btn(stateIcon(c.State)+" "+truncate(c.Name, 22), "container", 10+i/2, "name", c.Name))
		}
		return sb.String(), append(acts, a.hostButtons(s, "containers", host)...)

	case "container":
		c, err := a.findContainer(ctx, host, args["name"])
		if err != nil {
			return e(s.t("bot.gone", nil)), []notify.Action{btn("↩︎ "+s.t("bot.back", nil), "containers", 0)}
		}
		var sb strings.Builder
		sb.WriteString(stateIcon(c.State) + " " + b(c.Name) + "\n")
		sb.WriteString(e(s.t("bot.ct_state", map[string]any{"state": c.Status})) + "\n")
		sb.WriteString(e(s.t("bot.ct_image", map[string]any{"image": c.Image})) + "\n")
		if c.Project != "" {
			sb.WriteString(e(s.t("bot.ct_project", map[string]any{"project": c.Project})) + "\n")
		}
		if c.RestartCount > 0 {
			sb.WriteString(e(s.t("bot.ct_restarts", map[string]any{"n": c.RestartCount})) + "\n")
		}
		var ports []string
		for _, p := range c.Ports {
			if p.Public > 0 {
				ports = append(ports, fmt.Sprintf("%d→%d", p.Public, p.Private))
			}
		}
		if len(ports) > 0 {
			sb.WriteString(e(s.t("bot.ct_ports", map[string]any{"ports": strings.Join(ports, ", ")})) + "\n")
		}
		var acts []notify.Action
		name := map[string]any{"name": c.Name}
		ex := map[string]string{"name": c.Name}
		if can("containers.manage") {
			if c.State == "running" {
				acts = append(acts, a.button(s.chat, "🔄 "+s.t("bot.restart", nil), "run", runArgs("container.restart", host, s.t("bot.restart", nil)+" "+c.Name, "container", name, false, ex), 0),
					a.button(s.chat, "⏹ "+s.t("bot.stop", nil), "run", runArgs("container.stop", host, s.t("bot.stop", nil)+" "+c.Name, "container", name, true, ex), 0))
			} else {
				acts = append(acts, a.button(s.chat, "▶️ "+s.t("bot.start", nil), "run", runArgs("container.start", host, s.t("bot.start", nil)+" "+c.Name, "container", name, false, ex), 0))
			}
		}
		acts = append(acts, a.button(s.chat, "📜 "+s.t("bot.logs", nil), "logs", map[string]string{"host": host, "name": c.Name}, 0),
			btn("↩︎ "+s.t("bot.back", nil), "containers", 1))
		return sb.String(), acts

	case "apps":
		if !can("store.install") {
			return e(s.t("bot.forbidden", nil)), nil
		}
		var st struct {
			Items []struct {
				ID       string `json:"id"`
				Active   string `json:"active"`
				MemBytes int64  `json:"mem_bytes"`
			} `json:"items"`
		}
		a.call(ctx, host, "GET", "/v1/native-apps", nil, &st)
		rows := a.nappRows(host)
		var sb strings.Builder
		sb.WriteString(b(s.t("bot.cmd_apps", nil)+" · "+s.hostName(host)) + "\n\n")
		var acts []notify.Action
		for i, r := range rows {
			active := "unknown"
			var mem int64
			for _, x := range st.Items {
				if x.ID == r.ID {
					active, mem = x.Active, x.MemBytes
				}
			}
			icon := map[string]string{"active": "🟢", "failed": "🔴", "inactive": "⚪️"}[active]
			sb.WriteString(firstNonEmpty(icon, "⚪️") + " " + b(nappName(r.ID)) + " " + e(r.Version))
			if mem > 0 {
				sb.WriteString(" · " + humanBytes(mem))
			}
			sb.WriteString("\n")
			if i < 30 {
				acts = append(acts, btn(firstNonEmpty(icon, "⚪️")+" "+truncate(nappName(r.ID), 22), "app", 10+i/2, "id", r.ID))
			}
		}
		if len(rows) == 0 {
			sb.WriteString(e(s.t("bot.none", nil)))
		}
		return sb.String(), append(acts, a.hostButtons(s, "apps", host)...)

	case "app":
		r, _, ok := a.nappGet(host, args["id"])
		if !ok {
			return e(s.t("bot.gone", nil)), []notify.Action{btn("↩︎ "+s.t("bot.back", nil), "apps", 0)}
		}
		var sb strings.Builder
		sb.WriteString("🧩 " + b(nappName(r.ID)) + " " + e(r.Version) + "\n")
		if r.URL != "" {
			sb.WriteString(e(r.URL) + "\n")
		}
		if r.Port > 0 {
			sb.WriteString(e(s.t("bot.app_port", map[string]any{"port": r.Port})) + "\n")
		}
		var acts []notify.Action
		if can("store.install") {
			for i, act := range []string{"restart", "stop", "start"} {
				p := map[string]any{"id": r.ID, "action": act}
				label := s.t("bot."+act, nil) + " " + nappName(r.ID)
				acts = append(acts, a.button(s.chat, map[string]string{"restart": "🔄 ", "stop": "⏹ ", "start": "▶️ "}[act]+s.t("bot."+act, nil), "run",
					runArgs("napp.power", host, label, "app", p, act == "stop", map[string]string{"id": r.ID}), i/3))
			}
		}
		return sb.String(), append(acts, btn("↩︎ "+s.t("bot.back", nil), "apps", 1))

	case "plugins":
		if !can("extensions.use") {
			return e(s.t("bot.forbidden", nil)), nil
		}
		ps := a.plugins(ctx)
		var sb strings.Builder
		sb.WriteString(b(s.t("bot.cmd_plugins", nil)) + "\n\n")
		var acts []notify.Action
		for i, p := range ps {
			icon := map[bool]string{true: "🟢", false: "⚪️"}[p.Running && !p.Asleep]
			if p.Asleep {
				icon = "💤"
			}
			sb.WriteString(icon + " " + b(pluginTitle(p, s.l)) + " " + e(p.Version))
			if p.RunMode != "" {
				sb.WriteString(" · " + e(s.t("bot.mode_"+p.RunMode, nil)))
			}
			sb.WriteString("\n")
			if i < 30 {
				acts = append(acts, btn(icon+" "+truncate(pluginTitle(p, s.l), 22), "plugin", 10+i/2, "id", p.ID))
			}
		}
		if len(ps) == 0 {
			sb.WriteString(e(s.t("bot.none", nil)))
		}
		return sb.String(), acts

	case "plugin":
		var p *pluginView
		for _, x := range a.plugins(ctx) {
			if x.ID == args["id"] {
				x := x
				p = &x
			}
		}
		if p == nil {
			return e(s.t("bot.gone", nil)), []notify.Action{btn("↩︎ "+s.t("bot.back", nil), "plugins", 0)}
		}
		var sb strings.Builder
		sb.WriteString("🔌 " + b(pluginTitle(*p, s.l)) + " " + e(p.Version) + "\n")
		if d := p.Description[s.l]; d != "" {
			sb.WriteString(e(d) + "\n")
		}
		state := map[bool]string{true: s.t("bot.up", nil), false: s.t("bot.stopped", nil)}[p.Running]
		if p.Asleep {
			state = s.t("bot.asleep", nil)
		}
		sb.WriteString(e(s.t("bot.plugin_state", map[string]any{"state": state, "mode": s.t("bot.mode_"+firstNonEmpty(p.RunMode, "always"), nil)})) + "\n")
		var acts []notify.Action
		if can("extensions.manage") && p.Kind != "extension" {
			for _, m := range []string{"always", "sleep", "off"} {
				if m == p.RunMode {
					continue
				}
				acts = append(acts, a.button(s.chat, s.t("bot.set_mode_"+m, nil), "run",
					runArgs("plugin.run", "local", s.t("bot.set_mode_"+m, nil)+" "+pluginTitle(*p, s.l), "plugin", map[string]any{"id": p.ID, "mode": m}, m == "off", map[string]string{"id": p.ID}), 0))
			}
		}
		return sb.String(), append(acts, btn("↩︎ "+s.t("bot.back", nil), "plugins", 1))

	case "bans":
		if !can("network.view") {
			return e(s.t("bot.forbidden", nil)), nil
		}
		now := time.Now().Unix()
		list := a.bans(`WHERE host=? AND revoked_at=0 AND (expires_at=0 OR expires_at>?) ORDER BY id DESC LIMIT 15`, host, now)
		var total int
		a.db.QueryRow(`SELECT COUNT(*) FROM bans WHERE host=? AND revoked_at=0 AND (expires_at=0 OR expires_at>?)`, host, now).Scan(&total)
		var sb strings.Builder
		sb.WriteString(b(s.t("bot.bans_n", map[string]any{"n": total})) + "\n\n")
		var acts []notify.Action
		for i, x := range list {
			until := s.t("bot.forever", nil)
			if x.ExpiresAt > 0 {
				until = time.Unix(x.ExpiresAt, 0).Format("01-02 15:04")
			}
			reason := x.Reason
			if r, ok := strings.CutPrefix(reason, "threat:"); ok {
				reason = T(s.l, "ban.reason_threat", map[string]any{"score": r})
			}
			sb.WriteString("⛔ <code>" + e(x.Addr) + "</code> · " + e(firstNonEmpty(reason, T(s.l, "network.bsrc_"+x.Source, nil))) + " · " + e(until) + "\n")
			if can("network.manage") && i < 10 {
				acts = append(acts, a.button(s.chat, "✅ "+x.Addr, "run", runArgs("ban.remove", host, s.t("bot.unban", nil)+" "+x.Addr, "bans", map[string]any{"id": x.ID}, false, nil), 10+i/2))
			}
		}
		sb.WriteString("\n" + e(s.t("bot.ban_hint", nil)))
		return sb.String(), append(acts, a.hostButtons(s, "bans", host)...)

	case "backups":
		if !can("backup.view") {
			return e(s.t("bot.forbidden", nil)), nil
		}
		jobs, _ := a.backupJobs()
		var sb strings.Builder
		sb.WriteString(b(s.t("bot.cmd_backups", nil)) + "\n\n")
		var acts []notify.Action
		for i, j := range jobs {
			icon, last := "⚪️", s.t("bot.never", nil)
			if j.LastRun != nil {
				icon = map[string]string{"done": "🟢", "failed": "🔴", "running": "⏳"}[j.LastRun.Status]
				last = ago(s.l, j.LastRun.Started)
				if j.LastRun.Status == "done" && j.LastRun.Bytes > 0 {
					last += " · " + humanBytes(j.LastRun.Bytes)
				}
			}
			sb.WriteString(firstNonEmpty(icon, "⚪️") + " " + b(j.Name) + " · " + e(s.hostName(j.Host)) + "\n   " + e(last) + "\n")
			if j.LastRun != nil && j.LastRun.Status == "failed" && j.LastRun.Message != "" {
				sb.WriteString("   ⚠️ " + e(plainDetail(s.l, j.LastRun.Message)) + "\n")
			}
			if can("backup.manage") && i < 10 {
				acts = append(acts, a.button(s.chat, "💾 "+truncate(j.Name, 20), "run", runArgs("backup.run", "local", s.t("bot.backup_now", nil)+" "+j.Name, "backups", map[string]any{"id": j.ID}, false, nil), 10+i/2))
			}
		}
		if len(jobs) == 0 {
			sb.WriteString(e(s.t("bot.none", nil)))
		}
		return sb.String(), acts

	case "mute":
		p := a.channelPrefsOf(s.ch.id)
		text := b(s.t("bot.cmd_mute", nil)) + "\n\n"
		if p.PausedUntil > time.Now().Unix() {
			text += "🔕 " + e(s.t("bot.paused_until", map[string]any{"at": time.Unix(p.PausedUntil, 0).Format("01-02 15:04")}))
		} else {
			text += "🔔 " + e(s.t("bot.not_paused", nil))
		}
		var acts []notify.Action
		for i, h := range []int{1, 4, 8, 24} {
			acts = append(acts, a.button(s.chat, s.t("bot.pause_h", map[string]any{"hours": h}), "pause", map[string]string{"hours": strconv.Itoa(h)}, i/2))
		}
		if p.PausedUntil > time.Now().Unix() {
			acts = append(acts, a.button(s.chat, "🔔 "+s.t("bot.resume", nil), "pause", map[string]string{"hours": "0"}, 2))
		}
		return text, acts

	case "settings":
		return a.botSettings(s)
	case "settings_cat":
		return a.botSettingsCat(s, args["cat"])
	}
	return a.botPage(ctx, s, "home", nil)
}

// ---- notification settings, from the bot ----

func (a *App) botSettings(s *botSession) (string, []notify.Action) {
	p := a.channelPrefsOf(s.ch.id)
	var cats []string
	var raw string
	a.db.QueryRow(`SELECT categories FROM notify_channels WHERE id=?`, s.ch.id).Scan(&raw)
	json.Unmarshal([]byte(raw), &cats)
	var sb strings.Builder
	sb.WriteString(b(s.t("bot.settings_title", nil)) + "\n\n")
	sb.WriteString(e(s.t("bot.level", map[string]any{"level": s.t("bot.level_"+firstNonEmpty(p.MinSeverity, "all"), nil)})) + "\n")
	sb.WriteString(e(s.t("bot.quiet", map[string]any{"quiet": firstNonEmpty(p.Quiet, s.t("bot.off", nil))})) + "\n")
	sb.WriteString("\n" + e(s.t("bot.settings_hint", nil)))
	next := map[string]string{"": "warn", "warn": "critical", "critical": ""}[p.MinSeverity]
	quietNext := map[string]string{"": "23:00-07:00", "23:00-07:00": "22:00-08:00", "22:00-08:00": ""}[p.Quiet]
	acts := []notify.Action{
		a.button(s.chat, "🎚 "+s.t("bot.level_btn", map[string]any{"level": s.t("bot.level_"+firstNonEmpty(next, "all"), nil)}), "pref", map[string]string{"set": "level", "v": next}, 0),
		a.button(s.chat, "🌙 "+s.t("bot.quiet_btn", map[string]any{"quiet": firstNonEmpty(quietNext, s.t("bot.off", nil))}), "pref", map[string]string{"set": "quiet", "v": quietNext}, 0),
	}
	for i, c := range alertCategories {
		on := contains(cats, c)
		acts = append(acts, a.button(s.chat, map[bool]string{true: "✅ ", false: "⬜️ "}[on]+T(s.l, "monitor.cat_"+c, nil), "page", map[string]string{"p": "settings_cat", "cat": c}, 10+i/3))
	}
	return sb.String(), acts
}

func (a *App) botSettingsCat(s *botSession, cat string) (string, []notify.Action) {
	p := a.channelPrefsOf(s.ch.id)
	var cats []string
	var raw string
	a.db.QueryRow(`SELECT categories FROM notify_channels WHERE id=?`, s.ch.id).Scan(&raw)
	json.Unmarshal([]byte(raw), &cats)
	on := contains(cats, cat)
	text := b(T(s.l, "monitor.cat_"+cat, nil)) + "\n" + e(s.t(map[bool]string{true: "bot.cat_on", false: "bot.cat_off"}[on], nil))
	acts := []notify.Action{a.button(s.chat, map[bool]string{true: "⬜️ " + s.t("bot.cat_turn_off", nil), false: "✅ " + s.t("bot.cat_turn_on", nil)}[on], "pref",
		map[string]string{"set": "cat", "cat": cat, "v": map[bool]string{true: "0", false: "1"}[on], "back": "settings_cat"}, 0)}
	if on {
		i := 0
		for _, r := range a.alertRules() {
			if r.Category != cat {
				continue
			}
			want := p.wants(r.Key, "critical", time.Unix(0, 0)) || contains(optInRules, r.Key) && contains(p.On, r.Key)
			acts = append(acts, a.button(s.chat, map[bool]string{true: "✅ ", false: "⬜️ "}[want]+T(s.l, "monitor.rule_"+r.Key, nil), "pref",
				map[string]string{"set": "rule", "rule": r.Key, "v": map[bool]string{true: "0", false: "1"}[want], "back": "settings_cat", "cat": cat}, 10+i))
			i++
		}
	}
	return text, append(acts, a.button(s.chat, "↩︎ "+s.t("bot.back", nil), "page", map[string]string{"p": "settings"}, 90))
}

func (a *App) botPref(s *botSession, args map[string]string) {
	p := a.channelPrefsOf(s.ch.id)
	switch args["set"] {
	case "level":
		p.MinSeverity = args["v"]
	case "quiet":
		p.Quiet = args["v"]
	case "rule":
		r := args["rule"]
		on := args["v"] == "1"
		if contains(optInRules, r) {
			p.On = toggleIn(p.On, r, on)
		} else {
			p.Off = toggleIn(p.Off, r, !on)
		}
	case "cat":
		var cats []string
		var raw string
		a.db.QueryRow(`SELECT categories FROM notify_channels WHERE id=?`, s.ch.id).Scan(&raw)
		json.Unmarshal([]byte(raw), &cats)
		if contains(alertCategories, args["cat"]) {
			cats = toggleIn(cats, args["cat"], args["v"] == "1")
			b, _ := json.Marshal(cats)
			a.db.Exec(`UPDATE notify_channels SET categories=? WHERE id=?`, string(b), s.ch.id)
		}
	}
	if validPrefs(p) {
		a.saveChannelPrefs(s.ch.id, p)
	}
}

func toggleIn(list []string, v string, in bool) []string {
	out := []string{}
	for _, x := range list {
		if x != v {
			out = append(out, x)
		}
	}
	if in {
		out = append(out, v)
	}
	return out
}

// ---- /ban ----

func (a *App) botBanCommand(ctx context.Context, s *botSession, rest string) {
	f := strings.Fields(rest)
	if len(f) == 0 {
		a.botShow(ctx, s, "bans", nil)
		return
	}
	addr := f[0]
	if net.ParseIP(addr) == nil {
		if _, _, err := net.ParseCIDR(addr); err != nil {
			notify.TelegramShow(ctx, s.token, s.chat, 0, e(s.t("bot.ban_bad", map[string]any{"addr": addr})), nil)
			return
		}
	}
	hours := 24
	if len(f) > 1 {
		if h, err := strconv.Atoi(strings.TrimSuffix(f[1], "h")); err == nil && h >= 0 {
			hours = h
		}
	}
	when := s.t("bot.forever", nil)
	if hours > 0 {
		when = s.t("bot.hours", map[string]any{"n": hours})
	}
	a.botRun(ctx, s, runArgs("ban.add", "local", s.t("bot.ban_what", map[string]any{"addr": addr, "when": when}), "bans",
		map[string]any{"addr": addr, "minutes": hours * 60, "reason": "telegram"}, true, nil))
}

// ---- logs ----

func (a *App) botLogs(ctx context.Context, s *botSession, host, name string) {
	c, err := a.findContainer(ctx, host, name)
	if err != nil {
		return
	}
	ag, err := a.agent(host)
	if err != nil {
		return
	}
	rc, err := ag.Stream(ctx, "GET", "/v1/docker/containers/"+url.PathEscape(c.ID)+"/logs?tail=30", nil)
	if err != nil {
		return
	}
	defer rc.Close()
	var lines []string
	_ = streamLogLines(rc, func(l docker.LogLine) bool {
		lines = append(lines, l.Line)
		return true
	})
	text := strings.Join(lines, "\n")
	if r := []rune(text); len(r) > 3500 {
		text = "…" + string(r[len(r)-3500:])
	}
	if text == "" {
		text = s.t("bot.no_logs", nil)
	}
	notify.TelegramShow(ctx, s.token, s.chat, 0, "📜 "+b(name)+"\n<pre>"+e(text)+"</pre>",
		[]notify.Action{a.button(s.chat, "↩︎ "+name, "page", map[string]string{"p": "container", "host": host, "name": name}, 0)})
}

// ---- buttons on alerts ----

// alertActions: what can be done about an alert, right from the message.
func (a *App) alertActions(c notifyChannel, ev alertEvent) []notify.Action {
	chat, l := c.cfg.ChatID, c.locale
	host := firstNonEmpty(ev.Host, "local")
	parts := strings.SplitN(ev.Key, ":", 3) // rule:subject[:n]
	subj := ""
	if len(parts) > 1 {
		subj = parts[1]
	}
	var acts []notify.Action
	str := func(k string) string { v, _ := ev.Params[k].(string); return v }
	switch ev.Rule {
	case "container_down", "container_restarting":
		if n := str("container"); n != "" {
			acts = append(acts, a.button(chat, "🔄 "+T(l, "bot.restart", nil), "run", runArgs(map[bool]string{true: "container.start", false: "container.restart"}[ev.Rule == "container_down"],
				host, T(l, "bot.restart", nil)+" "+n, "container", map[string]any{"name": n}, false, map[string]string{"name": n}), 0),
				a.button(chat, "📜 "+T(l, "bot.logs", nil), "logs", map[string]string{"host": host, "name": n}, 0),
				a.button(chat, "📦 "+n, "page", map[string]string{"p": "container", "host": host, "name": n}, 0))
		}
	case "backup_failed":
		if id, err := strconv.ParseInt(subj, 10, 64); err == nil {
			acts = append(acts, a.button(chat, "🔁 "+T(l, "bot.retry_backup", nil), "run", runArgs("backup.run", "local", T(l, "bot.backup_now", nil)+" "+str("job"), "backups", map[string]any{"id": id}, false, nil), 0))
		}
	case "sec_stranger", "sec_malicious", "sec_suspicious", "sec_attack":
		if ip := str("addr"); net.ParseIP(ip) != nil {
			acts = append(acts, a.button(chat, "⛔ "+T(l, "bot.ban_24h", nil), "run",
				runArgs("ban.add", host, T(l, "bot.ban_what", map[string]any{"addr": ip, "when": T(l, "bot.hours", map[string]any{"n": 24})}), "bans",
					map[string]any{"addr": ip, "minutes": 24 * 60, "reason": "telegram"}, true, nil), 0))
		}
	case "ban_added":
		if id, err := strconv.ParseInt(subj, 10, 64); err == nil {
			acts = append(acts, a.button(chat, "✅ "+T(l, "bot.unban", nil), "run", runArgs("ban.remove", host, T(l, "bot.unban", nil)+" "+str("addr"), "bans", map[string]any{"id": id}, false, nil), 0))
		}
	case "site_down", "cert_expiring":
		acts = append(acts, a.button(chat, "🌐 "+T(l, "bot.cmd_sites", nil), "page", map[string]string{"p": "sites", "host": host}, 0))
	case "mem_high", "disk_high", "host_offline":
		acts = append(acts, a.button(chat, "📊 "+T(l, "bot.cmd_status", nil), "page", map[string]string{"p": "status"}, 0))
	}
	return append(acts, a.button(chat, "🔕 "+T(l, "bot.snooze_1h", nil), "snooze", map[string]string{"rule": ev.Rule, "hours": "1"}, 1),
		a.button(chat, "🏠 "+T(l, "bot.menu", nil), "page", map[string]string{"p": "home"}, 1))
}

// ---- small helpers ----

func stateIcon(state string) string {
	switch state {
	case "running":
		return "🟢"
	case "restarting":
		return "🟠"
	case "paused":
		return "⏸"
	}
	return "🔴"
}

func siteUp(st Site, checks []uptimeCheck) *bool {
	for _, c := range checks {
		if u, err := url.Parse(c.Target); err == nil && contains(st.Domains, u.Hostname()) && c.Up != nil {
			return c.Up
		}
	}
	return nil
}

func siteTargetText(st Site) string {
	t := st.Target
	switch t.Type {
	case "container":
		return t.Container
	case "project":
		return t.Project
	case "static", "php":
		return t.Type
	case "address":
		return strings.Join(t.Upstreams, ", ")
	}
	return t.Type
}

func nappName(id string) string {
	if m, ok := nativeapp.Get(id); ok && m.Name != "" {
		return m.Name
	}
	return id
}

func pluginTitle(p pluginView, l string) string {
	return firstNonEmpty(p.Name[l], p.Name["en"], p.Name["zh-CN"], p.ID)
}

func ago(l string, ts int64) string {
	d := time.Since(time.Unix(ts, 0))
	switch {
	case d < time.Minute:
		return T(l, "bot.just_now", nil)
	case d < time.Hour:
		return T(l, "bot.min_ago", map[string]any{"n": int(d.Minutes())})
	case d < 48*time.Hour:
		return T(l, "bot.h_ago", map[string]any{"n": int(d.Hours())})
	}
	return T(l, "bot.d_ago", map[string]any{"n": int(d.Hours() / 24)})
}

// statusLine: one line for a server.
func (a *App) statusLine(s *botSession, host string) string {
	h, at := a.metrics.latestOf(host)
	if time.Since(at) > 30*time.Second {
		return s.t("bot.offline", map[string]any{"host": s.hostName(host)})
	}
	used, total := diskOf(h)
	return s.t("bot.status_line", map[string]any{"host": s.hostName(host), "cpu": int(h.CPU), "mem": pct(h.MemUsed, h.MemTotal), "disk": pct(used, total)})
}

func pct(a, b int64) int {
	if b <= 0 {
		return 0
	}
	return int(a * 100 / b)
}

// diskOf: the root file system's use.
func diskOf(h metrics.Host) (used, total int64) {
	for _, d := range h.Disks {
		if d.Mount == "/" {
			return d.Used, d.Total
		}
	}
	if len(h.Disks) > 0 {
		return h.Disks[0].Used, h.Disks[0].Total
	}
	return 0, 0
}

// statusDetail: a server in a few lines.
func (a *App) statusDetail(ctx context.Context, s *botSession, host string) string {
	h, at := a.metrics.latestOf(host)
	if time.Since(at) > 30*time.Second {
		return s.t("bot.offline", map[string]any{"host": s.hostName(host)})
	}
	used, total := diskOf(h)
	lines := []string{
		s.t("bot.st_cpu", map[string]any{"cpu": int(h.CPU), "cores": h.Cores, "load": fmt.Sprintf("%.2f / %.2f / %.2f", h.Load[0], h.Load[1], h.Load[2])}),
		s.t("bot.st_mem", map[string]any{"used": humanBytes(h.MemUsed), "total": humanBytes(h.MemTotal), "pct": pct(h.MemUsed, h.MemTotal)}),
		s.t("bot.st_disk", map[string]any{"used": humanBytes(used), "total": humanBytes(total), "pct": pct(used, total)}),
		s.t("bot.st_uptime", map[string]any{"days": h.Uptime / 86400, "hours": h.Uptime % 86400 / 3600}),
	}
	if cs, err := a.containers(ctx, host); err == nil {
		n := 0
		for _, c := range cs {
			if c.State == "running" {
				n++
			}
		}
		lines = append(lines, s.t("bot.st_containers", map[string]any{"n": n, "total": len(cs)}))
	}
	if sites, err := a.sites(host); err == nil {
		checks, _ := a.uptimeChecks(false)
		down := 0
		for _, st := range sites {
			if up := siteUp(st, checks); up != nil && !*up {
				down++
			}
		}
		lines = append(lines, s.t("bot.st_sites", map[string]any{"n": len(sites), "down": down}))
	}
	return strings.Join(lines, "\n")
}

// ---- setting a channel up ----

func init() {
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		// checks a bot token and finds the chat that last wrote to it (after /start), so
		// nobody has to look up a Chat ID
		mux.HandleFunc("POST /api/v1/me/channels/telegram/find", a.authed("", func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				BotToken string `json:"bot_token"`
			}
			if err := readJSON(r, &in); err != nil || strings.TrimSpace(in.BotToken) == "" {
				a.fail(w, r, errs.New(400, "notify.bad_channel"))
				return
			}
			tok := strings.TrimSpace(in.BotToken)
			ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
			defer cancel()
			name, err := notify.TelegramMe(ctx, tok)
			if err != nil {
				a.fail(w, r, errs.New(400, "notify.tg_bad_token", "detail", err.Error()))
				return
			}
			st := a.bot()
			st.mu.Lock()
			busy := st.polling[tok]
			st.mu.Unlock()
			if busy { // the panel already listens on this bot: its chats are the channels'
				a.fail(w, r, errs.New(409, "notify.tg_in_use", "bot", name))
				return
			}
			id, chat, err := notify.TelegramFindChat(ctx, tok)
			if err != nil {
				a.fail(w, r, errs.New(502, "notify.send_failed", "detail", err.Error()))
				return
			}
			writeJSON(w, 200, map[string]string{"bot": name, "chat_id": id, "chat_name": chat})
		}))
	})
}
