package notify

// Telegram bot: the panel long-polls getUpdates for commands and button presses, answers
// them and edits its messages. Polling needs no public address.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Callback is one button press.
type Callback struct {
	ID        string
	Data      string
	ChatID    string
	MessageID int64
	FromName  string
	Text      string // the message's text, as shown
}

// TgMessage is one text message sent to the bot.
type TgMessage struct {
	ChatID   string
	FromName string
	Text     string
	ChatName string
}

// Update is a command or a button press.
type Update struct {
	Message  *TgMessage
	Callback *Callback
}

var pollClient = &http.Client{Timeout: 40 * time.Second}

type rawUpdate struct {
	UpdateID int64 `json:"update_id"`
	Message  *struct {
		Text string `json:"text"`
		From struct {
			Username  string `json:"username"`
			FirstName string `json:"first_name"`
		} `json:"from"`
		Chat struct {
			ID       int64  `json:"id"`
			Title    string `json:"title"`
			Username string `json:"username"`
			First    string `json:"first_name"`
		} `json:"chat"`
	} `json:"message"`
	CB *struct {
		ID   string `json:"id"`
		Data string `json:"data"`
		From struct {
			Username  string `json:"username"`
			FirstName string `json:"first_name"`
		} `json:"from"`
		Message *struct {
			MessageID int64  `json:"message_id"`
			Text      string `json:"text"`
			Chat      struct {
				ID int64 `json:"id"`
			} `json:"chat"`
		} `json:"message"`
	} `json:"callback_query"`
}

func getUpdates(ctx context.Context, token string, offset int64, wait int) ([]rawUpdate, error) {
	q := url.Values{"timeout": {strconv.Itoa(wait)}, "offset": {strconv.FormatInt(offset, 10)}, "allowed_updates": {`["message","callback_query"]`}}
	req, _ := http.NewRequestWithContext(ctx, "GET", telegramAPI+"/bot"+token+"/getUpdates?"+q.Encode(), nil)
	resp, err := pollClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var r struct {
		OK          bool        `json:"ok"`
		Description string      `json:"description"`
		Result      []rawUpdate `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, err
	}
	if !r.OK {
		return nil, fmt.Errorf("telegram: %s", r.Description)
	}
	return r.Result, nil
}

func nameOf(user, first string) string {
	if user != "" {
		return user
	}
	return first
}

// TelegramPoll waits up to 25 s for commands and button presses after offset; it returns
// them and the next offset.
func TelegramPoll(ctx context.Context, token string, offset int64) ([]Update, int64, error) {
	raw, err := getUpdates(ctx, token, offset, 25)
	if err != nil {
		return nil, offset, err
	}
	var out []Update
	for _, u := range raw {
		if u.UpdateID >= offset {
			offset = u.UpdateID + 1
		}
		switch {
		case u.CB != nil && u.CB.Message != nil:
			out = append(out, Update{Callback: &Callback{ID: u.CB.ID, Data: u.CB.Data, ChatID: strconv.FormatInt(u.CB.Message.Chat.ID, 10),
				MessageID: u.CB.Message.MessageID, FromName: nameOf(u.CB.From.Username, u.CB.From.FirstName), Text: u.CB.Message.Text}})
		case u.Message != nil && u.Message.Text != "":
			out = append(out, Update{Message: &TgMessage{ChatID: strconv.FormatInt(u.Message.Chat.ID, 10), FromName: nameOf(u.Message.From.Username, u.Message.From.FirstName),
				Text: u.Message.Text, ChatName: firstOf(u.Message.Chat.Title, u.Message.Chat.Username, u.Message.Chat.First)}})
		}
	}
	return out, offset, nil
}

func firstOf(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// TelegramFindChat looks at the messages the bot has received (someone sent it /start) and
// returns the latest chat, so the Chat ID need not be looked up by hand. It does not mark
// them as read.
func TelegramFindChat(ctx context.Context, token string) (id, name string, err error) {
	raw, err := getUpdates(ctx, token, 0, 0)
	if err != nil {
		return "", "", err
	}
	for i := len(raw) - 1; i >= 0; i-- {
		if m := raw[i].Message; m != nil {
			return strconv.FormatInt(m.Chat.ID, 10), firstOf(m.Chat.Title, m.Chat.Username, m.Chat.First), nil
		}
	}
	return "", "", nil
}

// TelegramMe returns the bot's user name (checks the token).
func TelegramMe(ctx context.Context, token string) (string, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", telegramAPI+"/bot"+token+"/getMe", nil)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var r struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		Result      struct {
			Username string `json:"username"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return "", err
	}
	if !r.OK {
		return "", fmt.Errorf("telegram: %s", r.Description)
	}
	return r.Result.Username, nil
}

func tgCall(ctx context.Context, token, method string, v any) error {
	b, _ := json.Marshal(v)
	req, _ := http.NewRequestWithContext(ctx, "POST", telegramAPI+"/bot"+token+"/"+method, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	return do(req)
}

// TelegramAnswer acknowledges a button press with a short toast.
func TelegramAnswer(ctx context.Context, token, callbackID, text string) error {
	return tgCall(ctx, token, "answerCallbackQuery", map[string]any{"callback_query_id": callbackID, "text": text})
}

// TelegramDone replaces the message's buttons with a line saying what happened.
func TelegramDone(ctx context.Context, token, chatID string, messageID int64, text string) error {
	return tgCall(ctx, token, "editMessageText", map[string]any{"chat_id": chatID, "message_id": messageID, "text": text, "disable_web_page_preview": true})
}

// TelegramShow sends an HTML message with buttons, or, given a message id, replaces that
// message (menus change in place instead of piling up).
func TelegramShow(ctx context.Context, token, chatID string, messageID int64, html string, acts []Action) error {
	m := map[string]any{"chat_id": chatID, "text": html, "parse_mode": "HTML", "disable_web_page_preview": true,
		"reply_markup": map[string]any{"inline_keyboard": append([][]map[string]string{}, Keyboard(acts)...)}}
	if messageID != 0 {
		m["message_id"] = messageID
		err := tgCall(ctx, token, "editMessageText", m)
		if err == nil || bytes.Contains([]byte(err.Error()), []byte("not modified")) {
			return nil
		}
		delete(m, "message_id") // too old to edit: send it anew
	}
	return tgCall(ctx, token, "sendMessage", m)
}

// TelegramCommands sets the bot's command menu.
func TelegramCommands(ctx context.Context, token string, cmds [][2]string, lang string) error {
	list := []map[string]string{}
	for _, c := range cmds {
		list = append(list, map[string]string{"command": c[0], "description": c[1]})
	}
	m := map[string]any{"commands": list}
	if lang != "" {
		m["language_code"] = lang
	}
	return tgCall(ctx, token, "setMyCommands", m)
}

// SetTelegramAPI points the Telegram calls elsewhere (tests).
func SetTelegramAPI(u string) { telegramAPI = u }
