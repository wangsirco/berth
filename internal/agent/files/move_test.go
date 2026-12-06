package files

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestMoveAndCopy(t *testing.T) {
	root := t.TempDir()
	mk := func(p, s string) { os.MkdirAll(filepath.Dir(p), 0o755); os.WriteFile(p, []byte(s), 0o640) }
	mk(root+"/src/a.txt", "a")
	mk(root+"/src/dir/b.txt", "b")
	os.MkdirAll(root+"/dst", 0o755)
	nop := func(string) {}
	ctx := context.Background()

	if _, err := Copy(ctx, root, []string{root + "/src/a.txt", root + "/src/dir"}, root+"/dst", nop); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(root + "/dst/dir/b.txt"); string(b) != "b" {
		t.Fatalf("copy lost content: %q", b)
	}
	if st, _ := os.Stat(root + "/dst/a.txt"); st.Mode().Perm() != 0o640 {
		t.Fatalf("copy lost mode: %v", st.Mode())
	}
	// the same names again: refused, nothing changed
	if _, err := Move(ctx, root, []string{root + "/src/a.txt"}, root+"/dst", nop); err == nil {
		t.Fatal("expected a name clash")
	}
	// a folder into itself
	if _, err := Move(ctx, root, []string{root + "/src"}, root+"/src/dir", nop); err == nil {
		t.Fatal("expected into-itself refusal")
	}
	os.RemoveAll(root + "/dst/a.txt")
	got, err := Move(ctx, root, []string{root + "/src/a.txt"}, root+"/dst", nop)
	if err != nil || len(got) != 1 || got[0] != root+"/dst/a.txt" {
		t.Fatal(got, err)
	}
	if _, err := os.Stat(root + "/src/a.txt"); !os.IsNotExist(err) {
		t.Fatal("original still there")
	}
	// outside the root
	if _, err := Move(ctx, root+"/src", []string{root + "/src/dir"}, root+"/dst", nop); err == nil {
		t.Fatal("expected outside-root refusal")
	}
}
