package firewall

// Port scans: someone knocking on many closed ports in a short time. The nftables table
// logs the first packet of every TCP connection to a port nothing listens on (rate-limited),
// and this reads those kernel log lines. One address touching scanPorts or more different
// closed ports within scanWindow counts as one port scan.

import (
	"bufio"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	scanPorts  = 8
	scanWindow = 60 // seconds
)

// PortScan is one detected scan.
type PortScan struct {
	TS    int64  `json:"ts"`
	IP    string `json:"ip"`
	Ports []int  `json:"ports"`
}

var scans struct {
	sync.Mutex
	list []PortScan
	seen map[string]map[int]int64 // address → closed port → last time
	last time.Time
}

var scanLine = regexp.MustCompile(`berth-portscan: .*?SRC=([0-9a-fA-F:.]+) .*?DPT=(\d+)`)

// syncListening puts the ports something listens on into the table's set.
func syncListening(ctx context.Context) {
	ports := map[int]bool{}
	for _, l := range Listening() {
		if l.Proto == "tcp" {
			ports[l.Port] = true
		}
	}
	var l []string
	for p := range ports {
		l = append(l, strconv.Itoa(p))
	}
	sort.Strings(l)
	script := "flush set inet berth listen_tcp\n"
	if len(l) > 0 {
		script += "add element inet berth listen_tcp { " + strings.Join(l, ", ") + " }\n"
	}
	runStdin(ctx, script, "nft", "-f", "-")
}

// feedScanLine counts one logged packet; returns a scan when the address crosses the line.
func feedScanLine(line string, now int64) *PortScan {
	m := scanLine.FindStringSubmatch(line)
	if m == nil {
		return nil
	}
	port, _ := strconv.Atoi(m[2])
	ip := m[1]
	if scans.seen == nil {
		scans.seen = map[string]map[int]int64{}
	}
	ps := scans.seen[ip]
	if ps == nil {
		ps = map[int]int64{}
		scans.seen[ip] = ps
	}
	ps[port] = now
	var recent []int
	for p, t := range ps {
		if now-t <= scanWindow {
			recent = append(recent, p)
		} else {
			delete(ps, p)
		}
	}
	if len(recent) < scanPorts {
		return nil
	}
	sort.Ints(recent)
	delete(scans.seen, ip) // start counting again for the next scan
	return &PortScan{TS: now, IP: ip, Ports: recent}
}

// WatchPortScans keeps the listening set current and reads the kernel log.
func WatchPortScans(ctx context.Context) {
	if !has("nft") || !has("journalctl") {
		return
	}
	upgradeTable(ctx)
	since := time.Now()
	for {
		syncListening(ctx)
		readScanLog(ctx, since)
		since = time.Now().Add(-2 * time.Second)
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}

func readScanLog(ctx context.Context, since time.Time) {
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(c, "journalctl", "-k", "--no-pager", "-o", "short-unix", "--since", fmt.Sprintf("@%d", since.Unix()), "-g", "berth-portscan:")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if cmd.Start() != nil {
		return
	}
	sc := bufio.NewScanner(out)
	scans.Lock()
	for sc.Scan() {
		line := sc.Text()
		ts := time.Now().Unix()
		if f := strings.Fields(line); len(f) > 0 {
			if v, err := strconv.ParseFloat(f[0], 64); err == nil {
				ts = int64(v)
			}
		}
		if s := feedScanLine(line, ts); s != nil {
			scans.list = append(scans.list, *s)
			if len(scans.list) > 500 {
				scans.list = scans.list[len(scans.list)-500:]
			}
		}
	}
	scans.Unlock()
	cmd.Wait()
}

// ScansSince lists the scans detected after ts.
func ScansSince(ts int64) []PortScan {
	scans.Lock()
	defer scans.Unlock()
	out := []PortScan{}
	for _, s := range scans.list {
		if s.TS > ts {
			out = append(out, s)
		}
	}
	return out
}

// upgradeTable adds what newer versions put in the table (reputation sets, the listening
// set and the scan log) to a table made by an older version, without touching its rules:
// the reputation drops go first in each chain, the scan log last in the input chain.
func upgradeTable(ctx context.Context) {
	if _, err := run(ctx, "nft", "list", "table", "inet", "berth"); err != nil {
		return
	}
	if _, err := run(ctx, "nft", "list", "set", "inet", "berth", "rep_v4"); err == nil {
		return
	}
	script := `add set inet berth rep_v4 { type ipv4_addr; flags interval; auto-merge; }
add set inet berth rep_v6 { type ipv6_addr; flags interval; auto-merge; }
add set inet berth listen_tcp { type inet_service; }
insert rule inet berth input ip saddr @rep_v4 drop
insert rule inet berth input ip6 saddr @rep_v6 drop
insert rule inet berth forward ip saddr @rep_v4 drop
insert rule inet berth forward ip6 saddr @rep_v6 drop
add rule inet berth input tcp flags & (fin|syn|rst|ack) == syn ct state new tcp dport != @listen_tcp limit rate 30/second log prefix "berth-portscan: " level info
`
	if out, err := runStdin(ctx, script, "nft", "-f", "-"); err != nil {
		fmt.Printf("berth agent: firewall upgrade: %s\n", out)
		return
	}
	loadReputation(ctx)
}
