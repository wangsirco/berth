package system

// Resources: memory and CPU per service, container and guest, read from cgroup v2 (no process
// scan). Two readings 400 ms apart give CPU %. The panel groups and explains them.

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type ResourceEntry struct {
	Kind   string  `json:"kind"` // unit | container | guest | user | system
	Name   string  `json:"name"` // unit name, container id, guest name
	Mem    int64   `json:"mem"`  // bytes, without page cache that can be reclaimed
	CPU    float64 `json:"cpu"`  // percent of one core
	Tasks  int64   `json:"tasks"`
	Paused bool    `json:"paused,omitempty"`
}

type Resources struct {
	Cores    int             `json:"cores"`
	MemTotal int64           `json:"mem_total"`
	MemUsed  int64           `json:"mem_used"`  // total - available
	MemCache int64           `json:"mem_cache"` // reclaimable page cache
	Entries  []ResourceEntry `json:"entries"`
}

const cgRoot = "/sys/fs/cgroup"

type cgNode struct {
	kind, name, path string
}

func cgNodes() []cgNode {
	var out []cgNode
	ents, _ := os.ReadDir(filepath.Join(cgRoot, "system.slice"))
	for _, e := range ents {
		n := e.Name()
		p := filepath.Join(cgRoot, "system.slice", n)
		switch {
		case !e.IsDir():
		case strings.HasPrefix(n, "docker-") && strings.HasSuffix(n, ".scope"):
			out = append(out, cgNode{"container", strings.TrimSuffix(strings.TrimPrefix(n, "docker-"), ".scope"), p})
		case strings.HasSuffix(n, ".service"):
			out = append(out, cgNode{"unit", n, p})
		}
	}
	// Incus guests
	ents, _ = os.ReadDir(cgRoot)
	for _, e := range ents {
		if n := e.Name(); e.IsDir() && strings.HasPrefix(n, "lxc.payload.") {
			out = append(out, cgNode{"guest", strings.TrimPrefix(n, "lxc.payload."), filepath.Join(cgRoot, n)})
		}
	}
	out = append(out, cgNode{"user", "user.slice", filepath.Join(cgRoot, "user.slice")})
	return out
}

func cgInt(p string) int64 {
	b, err := os.ReadFile(p)
	if err != nil {
		return 0
	}
	v, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	return v
}

func cgCPU(p string) int64 {
	f, err := os.Open(filepath.Join(p, "cpu.stat"))
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "usage_usec "); ok {
			n, _ := strconv.ParseInt(v, 10, 64)
			return n
		}
	}
	return 0
}

func cgMem(p string) int64 {
	cur := cgInt(filepath.Join(p, "memory.current"))
	f, err := os.Open(filepath.Join(p, "memory.stat"))
	if err != nil {
		return cur
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "inactive_file "); ok {
			n, _ := strconv.ParseInt(v, 10, 64)
			return max(0, cur-n)
		}
	}
	return cur
}

func memInfo() (total, avail, cache int64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		parts := strings.Fields(sc.Text())
		if len(parts) < 2 {
			continue
		}
		v, _ := strconv.ParseInt(parts[1], 10, 64)
		switch parts[0] {
		case "MemTotal:":
			total = v * 1024
		case "MemAvailable:":
			avail = v * 1024
		case "Cached:":
			cache = v * 1024
		}
	}
	return
}

// qemuVMs: Incus runs a VM's QEMU inside incus.service; each becomes its own line
type qemuProc struct {
	pid  int
	name string
}

func qemuVMs() []qemuProc {
	var out []qemuProc
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		if err != nil || !strings.Contains(string(b), "qemu-system") {
			continue
		}
		args := strings.Split(string(b), "\x00")
		for i, a := range args {
			if a == "-name" && i+1 < len(args) {
				name := args[i+1]
				if v, ok := strings.CutPrefix(name, "guest="); ok {
					name = strings.SplitN(v, ",", 2)[0]
				}
				out = append(out, qemuProc{pid, strings.SplitN(name, ",", 2)[0]})
			}
		}
	}
	return out
}

func procRSS(pid int) int64 {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
	if err != nil {
		return 0
	}
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "VmRSS:"); ok {
			f := strings.Fields(v)
			if len(f) > 0 {
				n, _ := strconv.ParseInt(f[0], 10, 64)
				return n * 1024
			}
		}
	}
	return 0
}

// procCPU: user + system time in microseconds
func procCPU(pid int) int64 {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0
	}
	s := string(b)
	if i := strings.LastIndexByte(s, ')'); i > 0 {
		f := strings.Fields(s[i+1:])
		if len(f) > 13 {
			u, _ := strconv.ParseInt(f[11], 10, 64)
			k, _ := strconv.ParseInt(f[12], 10, 64)
			return (u + k) * 1e6 / 100 // clock ticks (100 Hz)
		}
	}
	return 0
}

func GetResources(ctx context.Context) Resources {
	nodes := cgNodes()
	before := make([]int64, len(nodes))
	for i, n := range nodes {
		before[i] = cgCPU(n.path)
	}
	vms := qemuVMs()
	vmBefore := make([]int64, len(vms))
	for i, v := range vms {
		vmBefore[i] = procCPU(v.pid)
	}
	t0 := time.Now()
	select {
	case <-ctx.Done():
	case <-time.After(400 * time.Millisecond):
	}
	el := float64(time.Since(t0).Microseconds())
	total, avail, cache := memInfo()
	r := Resources{Cores: runtime.NumCPU(), MemTotal: total, MemUsed: total - avail, MemCache: cache}
	for i, n := range nodes {
		e := ResourceEntry{Kind: n.kind, Name: n.name, Mem: cgMem(n.path), Tasks: cgInt(filepath.Join(n.path, "pids.current"))}
		if el > 0 {
			e.CPU = float64(cgCPU(n.path)-before[i]) / el * 100
		}
		if b, err := os.ReadFile(filepath.Join(n.path, "cgroup.freeze")); err == nil && strings.TrimSpace(string(b)) == "1" {
			e.Paused = true
		}
		if e.Mem == 0 && e.Tasks == 0 && e.CPU == 0 {
			continue // an inactive unit's leftover cgroup
		}
		r.Entries = append(r.Entries, e)
	}
	for i, v := range vms {
		ve := ResourceEntry{Kind: "guest", Name: v.name, Mem: procRSS(v.pid), Tasks: 1}
		if el > 0 {
			ve.CPU = float64(procCPU(v.pid)-vmBefore[i]) / el * 100
		}
		for k := range r.Entries { // not counted twice: out of incus.service
			if r.Entries[k].Name == "incus.service" {
				r.Entries[k].Mem = max(0, r.Entries[k].Mem-ve.Mem)
				r.Entries[k].CPU = max(0, r.Entries[k].CPU-ve.CPU)
			}
		}
		r.Entries = append(r.Entries, ve)
	}
	return r
}
