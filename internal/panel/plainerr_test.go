package panel

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/wangsirco/berth/internal/errs"
)

func TestPlainDetail(t *testing.T) {
	// the nightly backup's own words when MariaDB was down
	dump := "WARNING: option --ssl-verify-server-cert is disabled, because of an insecure passwordless login.\nmariadb-dump: Got error: 2002: \"Can't connect to server on '127.0.0.1' (115)\" when trying to connect\n exit status 2"
	got := T("zh-CN", "db.dump_failed", map[string]any{"detail": dump})
	if !strings.Contains(got, "连不上数据库") || !strings.Contains(got, "127.0.0.1") || strings.Contains(got, "WARNING") || strings.Contains(got, "exit status") {
		t.Fatalf("dump failure: %q", got)
	}
	// the same failure as stored on a backup run and passed into an alert
	stored := storeErr(errsNew("db.dump_failed", dump))
	if a := plainDetail("en", stored); !strings.Contains(a, "Export failed") || !strings.Contains(a, "isn't running") {
		t.Fatalf("stored record: %q", a)
	}
	for raw, want := range map[string]string{
		`Get "https://x.example/": dial tcp 10.0.0.5:443: connect: connection refused`: "拒绝连接",
		"dial tcp: lookup nope.invalid: no such host":                                  "域名解析不到",
		"write /srv/a: no space left on device":                                        "磁盘满了",
		"Fatal: wrong password or no key found":                                        "密码不对",
		"context deadline exceeded":                                                    "太久没有回应",
		"Error: Unable to find a match\nNo match for argument: nopkg":                  "找不到这个软件包",
	} {
		if g := plainDetail("zh-CN", raw); !strings.Contains(g, want) {
			t.Errorf("%q → %q, want %q", raw, g, want)
		}
	}
	// unknown words: the last line that says something, without the exit code
	if g := plainDetail("zh-CN", "step 1 ok\nsomething odd happened exit status 3\n"); g != "something odd happened" {
		t.Errorf("unknown: %q", g)
	}
}

// Every error code the panel or agent can return has words in every language.
func TestErrorCodesTranslated(t *testing.T) {
	re := regexp.MustCompile(`errs\.New\(\d+, "([a-z0-9_]+\.[a-z0-9_.]*[a-z0-9])"`)
	seen := map[string]bool{}
	filepath.Walk("..", func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, _ := os.ReadFile(p)
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			seen[m[1]] = true
		}
		return nil
	})
	if len(seen) < 300 {
		t.Fatalf("found only %d codes", len(seen))
	}
	for code := range seen {
		for _, l := range Locales {
			if _, ok := messages[l][code]; !ok {
				t.Errorf("%s: no %s words", code, l)
			}
		}
	}
}

func errsNew(code, detail string) error { return errs.New(500, code, "detail", detail) }
