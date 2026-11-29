package panel

// Raw tool output in an error ("mariadb-dump: Got error: 2002: Can't connect to server on
// '127.0.0.1' (115)") says what broke to a developer, not to the person reading the panel.
// plainDetail turns the failures people actually meet into one sentence that says what is
// wrong and where to look; anything it does not recognise is trimmed to its last useful
// line. The raw text stays in the error's params, shown as "technical details".

import (
	"encoding/json"
	"regexp"
	"strings"
)

type plainRule struct {
	re  *regexp.Regexp
	key string
}

// Order matters: the more specific patterns come first.
var plainRules = []plainRule{
	{regexp.MustCompile(`(?i)can'?t connect to (local )?(mysql |mariadb )?server|connection to server .* failed.*(refused|no such file)|could not connect to server`), "why.db_down"},
	{regexp.MustCompile(`(?i)access denied for user|password authentication failed|authentication failed for user|wrong password or no key found`), "why.bad_password"},
	{regexp.MustCompile(`(?i)unknown database|database "[^"]*" does not exist`), "why.no_database"},
	{regexp.MustCompile(`(?i)cannot connect to the docker daemon|docker\.sock: connect`), "why.docker_down"},
	{regexp.MustCompile(`(?i)no space left on device|disk quota exceeded`), "why.disk_full"},
	{regexp.MustCompile(`(?i)read-only file system`), "why.read_only"},
	{regexp.MustCompile(`(?i)repository does not exist|unable to open config file|is there a repository at the following location`), "why.no_repo"},
	{regexp.MustCompile(`(?i)x509:|certificate (has expired|is not valid|signed by unknown)|tls: failed to verify`), "why.cert"},
	{regexp.MustCompile(`(?i)no such host|name or service not known|temporary failure in name resolution|could not resolve host|server misbehaving`), "why.dns"},
	{regexp.MustCompile(`(?i)connection refused|econnrefused|\(111\)|\(115\)`), "why.refused"},
	{regexp.MustCompile(`(?i)no route to host|network is unreachable|host is unreachable`), "why.unreachable"},
	{regexp.MustCompile(`(?i)i/o timeout|deadline exceeded|timed out|timeout awaiting`), "why.timeout"},
	{regexp.MustCompile(`(?i)connection reset by peer|broken pipe|unexpected eof`), "why.cut"},
	{regexp.MustCompile(`(?i)context canceled`), "why.canceled"},
	{regexp.MustCompile(`(?i)could not get lock|waiting for process with pid|another app is currently holding|rpmdb.*lock`), "why.pkg_busy"},
	{regexp.MustCompile(`(?i)no match for argument|unable to locate package|no package .* available`), "why.no_package"},
	{regexp.MustCompile(`(?i)unit [^ ]+ (not found|could not be found)`), "why.no_service"},
	{regexp.MustCompile(`(?i)executable file not found|command not found|exit status 127`), "why.no_program"},
	{regexp.MustCompile(`(?i)\b401\b.*unauthori[sz]ed|\b403\b.*forbidden|invalid (api )?token|bad credentials`), "why.denied"},
	{regexp.MustCompile(`(?i)permission denied|operation not permitted`), "why.permission"},
	{regexp.MustCompile(`(?i)already exists|file exists`), "why.exists"},
}

// where the failure points at ("127.0.0.1", "10.0.0.5:3306", "example.com"), if it says.
var whereRe = []*regexp.Regexp{
	regexp.MustCompile(`(?i)server on '([^']+)'`),
	regexp.MustCompile(`(?i)dial tcp ([^:\s]+:\d+)`),
	regexp.MustCompile(`(?i)lookup ([^\s:]+)`),
	regexp.MustCompile(`(?i)connect to ([0-9a-z.\-]+:\d+)`),
}

// plainDetail rewrites raw tool output for a person.
func plainDetail(locale, raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return s
	}
	// a stored error record ({"code":…,"params":…}) is translated as itself
	var e struct {
		Code   string         `json:"code"`
		Params map[string]any `json:"params"`
	}
	if strings.HasPrefix(s, "{") && json.Unmarshal([]byte(s), &e) == nil && e.Code != "" {
		return T(locale, e.Code, e.Params)
	}
	for _, r := range plainRules {
		if r.re.MatchString(s) {
			where := ""
			for _, w := range whereRe {
				if m := w.FindStringSubmatch(s); m != nil {
					where = m[1]
					break
				}
			}
			msg := T(locale, r.key, nil)
			if where != "" {
				msg += T(locale, "why.where", map[string]any{"where": where})
			}
			return msg
		}
	}
	return lastUseful(s)
}

// lastUseful keeps the line that says what failed: tools print warnings and progress first
// and the reason last; "exit status 1" alone says nothing.
func lastUseful(s string) string {
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		l = strings.TrimSpace(exitRe.ReplaceAllString(l, ""))
		if l == "" || strings.HasPrefix(strings.ToUpper(l), "WARNING") {
			continue
		}
		if len([]rune(l)) > 240 {
			l = string([]rune(l)[:240]) + "…"
		}
		return l
	}
	return strings.TrimSpace(s)
}

var exitRe = regexp.MustCompile(`\s*exit status \d+$`)

// rawParams are the params that carry a tool's own words (a job's own output is left as is).
var rawParams = []string{"detail", "error"}
