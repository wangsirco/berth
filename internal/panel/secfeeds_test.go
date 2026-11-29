package panel

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseFeed(t *testing.T) {
	netset := "# FireHOL\n1.2.3.0/24\n10.0.0.0/8\n0.0.0.0/8\n5.6.7.8\n224.0.0.0/3\nnot-an-ip\n9.9.9.0/24 ; comment\n"
	got := parseFeed("netset", strings.NewReader(netset))
	if !reflect.DeepEqual(got, []string{"1.2.3.0/24", "5.6.7.8/32", "9.9.9.0/24"}) {
		t.Fatalf("netset: %v", got)
	}
	sh := `{"cidr":"1.10.16.0/20","sblid":"SBL256894","rir":"apnic"}` + "\n" + `{"type":"metadata","timestamp":1}` + "\n"
	if got := parseFeed("spamhaus", strings.NewReader(sh)); !reflect.DeepEqual(got, []string{"1.10.16.0/20"}) {
		t.Fatalf("spamhaus: %v", got)
	}
}
