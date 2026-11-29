package drift

import (
	"os"
	"path/filepath"
	"testing"
)

// Accepting a file that was deleted stops watching it.
func TestAcceptDeletedForgets(t *testing.T) {
	Dir = t.TempDir()
	index = nil
	f := filepath.Join(t.TempDir(), "compose.yaml")
	os.WriteFile(f, []byte("services: {}\n"), 0o644)
	Track(f, "compose", "x")
	os.Remove(f)
	if d := Check(); len(d) != 1 || d[0].State != "missing" {
		t.Fatalf("%+v", d)
	}
	if err := Accept(f); err != nil {
		t.Fatal(err)
	}
	if d := Check(); len(d) != 0 {
		t.Fatalf("still watched: %+v", d)
	}
	mu.Lock()
	_, ok := index[f]
	mu.Unlock()
	if ok {
		t.Fatal("still in the index")
	}
}
