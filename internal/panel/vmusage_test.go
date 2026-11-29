package panel

import (
	"testing"
	"time"

	"github.com/wangsirco/berth/internal/agent/incus"
)

func TestVMUsage(t *testing.T) {
	if parseSize("4GiB") != 4<<30 || parseSize("512MiB") != 512<<20 || parseSize("20GB") != 20e9 || parseSize("") != 0 {
		t.Fatal("sizes")
	}
	if cpuCount("2") != 2 || cpuCount("0-3") != 4 || cpuCount("1,3") != 2 || cpuCount("") != 0 {
		t.Fatal("cpus")
	}
	t0 := time.Unix(1000, 0)
	in := incus.Instance{Name: "vm1", Status: "Running", CPUs: "2", Memory: "2GiB", CPUNs: 10e9, NetRx: 1000, MemUsed: 1 << 30}
	h := sampleVM("h", in, t0)
	if len(h) != 1 || h[0].CPU != 0 {
		t.Fatalf("first reading has no rate: %+v", h)
	}
	in.CPUNs += 5e9 // one core busy for 5 s
	in.NetRx += 5000
	h = sampleVM("h", in, t0.Add(5*time.Second))
	u := h[len(h)-1]
	if u.CPU != 1 || u.CPUPct != 50 || u.RxBps != 1000 || u.MemTotal != 2<<30 {
		t.Fatalf("%+v", u)
	}
}
