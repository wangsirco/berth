package system

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Switching automatic updates on must not install updates right away: the timer is marked
// as having just run, so its catch-up does not fire.
func TestMarkTimerRan(t *testing.T) {
	timerStampDir = t.TempDir()
	p := filepath.Join(timerStampDir, "stamp-dnf5-automatic.timer")
	old := time.Now().Add(-48 * time.Hour)
	os.WriteFile(p, nil, 0o644)
	os.Chtimes(p, old, old)
	markTimerRan("dnf5-automatic.timer")
	st, err := os.Stat(p)
	if err != nil || time.Since(st.ModTime()) > time.Minute {
		t.Fatalf("stamp not fresh: %v %v", err, st)
	}
	markTimerRan("apt-daily-upgrade.timer") // none yet: created
	if _, err := os.Stat(filepath.Join(timerStampDir, "stamp-apt-daily-upgrade.timer")); err != nil {
		t.Fatal(err)
	}
}
