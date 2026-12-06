package metrics

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEmptyListsAreArrays(t *testing.T) {
	b, _ := json.Marshal(Host{})
	for _, k := range []string{`"net":[]`, `"disks":[]`, `"temps":[]`, `"per_cpu":[]`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("want %s in %s", k, b)
		}
	}
	p, _ := json.Marshal(&Host{})
	if !strings.Contains(string(p), `"net":[]`) {
		t.Error("pointer form too")
	}
}
