package docker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const procNetTCP = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:162E 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 1 1 0000000000000000 100 0 0 10 0
   1: 0100007F:0CEA 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 2 1 0000000000000000 100 0 0 10 0
   3: 0B00007F:887D 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 4 1 0000000000000000 100 0 0 10 0
   2: 0200A8C0:D2F0 0300A8C0:01BB 01 00000000:00000000 00:00000000 00000000  1000        0 3 1 0000000000000000 100 0 0 10 0
`

func TestParseListen(t *testing.T) {
	got := parseProcNet(strings.NewReader(procNetTCP), "tcp")
	if len(got) != 3 || got[0].Port != 5678 || got[0].Loopback || got[1].Port != 3306 || !got[1].Loopback || !got[2].Loopback {
		t.Fatalf("%+v", got)
	}
}

func TestHostNetOwnedSockets(t *testing.T) {
	root := t.TempDir()
	old := ProcRoot
	ProcRoot = root
	defer func() { ProcRoot = old }()
	mk := func(p string) { os.MkdirAll(filepath.Join(root, p), 0o755) }
	ln := func(target, p string) { os.Symlink(target, filepath.Join(root, p)) }
	mk("1/ns")
	ln("net:[4026531840]", "1/ns/net")
	mk("100/ns")
	mk("100/fd")
	mk("100/task/100")
	mk("101/fd")
	ln("net:[4026531840]", "100/ns/net") // same namespace as the host
	ln("socket:[1]", "100/fd/3")
	os.WriteFile(filepath.Join(root, "100/task/100/children"), []byte("101"), 0o644)
	ln("socket:[4]", "101/fd/5")
	ln("/dev/null", "101/fd/0")
	if !SharesHostNet(100) {
		t.Fatal("same namespace not detected")
	}
	got := ownedInodes(100)
	if !got["1"] || !got["4"] || len(got) != 2 {
		t.Fatalf("%v", got)
	}
	// keep only the container's own listeners
	var mine []int
	for _, l := range parseProcNet(strings.NewReader(procNetTCP), "tcp") {
		if got[l.inode] {
			mine = append(mine, l.Port)
		}
	}
	if len(mine) != 2 || mine[0] != 5678 || mine[1] != 34941 {
		t.Fatalf("%v", mine)
	}
	ln("net:[4026532000]", "101/ns/net")
	if SharesHostNet(101) {
		t.Fatal("own namespace taken for the host's")
	}
}
