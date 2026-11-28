package panel

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/wangsirco/berth/internal/errs"
	"github.com/wangsirco/berth/internal/sign"
)

const setupTTL = 30 * time.Minute

const setupCookie = "berth_setup"

// issueSetupCode creates a one-time code for creating the first super admin.
func (a *App) issueSetupCode() string {
	code := sign.RandomHex(16)
	_, _ = a.db.Exec(`DELETE FROM setup`)
	_, _ = a.db.Exec(`INSERT INTO setup(code_hash, expires_at) VALUES(?,?)`, tokenHash(code), time.Now().Add(setupTTL).Unix())
	return code
}

// AnnounceSetup prints and stores the setup link when nobody can sign in yet.
func (a *App) AnnounceSetup(baseURLs []string) {
	if a.userCount() > 0 {
		return
	}
	code := a.issueSetupCode()
	var text string
	for _, u := range baseURLs {
		text += fmt.Sprintf("%s/setup/%s\n", u, code)
	}
	a.setSetting("setup.claim", "")
	log.Printf("berth: no users yet. Open within 30 minutes to set the panel up:\n%s", text)
	if a.cfg.DataDir != "" {
		_ = os.WriteFile(filepath.Join(a.cfg.DataDir, "setup-url"), []byte(text), 0o600)
	}
}

// setupClaim: the first browser that opens the link keeps it; the same link in another
// browser is refused (the code is only consumed when the administrator is created)
func (a *App) setupClaim(w http.ResponseWriter, r *http.Request) error {
	var n int
	a.db.QueryRow(`SELECT COUNT(*) FROM setup WHERE code_hash=? AND expires_at>?`, tokenHash(r.URL.Query().Get("code")), time.Now().Unix()).Scan(&n)
	if n != 1 || a.userCount() > 0 {
		return errs.New(410, "setup.code_invalid")
	}
	claim := a.setting("setup.claim")
	if c, err := r.Cookie(setupCookie); err == nil && claim != "" && tokenHash(c.Value) == claim {
		return nil
	}
	if claim != "" {
		return errs.New(409, "setup.claimed")
	}
	v := sign.RandomHex(16)
	a.setSetting("setup.claim", tokenHash(v))
	setCookie(w, setupCookie, v, int(setupTTL.Seconds()))
	return nil
}

// GET /api/v1/setup/info?code= — what the installer shows before anyone can sign in: this
// machine, its addresses, the time zone. Claims the link for this browser.
func (a *App) handleSetupInfo(w http.ResponseWriter, r *http.Request) {
	if err := a.setupClaim(w, r); err != nil {
		a.fail(w, r, err)
		return
	}
	var info map[string]any
	a.call(r.Context(), "local", "GET", "/v1/system/info", nil, &info)
	var storage map[string]any
	a.call(r.Context(), "local", "GET", "/v1/system/storage", nil, &storage)
	writeJSON(w, 200, map[string]any{"info": info, "storage": storage, "client_ip": a.clientIP(r)})
}

func (a *App) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]bool{"needs_setup": a.userCount() == 0})
}

func (a *App) handleSetup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code        string `json:"code"`
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if a.limiter.blocked("setup:" + a.clientIP(r)) {
		a.fail(w, r, errs.New(429, "auth.rate_limited"))
		return
	}
	if claim := a.setting("setup.claim"); claim != "" { // opened in another browser first
		if c, err := r.Cookie(setupCookie); err != nil || tokenHash(c.Value) != claim {
			a.fail(w, r, errs.New(409, "setup.claimed"))
			return
		}
	}
	// Consume the code first so it can never be used twice, even on a later validation error.
	res, err := a.db.Exec(`DELETE FROM setup WHERE code_hash=? AND expires_at>?`, tokenHash(in.Code), time.Now().Unix())
	if n, _ := res.RowsAffected(); err != nil || n != 1 || a.userCount() > 0 {
		a.limiter.record("setup:" + a.clientIP(r))
		a.fail(w, r, errs.New(410, "setup.code_invalid"))
		return
	}
	u, err := a.createUser(in.Username, in.DisplayName, in.Password, RoleSuper)
	if err != nil {
		a.issueSetupCodeAgain(in.Code)
		a.fail(w, r, err)
		return
	}
	if a.cfg.DataDir != "" {
		_ = os.Remove(filepath.Join(a.cfg.DataDir, "setup-url"))
	}
	csrf, err := a.createSession(w, r, u, "setup", "full")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.recordLogin(r, u.Username, u.ID, true, "setup", "")
	writeJSON(w, 200, map[string]any{"stage": "full", "csrf": csrf, "user": u})
}

// issueSetupCodeAgain restores a consumed code after a fixable input error (weak password),
// so the person can correct it without a new link. Same expiry window from now.
func (a *App) issueSetupCodeAgain(code string) {
	_, _ = a.db.Exec(`INSERT OR REPLACE INTO setup(code_hash, expires_at) VALUES(?,?)`, tokenHash(code), time.Now().Add(setupTTL).Unix())
}
