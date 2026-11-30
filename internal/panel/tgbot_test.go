package panel

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wangsirco/berth/internal/panel/notify"
)

func TestChannelPrefsWants(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)
	var p channelPrefs
	if !p.wants("disk_high", "warn", now) || p.wants("change_done", "info", now) {
		t.Fatal("defaults: everything but the opt-in items")
	}
	p.On = []string{"change_done"}
	p.Off = []string{"disk_high"}
	if p.wants("disk_high", "warn", now) || !p.wants("change_done", "info", now) {
		t.Fatal("single items")
	}
	p = channelPrefs{MinSeverity: "warn"}
	if p.wants("new_login", "info", now) || !p.wants("mem_high", "warn", now) {
		t.Fatal("level")
	}
	p = channelPrefs{Quiet: "11:00-13:00"}
	if p.wants("mem_high", "warn", now) || !p.wants("container_down", "critical", now) {
		t.Fatal("quiet hours hold all but critical")
	}
	p = channelPrefs{PausedUntil: now.Add(time.Hour).Unix()}
	if p.wants("container_down", "critical", now) {
		t.Fatal("paused")
	}
	p = channelPrefs{Snooze: map[string]int64{"mem_high": now.Add(time.Hour).Unix()}}
	if p.wants("mem_high", "warn", now) || !p.wants("disk_high", "warn", now) {
		t.Fatal("snooze is per item")
	}
}

// fakeTelegram records what the bot sends and hands it the updates queued in in.
type fakeTelegram struct {
	chat string // the chat the last message went to
	mu   sync.Mutex
	sent []string
	in   []map[string]any
	srv  *httptest.Server
}

func newFakeTelegram(t *testing.T) *fakeTelegram {
	f := &fakeTelegram{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/getUpdates") {
			res := f.in
			f.in = nil
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": res})
			return
		}
		f.sent = append(f.sent, r.URL.Path+" "+string(b))
		w.Write([]byte(`{"ok":true,"result":{"username":"berth_test_bot"}}`))
	}))
	t.Cleanup(f.srv.Close)
	notify.SetTelegramAPI(f.srv.URL)
	return f
}

func (f *fakeTelegram) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.sent) - 1; i >= 0; i-- { // the last message shown, not a button's toast
		if strings.Contains(f.sent[i], "sendMessage") || strings.Contains(f.sent[i], "editMessageText") {
			return f.sent[i]
		}
	}
	return ""
}

var buttonRe = regexp.MustCompile(`"callback_data":"(x:[0-9a-f]+)","text":"([^"]*)"`)

// press finds a button by part of its label in the last message and presses it.
func (f *fakeTelegram) press(t *testing.T, a *App, label string) {
	t.Helper()
	for _, m := range buttonRe.FindAllStringSubmatch(f.last(), -1) {
		if strings.Contains(m[2], label) {
			byChat := map[string]notifyChannel{}
			for _, ch := range a.telegramChannels() {
				byChat[ch.cfg.ChatID] = ch
			}
			a.botHandle(context.Background(), "T", byChat, notify.Update{Callback: &notify.Callback{ID: "c", Data: m[1], ChatID: f.chat, MessageID: 9}})
			return
		}
	}
	t.Fatalf("no button %q in %s", label, f.last())
}

func (f *fakeTelegram) say(a *App, chat, text string) {
	f.chat = chat
	byChat := map[string]notifyChannel{}
	for _, ch := range a.telegramChannels() {
		byChat[ch.cfg.ChatID] = ch
	}
	a.botHandle(context.Background(), "T", byChat, notify.Update{Message: &notify.TgMessage{ChatID: chat, Text: text}})
}

