package firewall

import "testing"

func TestFeedScanLine(t *testing.T) {
	line := func(port string) string {
		return "1795876525.123456 mini kernel: berth-portscan: IN=eth0 OUT= MAC=aa SRC=198.51.100.9 DST=10.0.0.2 LEN=44 TOS=0x00 PROTO=TCP SPT=40000 DPT=" + port + " WINDOW=1024 SYN URGP=0"
	}
	var got *PortScan
	for i, p := range []string{"21", "23", "25", "110", "143", "445", "3389"} {
		if s := feedScanLine(line(p), int64(100+i)); s != nil {
			t.Fatal("not yet")
		}
	}
	got = feedScanLine(line("5900"), 110)
	if got == nil || got.IP != "198.51.100.9" || len(got.Ports) != 8 {
		t.Fatalf("%+v", got)
	}
	// slow knocking over minutes is not a scan
	for i, p := range []string{"1", "2", "3", "4", "5", "6", "7", "8"} {
		if s := feedScanLine(line(p), int64(1000+i*90)); s != nil {
			t.Fatal("spread out")
		}
	}
}
