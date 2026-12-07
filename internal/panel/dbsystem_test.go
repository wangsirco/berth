package panel

import "testing"

func TestSystemDatabasesAreProtected(t *testing.T) {
	for _, c := range []struct {
		engine, name string
		want         bool
	}{
		{"mariadb", "mysql", true}, {"mysql", "Performance_Schema", true}, {"mariadb", "sys", true},
		{"postgres", "template1", true}, {"postgres", "postgres", true},
		{"mariadb", "app_db", false}, {"postgres", "mysql", false}, {"redis", "0", false},
	} {
		if got := systemDB(c.engine, c.name); got != c.want {
			t.Errorf("%s/%s: got %v", c.engine, c.name, got)
		}
	}
	if keepsDropCopy(dbInstance{Native: "mariadb", Engine: "mariadb"}) != true {
		t.Error("a database installed on the system should be saved before it is dropped")
	}
}
