package accesslog

import (
	"reflect"
	"testing"
)

func TestMergePrefixes(t *testing.T) {
	got := MergePrefixes([]string{"10.0.1.0/24", "10.0.0.0/24", "10.0.2.0/23", "10.0.2.128/25", "192.168.1.7/32", "2001:db8::/33", "2001:db8:8000::/33"})
	want := []string{"10.0.0.0/22", "192.168.1.7/32", "2001:db8::/32"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	got = MergePrefixes([]string{"10.0.0.1/32", "10.0.0.2/32"})
	if !reflect.DeepEqual(got, []string{"10.0.0.1/32", "10.0.0.2/32"}) {
		t.Fatalf("unaligned neighbours stay two: %v", got)
	}
}
