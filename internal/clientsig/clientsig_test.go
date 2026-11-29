package clientsig

import (
	"regexp"
	"testing"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		h    map[string][]string
		want string
	}{
		{map[string][]string{"Bitwarden-Client-Name": {"mobile"}, "Device-Type": {"0"}}, "bitwarden"},
		{map[string][]string{"bitwarden-client-name": {"desktop"}}, "bitwarden"},
		{map[string][]string{"Bitwarden-Client-Name": {"rbw"}}, ""},
		{map[string][]string{"X-Emby-Authorization": {`MediaBrowser Client="Jellyfin Android", Device="Pixel"`}}, "jellyfin"},
		{map[string][]string{"User-Agent": {"curl/8.5.0"}}, ""},
	}
	for _, c := range cases {
		if got := Classify(c.h); got != c.want {
			t.Errorf("%v: got %q want %q", c.h, got, c.want)
		}
	}
}

func TestBitwardenPattern(t *testing.T) {
	re := regexp.MustCompile(BitwardenPattern([]string{"mobile", "desktop", "nope"}))
	if !re.MatchString("Mobile") || re.MatchString("cli") || re.MatchString("web") {
		t.Fatal(BitwardenPattern([]string{"mobile", "desktop"}))
	}
	if BitwardenPattern(nil) != `^(?i)(web|browser|desktop|mobile|cli)$` {
		t.Fatal("empty means all")
	}
}