func TestTelegramBot(t *testing.T) {
	c := newTC(t)
	a := c.app
	boss := c.mkUser("boss", "pw-boss-123456", RoleSuper)
	viewer := c.mkUser("viewer", "pw-viewer-123456", RoleAdmin)
	viewer.Perms = []string{"overview.view"}
	a.saveUser(viewer)
	f := newFakeTelegram(t)
	add := func(uid int64, chat string) int64 {
		cfg, _ := json.Marshal(notify.Config{Kind: "telegram", BotToken: "T", ChatID: chat})
		enc, _ := a.seal(cfg)
		res, _ := a.db.Exec(`INSERT INTO notify_channels(user_id, kind, name, cfg_enc, categories, created_at) VALUES(?,?,?,?,?,?)`, uid, "telegram", "tg", enc, `["resources","security","changes"]`, time.Now().Unix())
		id, _ := res.LastInsertId()
		return id
	}
	chID := add(boss.ID, "42")
	add(viewer.ID, "43")

	// a stranger's chat learns only its own id
	f.say(a, "99", "/start")
	if !strings.Contains(f.last(), "99") || strings.Contains(f.last(), "inline_keyboard\":[[") {
		t.Fatalf("stranger: %s", f.last())
	}
	// the menu
	f.say(a, "42", "/menu")
	if !strings.Contains(f.last(), "sendMessage") || !strings.Contains(f.last(), "boss") {
		t.Fatalf("menu: %s", f.last())
	}
	// notification settings from the bot: level, then one item off
	f.press(t, a, "通知设置")
	f.press(t, a, "重要以上")
	if p := a.channelPrefsOf(chID); p.MinSeverity != "warn" {
		t.Fatalf("level not saved: %+v", p)
	}
	f.press(t, a, "资源")
	f.press(t, a, "磁盘")
	if p := a.channelPrefsOf(chID); !contains(p.Off, "disk_high") {
		t.Fatalf("item not turned off: %+v", p)
	}
	// pause
	f.say(a, "42", "/mute")
	f.press(t, a, "暂停 4 小时")
	if p := a.channelPrefsOf(chID); p.PausedUntil < time.Now().Add(3*time.Hour).Unix() {
		t.Fatalf("not paused: %+v", p)
	}
	// /ban asks first, then bans as the owner, via telegram
	f.say(a, "42", "/ban 203.0.113.9 2")
	if !strings.Contains(f.last(), "203.0.113.9") {
		t.Fatalf("no confirmation: %s", f.last())
	}
	if n := len(a.bans(`WHERE addr='203.0.113.9'`)); n != 0 {
		t.Fatal("banned before confirming")
	}
	f.press(t, a, "确定")
	bs := a.bans(`WHERE addr='203.0.113.9'`)
	if len(bs) != 1 || bs[0].ExpiresAt == 0 {
		t.Fatalf("not banned for 2 h: %+v (%s)", bs, f.last())
	}
	var via string
	a.db.QueryRow(`SELECT via FROM changes WHERE kind='ban.add' ORDER BY ts DESC LIMIT 1`).Scan(&via)
	if via != "telegram" {
		t.Fatalf("recorded via %q", via)
	}
	// the channel's own log: the ban (with its risk and whether it can be undone) and the
	// settings changed from the bot; the other person's channel shows none of it
	log := a.channelLog(chID, 30)
	var sawBan, sawSet bool
	for _, op := range log {
		if strings.Contains(op.Title["zh-CN"], "封禁") && op.Via == "telegram" && op.Who == "boss" && op.Risk != "" {
			sawBan = true
		}
		if strings.Contains(op.Summary["zh-CN"], "暂停所有通知") {
			sawSet = true
		}
	}
	if !sawBan || !sawSet {
		t.Fatalf("channel log: %+v", log)
	}
	var otherID int64
	a.db.QueryRow(`SELECT id FROM notify_channels WHERE user_id=?`, viewer.ID).Scan(&otherID)
	if len(a.channelLog(otherID, 30)) != 0 {
		t.Fatal("another channel shows these")
	}
	// someone without the permission is refused
	f.say(a, "43", "/ban 203.0.113.10")
	if !strings.Contains(f.last(), "没有这个权限") || !strings.Contains(f.last(), `"chat_id":"43"`) {
		t.Fatalf("viewer not told: %s", f.last())
	}
	if len(a.bans(`WHERE addr='203.0.113.10'`)) != 0 {
		t.Fatal("viewer banned")
	}
}

