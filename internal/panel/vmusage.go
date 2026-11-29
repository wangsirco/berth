package panel

// What each virtual machine and system container is using right now, and over the last
// minutes, for the charts on the VM page. Incus reports totals (CPU time used since start,
// bytes sent since start); turning them into "how busy" needs two readings, so the panel
// keeps the previous reading of each machine and a short history, filled while someone
// has the page open (it asks every few seconds).

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wangsirco/berth/internal/agent/incus"
)

const vmHistory = 120 // readings kept per machine (10 minutes at one every 5 seconds)

// VMUsage is one reading of one machine.
type VMUsage struct {
	TS       int64   `json:"ts"`
	CPU      float64 `json:"cpu"`     // CPU cores busy (1.5 = one and a half cores)
	CPUPct   float64 `json:"cpu_pct"` // of the cores it was given (0 when unlimited)
	MemUsed  int64   `json:"mem_used"`
	MemTotal int64   `json:"mem_total"` // its memory limit, or what it reports, 0 if unknown
	DiskUsed int64   `json:"disk_used"`
	DiskSize int64   `json:"disk_size"`
	RxBps    float64 `json:"rx_bps"`
	TxBps    float64 `json:"tx_bps"`
}

type vmLast struct {
	at      time.Time
	cpuNs   int64
	rx, tx  int64
	history []VMUsage
}

var vmUse = struct {
	sync.Mutex
	m map[string]*vmLast // host|name
}{m: map[string]*vmLast{}}

// parseSize reads Incus sizes ("4GiB", "512MiB", "20GB", "1073741824").
func parseSize(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	units := []struct {
		suf string
		mul float64
	}{{"TiB", 1 << 40}, {"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10}, {"TB", 1e12}, {"GB", 1e9}, {"MB", 1e6}, {"kB", 1e3}, {"KB", 1e3}, {"B", 1}}
	for _, u := range units {
		if strings.HasSuffix(s, u.suf) {
			v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(s, u.suf)), 64)
			if err != nil {
				return 0
			}
			return int64(v * u.mul)
		}
	}
	v, _ := strconv.ParseInt(s, 10, 64)
	return v
}

// cpuCount: how many cores a machine was given ("2", "0-3", "1,3"); 0 when unlimited.
func cpuCount(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if n, err := strconv.Atoi(s); err == nil {
		return float64(n)
	}
	n := 0
	for _, part := range strings.Split(s, ",") {
		if a, b, ok := strings.Cut(part, "-"); ok {
			x, _ := strconv.Atoi(a)
			y, _ := strconv.Atoi(b)
			if y >= x {
				n += y - x + 1
			}
		} else if part != "" {
			n++
		}
	}
	return float64(n)
}

// sampleVM turns a machine's totals into a reading, using the previous one.
func sampleVM(host string, in incus.Instance, now time.Time) []VMUsage {
	vmUse.Lock()
	defer vmUse.Unlock()
	key := host + "|" + in.Name
	l := vmUse.m[key]
	if l == nil {
		l = &vmLast{}
		vmUse.m[key] = l
	}
	u := VMUsage{TS: now.Unix(), MemUsed: in.MemUsed, DiskUsed: in.DiskUsed, DiskSize: parseSize(in.Disk)}
	u.MemTotal = parseSize(in.Memory)
	if u.MemTotal == 0 {
		u.MemTotal = in.MemTotal
	}
	running := in.Status == "Running"
	if running && !l.at.IsZero() {
		dt := now.Sub(l.at).Seconds()
		if dt >= 1 && in.CPUNs >= l.cpuNs {
			u.CPU = float64(in.CPUNs-l.cpuNs) / 1e9 / dt
			if n := cpuCount(in.CPUs); n > 0 {
				u.CPUPct = min(100, u.CPU/n*100)
			}
		}
		if dt >= 1 && in.NetRx >= l.rx && in.NetTx >= l.tx {
			u.RxBps, u.TxBps = float64(in.NetRx-l.rx)/dt, float64(in.NetTx-l.tx)/dt
		}
	}
	if !running {
		u.MemUsed = 0
	}
	// a reading less than a second after the last one only refreshes the totals
	if now.Sub(l.at) >= time.Second || l.at.IsZero() {
		l.at, l.cpuNs, l.rx, l.tx = now, in.CPUNs, in.NetRx, in.NetTx
		if running || len(l.history) > 0 {
			l.history = append(l.history, u)
			if len(l.history) > vmHistory {
				l.history = l.history[len(l.history)-vmHistory:]
			}
		}
	}
	return append([]VMUsage{}, l.history...)
}

func init() {
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/hosts/{host}/vms/usage", a.authed("vms.view", func(w http.ResponseWriter, r *http.Request) {
			host := r.PathValue("host")
			items := []incus.Instance{}
			if err := a.call(r.Context(), host, "GET", "/v1/vms", nil, &items); err != nil {
				a.fail(w, r, err)
				return
			}
			now := time.Now()
			out := map[string][]VMUsage{}
			for _, in := range items {
				out[in.Name] = sampleVM(host, in, now)
			}
			writeJSON(w, 200, map[string]any{"items": out, "at": now.Unix()})
		}))
	})
}
