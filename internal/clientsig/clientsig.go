// Package clientsig recognises well-known app clients from their request headers, for
// rules such as "only the official Bitwarden apps may talk to this password manager".
//
// Headers can be forged by anyone who knows them, so a match only means "looks like this
// client". It keeps out scanners and random scripts; it is not proof of who is connecting.
package clientsig

import (
	"regexp"
	"strings"
)

// Sig describes how one kind of client introduces itself.
type Sig struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Headers []string       `json:"headers"` // any of these headers may carry the mark
	Pattern *regexp.Regexp `json:"-"`
}

// BitwardenNames are the values official Bitwarden apps put in Bitwarden-Client-Name.
var BitwardenNames = []string{"web", "browser", "desktop", "mobile", "cli"}

var Known = []Sig{
	{ID: "bitwarden", Name: "Bitwarden", Headers: []string{"Bitwarden-Client-Name"},
		Pattern: regexp.MustCompile(`^(?i)(web|browser|desktop|mobile|cli)$`)},
	{ID: "jellyfin", Name: "Jellyfin", Headers: []string{"Authorization", "X-Emby-Authorization"},
		Pattern: regexp.MustCompile(`(?i)MediaBrowser\s.*Client="`)},
}

// LoginPaths: sign-in endpoints of known apps; an error answer there is a failed sign-in.
var LoginPaths = map[string]string{"/identity/connect/token": "bitwarden"}

func header(h map[string][]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) && len(v) > 0 {
			return v[0]
		}
	}
	return ""
}

// Classify returns the id of the client these headers look like, or "".
func Classify(h map[string][]string) string {
	for _, s := range Known {
		for _, name := range s.Headers {
			if v := header(h, name); v != "" && s.Pattern.MatchString(v) {
				return s.ID
			}
		}
	}
	return ""
}

// BitwardenPattern builds the header pattern that only lets the chosen Bitwarden apps in
// (names from BitwardenNames; empty means all of them).
func BitwardenPattern(names []string) string {
	var keep []string
	for _, n := range names {
		for _, ok := range BitwardenNames {
			if strings.EqualFold(n, ok) {
				keep = append(keep, ok)
			}
		}
	}
	if len(keep) == 0 {
		keep = BitwardenNames
	}
	return `^(?i)(` + strings.Join(keep, "|") + `)$`
}

// Get returns the signature with this id.
func Get(id string) (Sig, bool) {
	for _, s := range Known {
		if s.ID == id {
			return s, true
		}
	}
	return Sig{}, false
}

// Who is behind a request: a person in a browser, or which kind of program.
var botKinds = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"ai", regexp.MustCompile(`(?i)gptbot|chatgpt-user|oai-searchbot|claudebot|claude-web|anthropic|ccbot|perplexity|bytespider|amazonbot|google-extended|meta-externalagent|cohere-ai|diffbot|youbot|timpibot|imagesiftbot`)},
	{"search", regexp.MustCompile(`(?i)googlebot|google-inspectiontool|bingbot|baiduspider|yandex|duckduckbot|sogou|360spider|applebot|petalbot|seznambot|naver|daum|qwantify|mojeek`)},
	{"social", regexp.MustCompile(`(?i)facebookexternalhit|facebot|twitterbot|slackbot|discordbot|telegrambot|whatsapp|linkedinbot|pinterest|redditbot|skypeuripreview|wechat|line/`)},
	{"monitor", regexp.MustCompile(`(?i)uptime|pingdom|statuscake|monitor|healthcheck|kuma|site24x7|newrelic|datadog|better ?stack`)},
	{"scanner", regexp.MustCompile(`(?i)zgrab|masscan|nmap|scanner|nuclei|sqlmap|nikto|censys|shodan|expanse|internet-measurement|wpscan`)},
	{"tool", regexp.MustCompile(`(?i)curl/|wget/|python-requests|python-urllib|aiohttp|go-http-client|httpclient|axios|node-fetch|undici|okhttp|java/|libwww|postman|httpie|scrapy|headlesschrome|phantomjs`)},
	{"other", regexp.MustCompile(`(?i)bot|crawl|spider|slurp|fetch|preview`)},
}

// BotKind: "" for a person, else ai, search, social, monitor, scanner, tool or other.
func BotKind(ua string) string {
	if strings.TrimSpace(ua) == "" {
		return "other"
	}
	for _, b := range botKinds {
		if b.re.MatchString(ua) {
			return b.kind
		}
	}
	return ""
}

// KindPattern: the User-Agent pattern for one kind of program ("" for an unknown kind).
func KindPattern(kind string) string {
	for _, b := range botKinds {
		if b.kind == kind {
			return b.re.String()
		}
	}
	return ""
}

// BotPattern matches any known program (anything that is not a person in a browser).
func BotPattern() string {
	var l []string
	for _, b := range botKinds {
		l = append(l, strings.TrimPrefix(b.re.String(), "(?i)"))
	}
	return "(?i)" + strings.Join(l, "|")
}
