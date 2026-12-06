package panel

// Telling search engines (and the AI search built on them) about a site's pages:
//   IndexNow — one call reaches Bing (and so ChatGPT search and Copilot), Yandex, Seznam,
//              Naver and Yep; the site proves it is ours with a key file the edge serves
//   Google   — a service account submits the sitemap in Search Console; optionally new
//              pages through the Indexing API (Google limits it to 200 a day)
//   Baidu    — the 普通收录 API with the site's token
// Each answers in its own way; the result is turned into a count and a short reason.

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/errs"
)

// endpoints (tests point them at fakes)
var (
	indexNowURL   = "https://api.indexnow.org/indexnow"
	googleAPI     = "https://www.googleapis.com/webmasters/v3"
	googleIndexer = "https://indexing.googleapis.com/v3/urlNotifications:publish"
	baiduURL      = "http://data.zz.baidu.com/urls"
)

var seoHTTP = &http.Client{Timeout: 60 * time.Second}

func shortBody(b []byte) string {
	s := strings.Join(strings.Fields(string(b)), " ")
	return truncate(s, 200)
}

// ---- IndexNow ----

func pushIndexNow(ctx context.Context, domain, key string, urls []string) (int, error) {
	sent := 0
	for len(urls) > 0 {
		n := min(len(urls), 10000)
		body, _ := json.Marshal(map[string]any{"host": domain, "key": key, "keyLocation": "https://" + domain + "/" + key + ".txt", "urlList": urls[:n]})
		req, _ := http.NewRequestWithContext(ctx, "POST", indexNowURL, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		resp, err := seoHTTP.Do(req)
		if err != nil {
			return sent, err
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		switch resp.StatusCode {
		case 200, 202:
		case 403:
			return sent, errs.New(502, "seo.indexnow_key", "domain", domain)
		case 422:
			return sent, errs.New(502, "seo.indexnow_urls", "detail", shortBody(b))
		case 429:
			return sent, errs.New(502, "seo.too_often", "channel", "IndexNow")
		default:
			return sent, errs.New(502, "seo.push_failed", "channel", "IndexNow", "detail", fmt.Sprintf("%d %s", resp.StatusCode, shortBody(b)))
		}
		sent += n
		urls = urls[n:]
	}
	return sent, nil
}

// ---- Google (service account) ----

type googleKey struct {
	Type        string `json:"type"`
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
	ProjectID   string `json:"project_id"`
}

func parseGoogleKey(raw string) (googleKey, *rsa.PrivateKey, error) {
	var k googleKey
	if json.Unmarshal([]byte(raw), &k) != nil || k.Type != "service_account" || k.ClientEmail == "" || k.PrivateKey == "" {
		return k, nil, errs.New(400, "seo.google_bad_key")
	}
	if k.TokenURI == "" {
		k.TokenURI = "https://oauth2.googleapis.com/token"
	}
	blk, _ := pem.Decode([]byte(k.PrivateKey))
	if blk == nil {
		return k, nil, errs.New(400, "seo.google_bad_key")
	}
	pk, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		if pk1, err1 := x509.ParsePKCS1PrivateKey(blk.Bytes); err1 == nil {
			return k, pk1, nil
		}
		return k, nil, errs.New(400, "seo.google_bad_key")
	}
	rk, ok := pk.(*rsa.PrivateKey)
	if !ok {
		return k, nil, errs.New(400, "seo.google_bad_key")
	}
	return k, rk, nil
}

// googleToken trades a signed statement (JWT) for an access token, the way Google's own
// libraries do for service accounts.
func googleToken(ctx context.Context, raw string) (string, googleKey, error) {
	k, pk, err := parseGoogleKey(raw)
	if err != nil {
		return "", k, err
	}
	enc := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	now := time.Now().Unix()
	unsigned := enc(map[string]string{"alg": "RS256", "typ": "JWT"}) + "." + enc(map[string]any{
		"iss": k.ClientEmail, "aud": k.TokenURI, "iat": now, "exp": now + 3600,
		"scope": "https://www.googleapis.com/auth/webmasters https://www.googleapis.com/auth/indexing",
	})
	sum := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, pk, crypto.SHA256, sum[:])
	if err != nil {
		return "", k, err
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {unsigned + "." + base64.RawURLEncoding.EncodeToString(sig)}}
	req, _ := http.NewRequestWithContext(ctx, "POST", k.TokenURI, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := seoHTTP.Do(req)
	if err != nil {
		return "", k, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	var t struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error_description"`
	}
	json.Unmarshal(b, &t)
	if resp.StatusCode != 200 || t.AccessToken == "" {
		return "", k, errs.New(400, "seo.google_auth", "detail", firstNonEmpty(t.Error, shortBody(b)))
	}
	return t.AccessToken, k, nil
}

func googleDo(ctx context.Context, token, method, u string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(ctx, method, u, rd)
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := seoHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		json.Unmarshal(b, &e)
		code := "seo.push_failed"
		if resp.StatusCode == 403 {
			code = "seo.google_forbidden"
		} else if resp.StatusCode == 429 {
			code = "seo.too_often"
		}
		return errs.New(502, code, "channel", "Google", "detail", fmt.Sprintf("%d %s", resp.StatusCode, firstNonEmpty(e.Error.Message, shortBody(b))))
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

// googleSites: the Search Console properties the service account can use.
func googleSites(ctx context.Context, token string) ([]string, error) {
	var r struct {
		SiteEntry []struct {
			SiteURL         string `json:"siteUrl"`
			PermissionLevel string `json:"permissionLevel"`
		} `json:"siteEntry"`
	}
	if err := googleDo(ctx, token, "GET", googleAPI+"/sites", nil, &r); err != nil {
		return nil, err
	}
	out := []string{}
	for _, s := range r.SiteEntry {
		if s.PermissionLevel != "siteUnverifiedUser" {
			out = append(out, s.SiteURL)
		}
	}
	return out, nil
}

// googleProperty: the property that covers a name ("sc-domain:example.com" covers every
// name under it; "https://www.example.com/" only that one).
func googleProperty(props []string, domain string) string {
	best := ""
	for _, p := range props {
		if d, ok := strings.CutPrefix(p, "sc-domain:"); ok && (domain == d || strings.HasSuffix(domain, "."+d)) && len(p) > len(best) {
			best = p
		}
	}
	if best != "" {
		return best
	}
	for _, p := range props {
		if u, err := url.Parse(p); err == nil && u.Host == domain {
			return p
		}
	}
	return ""
}

func googleSubmitSitemap(ctx context.Context, token, property, sitemap string) error {
	return googleDo(ctx, token, "PUT", googleAPI+"/sites/"+url.PathEscape(property)+"/sitemaps/"+url.PathEscape(sitemap), nil, nil)
}

func googleNotify(ctx context.Context, token string, urls []string) (int, error) {
	sent := 0
	for _, u := range urls {
		if err := googleDo(ctx, token, "POST", googleIndexer, map[string]string{"url": u, "type": "URL_UPDATED"}, nil); err != nil {
			return sent, err
		}
		sent++
	}
	return sent, nil
}

// ---- Baidu ----

func pushBaidu(ctx context.Context, domain, token string, urls []string) (int, int, error) {
	sent, remain := 0, -1
	for len(urls) > 0 {
		n := min(len(urls), 2000)
		u := baiduURL + "?site=" + url.QueryEscape("https://"+domain) + "&token=" + url.QueryEscape(token)
		req, _ := http.NewRequestWithContext(ctx, "POST", u, strings.NewReader(strings.Join(urls[:n], "\n")))
		req.Header.Set("Content-Type", "text/plain")
		resp, err := seoHTTP.Do(req)
		if err != nil {
			return sent, remain, err
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		resp.Body.Close()
		var r struct {
			Success int    `json:"success"`
			Remain  int    `json:"remain"`
			Error   int    `json:"error"`
			Message string `json:"message"`
		}
		json.Unmarshal(b, &r)
		if resp.StatusCode != 200 || r.Error != 0 {
			if strings.Contains(r.Message, "over quota") {
				return sent, 0, errs.New(502, "seo.baidu_quota")
			}
			return sent, remain, errs.New(502, "seo.push_failed", "channel", "Baidu", "detail", firstNonEmpty(r.Message, shortBody(b)))
		}
		sent += r.Success
		remain = r.Remain
		urls = urls[n:]
		if remain == 0 {
			break
		}
	}
	return sent, remain, nil
}
