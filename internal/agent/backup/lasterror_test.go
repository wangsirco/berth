package backup

import "testing"

func TestLastErrorShowsTheRealCause(t *testing.T) {
	in := "restoring snapshot x\nignoring error for /etc: xattr.LRemove /x security.selinux: permission denied\nSummary: Restored 28 / 29\nFatal: There were 1 errors\n"
	got := lastError(in)
	want := "ignoring error for /etc: xattr.LRemove /x security.selinux: permission denied (Fatal: There were 1 errors)"
	if got != want {
		t.Fatalf("got %q", got)
	}
	if got := lastError("Fatal: wrong password\n"); got != "Fatal: wrong password" {
		t.Fatalf("got %q", got)
	}
}
