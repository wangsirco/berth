package docker

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
)

// ProcRoot is /proc; tests point it elsewhere.
var ProcRoot = "/proc"

type Listen struct {
	Port     int    `json:"port"`
	Proto    string `json:"proto"`
	Loopback bool   `json:"loopback"` // only on 127.0.0.1/::1: other containers cannot reach it
	inode    string
}

// SharesHostNet: the process sits in the host's network namespace (network_mode: host),
// so /proc/<pid>/net/* lists the whole machine's sockets, not only its own.
func SharesHostNet(pid int) bool {
	mine, err1 := os.Readlink(fmt.Sprintf("%s/%d/ns/net", ProcRoot, pid))
	host, err2 := os.Readlink(ProcRoot + "/1/ns/net")
	return err1 == nil && err2 == nil && mine == host
}

// ownedInodes: the socket inodes held open by pid and all its descendants.
func ownedInodes(pid int) map[string]bool {
	out := map[string]bool{}
	seen := map[int]bool{}
	var walk func(p int)
	walk = func(p int) {
		if seen[p] || len(seen) > 4096 {
			return
		}
		seen[p] = true
		fds, _ := os.ReadDir(fmt.Sprintf("%s/%d/fd", ProcRoot, p))
		for _, fd := range fds {
			l, err := os.Readlink(fmt.Sprintf("%s/%d/fd/%s", ProcRoot, p, fd.Name()))
			if err == nil && strings.HasPrefix(l, "socket:[") {
				out[strings.TrimSuffix(strings.TrimPrefix(l, "socket:["), "]")] = true
			}
		}
		tasks, _ := os.ReadDir(fmt.Sprintf("%s/%d/task", ProcRoot, p))
		for _, t := range tasks {
			b, _ := os.ReadFile(fmt.Sprintf("%s/%d/task/%s/children", ProcRoot, p, t.Name()))
			for _, c := range strings.Fields(string(b)) {
				if n, err := strconv.Atoi(c); err == nil {
					walk(n)
				}
			}
		}
	}
	walk(pid)
	return out
}

// parseProcNet reads LISTEN sockets (state 0A) from /proc/<pid>/net/tcp{,6}.
func parseProcNet(r io.Reader, proto string) []Listen {
	var out []Listen
	sc := bufio.NewScanner(r)
	sc.Scan() // header
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 4 || f[3] != "0A" {
			continue
		}
		addr, portHex, ok := strings.Cut(f[1], ":")
		if !ok {
			continue
		}
		port, err := strconv.ParseUint(portHex, 16, 16)
		if err != nil {
			continue
		}
		loop := isLoopbackHex(addr)
		l := Listen{Port: int(port), Proto: proto, Loopback: loop}
		if len(f) > 9 {
			l.inode = f[9]
		}
		out = append(out, l)
	}
	return out
}

// Listening lists ports a running container actually listens on. /proc/<pid>/net/*
// shows the network namespace of that process, so no setns is needed.
func (c *Client) Listening(ctx context.Context, id string) ([]Listen, error) {
	d, err := c.Inspect(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.Pid == 0 {
		return []Listen{}, nil
	}
	var owned map[string]bool
	if SharesHostNet(d.Pid) {
		owned = ownedInodes(d.Pid)
	}
	byPort := map[string]Listen{}
	for _, f := range []string{"tcp", "tcp6"} {
		fh, err := os.Open(fmt.Sprintf("%s/%d/net/%s", ProcRoot, d.Pid, f))
		if err != nil {
			continue
		}
		for _, l := range parseProcNet(fh, "tcp") {
			if owned != nil && !owned[l.inode] {
				continue // host network: another process's socket
			}
			key := strconv.Itoa(l.Port)
			if prev, ok := byPort[key]; ok && !prev.Loopback {
				continue // a wildcard listener wins over a loopback one
			}
			byPort[key] = l
		}
		fh.Close()
	}
	out := make([]Listen, 0, len(byPort))
	for _, l := range byPort {
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out, nil
}

// isLoopbackHex: /proc/net/tcp stores IPv4 little-endian, so 127.x.x.x ends in "7F"
// (this covers Docker's embedded DNS on 127.0.0.11); IPv6 ::1 is a fixed pattern.
func isLoopbackHex(addr string) bool {
	if len(addr) == 8 {
		return strings.HasSuffix(addr, "7F")
	}
	return addr == "00000000000000000000000001000000"
}
