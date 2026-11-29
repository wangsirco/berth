package system

import (
	"strings"
	"testing"
)

func TestBrokenWsrepUnit(t *testing.T) {
	broken := "EnvironmentFile=-/wsrep-start-position\nExecStartPre=/bin/sh -c \"... > /wsrep-start-position || exit 1\""
	fine := "EnvironmentFile=-/run/mariadb/wsrep-start-position\nExecStartPre=/bin/sh -c \"... > /run/mariadb/wsrep-start-position || exit 1\""
	if !brokenWsrepUnit(broken) || brokenWsrepUnit(fine) {
		t.Fatal("detection")
	}
	// the override never points at the root again, and resets every list it replaces
	if brokenWsrepUnit(mariadbDropIn) {
		t.Fatal("override still broken")
	}
	for _, reset := range []string{"\nEnvironmentFile=\n", "\nExecStartPre=\n", "\nExecStartPost=\n"} {
		if !strings.Contains(mariadbDropIn, reset) {
			t.Errorf("missing reset %q", reset)
		}
	}
}
