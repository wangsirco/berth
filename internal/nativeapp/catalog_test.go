package nativeapp

import "testing"

func TestCatalogLoads(t *testing.T) {
	for _, id := range []string{"vaultwarden", "jellyfin"} {
		m, ok := Get(id)
		if !ok || m.Validate() != nil {
			t.Fatalf("%s missing or invalid", id)
		}
	}
	got := Render(map[string]string{"a": "{{data}}/x", "b": "{{url}}"}, map[string]string{"data": "/d", "url": ""})
	if got["a"] != "/d/x" || got["b"] != "" {
		t.Fatalf("%v", got)
	}
	if _, has := got["b"]; has {
		t.Fatal("an empty value drops the variable")
	}
}
