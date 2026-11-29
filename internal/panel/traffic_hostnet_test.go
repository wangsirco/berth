package panel

import (
	"context"
	"testing"
	"time"
)

// A host-network container has no traffic of its own: whatever older versions counted
// for it (the whole machine's) is dropped, and nothing new is added.
func TestHostNetTrafficNotCounted(t *testing.T) {
	c := newTC(t)
	fa := c.withFakeAgent()
	h := hourOf(time.Now())
	c.app.db.Exec(`INSERT INTO traffic_hourly(host, key, hour, rx, tx) VALUES('local','proxy-1',?,?,?)`, h, 184<<30, 90<<30)
	fa.mu.Lock()
	fa.traffic = []map[string]any{{"name": "proxy-1", "id": "p1", "host_network": true}, {"name": "web-1", "id": "w1", "rx": 100, "tx": 50}}
	fa.mu.Unlock()
	ctx := context.Background()
	c.app.sampleTraffic(ctx, "local")
	fa.mu.Lock()
	fa.traffic = []map[string]any{{"name": "proxy-1", "id": "p1", "host_network": true}, {"name": "web-1", "id": "w1", "rx": 300, "tx": 80}}
	fa.mu.Unlock()
	c.app.sampleTraffic(ctx, "local")
	var n int
	c.app.db.QueryRow(`SELECT COUNT(*) FROM traffic_hourly WHERE key='proxy-1'`).Scan(&n)
	if n != 0 {
		t.Fatalf("host-network rows kept: %d", n)
	}
	var rx int64
	c.app.db.QueryRow(`SELECT rx FROM traffic_hourly WHERE key='web-1'`).Scan(&rx)
	if rx != 200 {
		t.Fatalf("web-1 rx = %d", rx)
	}
}