// Every alert item and category has a name in every language, in the panel and the bot.
func TestAlertNames(t *testing.T) {
	for _, l := range Locales {
		b, err := os.ReadFile("../../web/src/i18n/" + l + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var web map[string]string
		json.Unmarshal(b, &web)
		keys := []string{}
		for _, r := range defaultRules {
			keys = append(keys, "monitor.rule_"+r.Key)
			if _, ok := web["monitor.rule_"+r.Key+"_d"]; !ok {
				t.Errorf("web %s: monitor.rule_%s_d", l, r.Key)
			}
		}
		for _, c := range alertCategories {
			keys = append(keys, "monitor.cat_"+c)
		}
		for _, k := range keys {
			if _, ok := web[k]; !ok {
				t.Errorf("web %s: %s", l, k)
			}
			if _, ok := messages[l][k]; !ok {
				t.Errorf("panel %s: %s", l, k)
			}
		}
	}
}

func TestTelegramLogin(t *testing.T) {
	c := newTC(t)
	a := c.app
	boss := c.mkUser("boss", "pw-boss-123456", RoleSuper)
	f := newFakeTelegram(t)
	cfg, _ := json.Marshal(notify.Config{Kind: "telegram", BotToken: "T", ChatID: "42"})
	enc, _ := a.seal(cfg)
	res, _ := a.db.Exec(`INSERT INTO notify_channels(user_id, kind, name, cfg_enc, categories, created_at) VALUES(?,?,?,?,?,?)`, boss.ID, "telegram", "tg", enc, `[]`, time.Now().Unix())
	chID, _ := res.LastInsertId()
	start := func(user string) (string, string) {
		_, out := c.do("POST", "/api/v1/auth/telegram", map[string]string{"username": user})
		id, _ := out["id"].(string)
		sec, _ := out["secret"].(string)
		if id == "" || sec == "" {
			t.Fatalf("start: %v", out)
		}
		return id, sec
	}
	waitSent := func(want string) {
		for i := 0; i < 100 && !strings.Contains(f.last(), want); i++ {
			time.Sleep(20 * time.Millisecond)
		}
	}
	// login not allowed on the channel yet: nothing is sent, the answer looks the same
	id, sec := start("boss")
	time.Sleep(100 * time.Millisecond)
	if strings.Contains(f.last(), "登录") {
		t.Fatal("sent without permission")
	}
	if _, out := c.do("POST", "/api/v1/auth/telegram/"+id, map[string]string{"secret": sec}); out["stage"] != "waiting" {
		t.Fatalf("poll: %v", out)
	}
	start("nobody") // an unknown name answers alike
	// allowed: the bot asks, "not me" refuses
	a.saveChannelPrefs(chID, channelPrefs{Login: true})
	id, sec = start("boss")
	waitSent("是我")
	f.chat = "42"
	f.press(t, a, "不是我")
	if resp, _ := c.do("POST", "/api/v1/auth/telegram/"+id, map[string]string{"secret": sec}); resp.StatusCode != 401 {
		t.Fatalf("refused login: %d", resp.StatusCode)
	}
	// "it's me" signs in, once; a wrong secret gets nothing
	id, sec = start("boss")
	waitSent("是我")
	f.press(t, a, "是我")
	if resp, _ := c.do("POST", "/api/v1/auth/telegram/"+id, map[string]string{"secret": "x"}); resp.StatusCode != 404 {
		t.Fatalf("wrong secret: %d", resp.StatusCode)
	}
	resp, out := c.do("POST", "/api/v1/auth/telegram/"+id, map[string]string{"secret": sec})
	if resp.StatusCode != 200 || out["stage"] != "full" {
		t.Fatalf("login: %d %v", resp.StatusCode, out)
	}
	if resp, _ := c.do("GET", "/api/v1/me", nil); resp.StatusCode != 200 {
		t.Fatalf("no session: %d", resp.StatusCode)
	}
	if resp, _ := c.do("POST", "/api/v1/auth/telegram/"+id, map[string]string{"secret": sec}); resp.StatusCode == 200 {
		t.Fatal("one confirmation gave two sessions")
	}
	// an account with a second step still takes it
	boss.LoginMode = LoginPassword2FA
	a.saveUser(boss)
	a.db.Exec(`INSERT INTO totp(user_id, secret_enc, confirmed) VALUES(?, x'00', 1)`, boss.ID)
	c.do("POST", "/api/v1/auth/logout", nil)
	id, sec = start("boss")
	waitSent("是我")
	f.press(t, a, "是我")
	if _, out := c.do("POST", "/api/v1/auth/telegram/"+id, map[string]string{"secret": sec}); out["stage"] != "second_step" {
		t.Fatalf("second step skipped: %v", out)
	}
	// the channel's log shows the answers
	n := 0
	for _, op := range a.channelLog(chID, 30) {
		if strings.Contains(op.Summary["zh-CN"], "登录") {
			n++
		}
	}
	if n < 3 {
		t.Fatalf("log has %d sign-in answers", n)
	}
}
