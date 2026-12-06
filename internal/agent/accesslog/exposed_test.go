package accesslog

import "testing"

func TestIsExposed(t *testing.T) {
	for _, c := range []struct {
		path   string
		status int
		size   int64
		ctype  string
		want   bool
	}{
		{"/.env", 200, 512, "application/octet-stream", true},
		{"/.git/config", 200, 92, "text/plain", true},
		{"/backup.zip", 206, 1 << 20, "application/zip", true},
		{"/dump.sql", 200, 3000, "", true},
		{"/.env", 404, 10, "text/plain", false},                 // refused
		{"/.env", 200, 2400, "text/html; charset=utf-8", false}, // a single-page app answering everything
		{"/wp-login.php", 200, 4000, "text/html", false},        // a real login page, not a secret
		{"/about", 200, 4000, "text/plain", false},
		{"/.env", 200, 0, "text/plain", false},
	} {
		if got := IsExposed(c.path, c.status, c.size, c.ctype); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
	}
}
