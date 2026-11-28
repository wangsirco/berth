package panel

import (
	"encoding/base64"
	"testing"
)

func TestUnwrapLink(t *testing.T) {
	u := "https://example.com/a.iso"
	for in, want := range map[string]string{
		"thunder://" + base64.StdEncoding.EncodeToString([]byte("AA"+u+"ZZ")):                           u,
		"flashget://" + base64.StdEncoding.EncodeToString([]byte("[FLASHGET]"+u+"[FLASHGET]")) + "&abc": u,
		"qqdl://" + base64.StdEncoding.EncodeToString([]byte(u)):                                        u,
		u:                       u,
		"magnet:?xt=urn:btih:x": "magnet:?xt=urn:btih:x",
	} {
		if got := unwrapLink(in); got != want {
			t.Errorf("%s → %s, want %s", in, got, want)
		}
	}
}
