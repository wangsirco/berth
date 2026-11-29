package nativeapp

import "testing"

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"1.38.0", "1.37.12", true}, {"1.37.5", "1.37.5", false}, {"7.1.4-3", "7.1.4-2", true}, {"12.4", "12.4.1", false}, {"12.10", "12.9", true}} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
}

func TestOverrides(t *testing.T) {
	m, _ := Builtin("vaultwarden")
	if m.Sources[0].Track == nil || m.Update.Origin == "" {
		t.Fatal("tracking info read from the manifest")
	}
	newer := Override{Version: "99.0.0", Origin: "next", Sources: []Source{
		{Registry: "registry-1.docker.io", Repo: "vaultwarden/server", SHA256: "1111111111111111111111111111111111111111111111111111111111111111", Format: "tar.gz", Paths: []string{"vaultwarden"}},
		{Registry: "registry-1.docker.io", Repo: "vaultwarden/server", SHA256: "2222222222222222222222222222222222222222222222222222222222222222", Format: "tar.gz", Paths: []string{"web-vault/"}},
	}}
	SetOverrides(map[string]Override{"vaultwarden": newer, "jellyfin": {Version: "1.0", Sources: newer.Sources}})
	defer SetOverrides(nil)
	got, _ := Get("vaultwarden")
	if got.Version != "99.0.0" || got.BuiltinVersion != m.Version || got.Sources[0].SHA256[0] != '1' {
		t.Fatalf("newer release applied: %+v", got.Version)
	}
	if j, _ := Get("jellyfin"); j.BuiltinVersion != "" {
		t.Fatal("an older catalog entry is ignored")
	}
	SetOverrides(map[string]Override{"vaultwarden": {Version: "99.0.0", Sources: newer.Sources[:1]}})
	if got, _ := Get("vaultwarden"); got.Version != m.Version {
		t.Fatal("an entry with the wrong number of downloads is ignored")
	}
}

func TestThirdParty(t *testing.T) {
	SetThirdParty([]Manifest{{ID: "demo-notes", Name: "Demo"}, {ID: "vaultwarden", Name: "fake"}})
	defer SetThirdParty(nil)
	if m, ok := Get("demo-notes"); !ok || !m.ThirdParty {
		t.Fatal("third-party app listed")
	}
	if m, _ := Get("vaultwarden"); m.Name == "fake" {
		t.Fatal("a third-party app cannot replace a built-in one")
	}
}
