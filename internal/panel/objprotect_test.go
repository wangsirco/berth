package panel

import (
	"context"
	"testing"
)

// A static site's folder covered by a backup job shows up as backed up; an uptime check on
// its domain shows up as watched.
func TestObjectProtect(t *testing.T) {
	c := newTC(t)
	c.withFakeAgent()
	a := c.app
	a.db.Exec(`INSERT INTO sites(host, primary_domain, domains, enabled, target, tls, options, created_at, updated_at) VALUES('local','shop.example.com','["shop.example.com"]',1,'{"type":"static"}','{"mode":"internal"}','{}',0,0)`)
	var sid int64
	a.db.QueryRow(`SELECT id FROM sites`).Scan(&sid)
	p := a.objectProtect(context.Background(), "local", "site", itoa(sid))
	if p.Backup != nil || p.Source == nil || p.Source.Ref != "/srv/berth/caddy/sites/shop.example.com" || len(p.Sites) != 1 {
		t.Fatalf("before: %+v", p)
	}
	if _, err := a.db.Exec(`INSERT INTO backup_jobs(name, host, target_id, spec, enabled, created_at) VALUES('nightly','local',1,'{"sources":[{"type":"path","ref":"/srv/berth/caddy/sites"}],"cron":"0 3 * * *"}',1,0)`); err != nil {
		t.Fatal(err)
	}
	a.db.Exec(`INSERT INTO uptime_checks(spec, created_at) VALUES('{"name":"shop","kind":"http","target":"https://shop.example.com","interval":60}',0)`)
	p = a.objectProtect(context.Background(), "local", "site", itoa(sid))
	if p.Backup == nil || p.Backup.Job != "nightly" || len(p.Uptime) != 1 {
		t.Fatalf("after: %+v", p)
	}
}
