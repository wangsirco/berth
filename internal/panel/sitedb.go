package panel

// A site's own database: made together with a PHP site (or later from its overview), on
// a MySQL/MariaDB server Berth knows. The site remembers the database name, user,
// password (encrypted) and the address its PHP uses to reach it, so the overview can
// show what to type into an installer such as WordPress's.

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/change"
	"github.com/wangsirco/berth/internal/errs"
)

type siteDB struct {
	Instance     int64  `json:"instance"`
	InstanceName string `json:"instance_name,omitempty"`
	Engine       string `json:"engine,omitempty"`
	Name         string `json:"name"`
	User         string `json:"user"`
	Password     string `json:"password,omitempty"`
	Addr         string `json:"addr"` // what the site's PHP puts in DB_HOST
	CreatedAt    int64  `json:"created_at"`
	Gone         bool   `json:"gone,omitempty"` // the database server was removed from Berth
}

var dbNameClean = regexp.MustCompile(`[^a-z0-9]+`)

// siteDBName: a short name from the site's first label ("shop.example.com" → "shop"),
// with a prefix, and a number added when that name is taken already.
func (a *App) siteDBName(host string, s Site, prefix string) string {
	base := dbNameClean.ReplaceAllString(strings.ToLower(strings.SplitN(s.Primary(), ".", 2)[0]), "_")
	name := truncate(prefix+"_"+base, 30)
	for i := 2; i < 100; i++ {
		var n int
		a.db.QueryRow(`SELECT COUNT(*) FROM site_dbs WHERE host=? AND name=?`, host, name).Scan(&n)
		if n == 0 {
			break
		}
		name = truncate(prefix+"_"+base, 27) + strconv.Itoa(i)
	}
	return name
}

// createSiteDB makes a database and a user of its own for a PHP site and remembers them.
func (a *App) createSiteDB(env change.Env, s Site, instance int64, prefix string) (siteDB, error) {
	d, err := a.dbInstance(env.Host, instance)
	if err != nil {
		return siteDB{}, err
	}
	if d.Engine != "mysql" && d.Engine != "mariadb" {
		return siteDB{}, errs.New(400, "php.need_mysql")
	}
	native := isNativePHP(&s)
	addr := d.Container
	if addr == "" {
		addr = d.Addr
	} else if native {
		// the site's PHP runs on the host: reach the database where its container publishes it
		st, err := a.dbRemoteState(env.Ctx, env.Host, d.ID)
		if err != nil || st.Port == 0 {
			return siteDB{}, errs.New(409, "php.db_not_published", "name", d.Name)
		}
		addr = "127.0.0.1:" + strconv.Itoa(st.Port)
	} else {
		// the PHP runtime lives on berth-edge: put the database there too (no ports opened)
		if err := a.call(env.Ctx, env.Host, "POST", "/v1/edge/connect", map[string]string{"container": d.Container}, nil); err != nil {
			return siteDB{}, err
		}
	}
	name := a.siteDBName(env.Host, s, prefix)
	out := siteDB{Instance: d.ID, InstanceName: d.Name, Engine: d.Engine, Name: name, User: name, Password: randomPassword(20), Addr: addr, CreatedAt: time.Now().Unix()}
	env.Log("creating database %s and user %s on %s", out.Name, out.User, d.Name)
	if err := a.dbAdmin(env, dbParams{Instance: d.ID, Name: out.Name}, "create_db"); err != nil {
		return siteDB{}, err
	}
	if err := a.dbAdmin(env, dbParams{Instance: d.ID, Name: out.Name, User: out.User, Password: out.Password}, "create_user"); err != nil {
		return siteDB{}, err
	}
	enc, err := a.seal([]byte(out.Password))
	if err != nil {
		return siteDB{}, err
	}
	_, err = a.db.Exec(`INSERT OR REPLACE INTO site_dbs (host, site_id, instance, name, user, pass_enc, addr, created_at) VALUES (?,?,?,?,?,?,?,?)`,
		env.Host, s.ID, d.ID, out.Name, out.User, enc, out.Addr, out.CreatedAt)
	return out, err
}

// siteDBs lists a site's databases; the password only when asked for.
func (a *App) siteDBs(host string, id int64, withPassword bool) []siteDB {
	rows, err := a.db.Query(`SELECT s.instance, COALESCE(d.name,''), COALESCE(d.engine,''), s.name, s.user, s.pass_enc, s.addr, s.created_at, d.id IS NULL
		FROM site_dbs s LEFT JOIN databases d ON d.id = s.instance AND d.host = s.host WHERE s.host=? AND s.site_id=? ORDER BY s.created_at`, host, id)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []siteDB{}
	for rows.Next() {
		var x siteDB
		var enc []byte
		if rows.Scan(&x.Instance, &x.InstanceName, &x.Engine, &x.Name, &x.User, &enc, &x.Addr, &x.CreatedAt, &x.Gone) != nil {
			continue
		}
		if withPassword && len(enc) > 0 {
			if p, err := a.open(enc); err == nil {
				x.Password = string(p)
			}
		}
		out = append(out, x)
	}
	return out
}

func init() {
	change.Register(change.Kind{
		Name: "site.db_create", Perm: "sites.manage", Scope: "sites:write", Title: "kind.site.db_create", CLI: "berth site db-create {{.id}} {{.instance}}",
		Params: change.ParamSchema{Props: map[string]change.Prop{"id": {Type: "integer", Desc: "a PHP site"}, "instance": {Type: "integer", Desc: "MySQL/MariaDB server for the new database"}},
			Required: []string{"id", "instance"}},
		Plan: func(env change.Env, raw json.RawMessage) (change.Plan, error) {
			a := svc(env)
			var p struct{ ID, Instance int64 }
			json.Unmarshal(raw, &p)
			s, err := a.site(env.Host, p.ID)
			if err != nil {
				return change.Plan{}, err
			}
			d, err := a.dbInstance(env.Host, p.Instance)
			if err != nil || (d.Engine != "mysql" && d.Engine != "mariadb") {
				return change.Plan{}, errs.New(400, "php.need_mysql")
			}
			name := a.siteDBName(env.Host, s, "db")
			return change.Plan{Summary: "plan.site.db_create", SummaryP: map[string]any{"domain": s.Primary(), "db": d.Name, "name": name}, Risk: change.RiskLow,
				Commands: []string{"CREATE DATABASE `" + name + "`", "CREATE USER '" + name + "'@'%' …; GRANT ALL ON `" + name + "`.* …"},
				Affected: []change.Object{{Type: "site", ID: strconv.FormatInt(s.ID, 10), Name: s.Primary(), Host: env.Host}}}, nil
		},
		Apply: func(env change.Env, raw json.RawMessage) (any, *change.UndoRecipe, error) {
			a := svc(env)
			var p struct{ ID, Instance int64 }
			json.Unmarshal(raw, &p)
			s, err := a.site(env.Host, p.ID)
			if err != nil {
				return nil, nil, err
			}
			d, err := a.createSiteDB(env, s, p.Instance, "db")
			if err != nil {
				return nil, nil, err
			}
			d.Password = "" // not in the change record; the site's page shows it
			return d, nil, nil
		},
	})
	routeHooks = append(routeHooks, func(a *App, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/v1/hosts/{host}/sites/{id}/db", a.authed("sites.view", func(w http.ResponseWriter, r *http.Request) {
			id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
			host := r.PathValue("host")
			if _, err := a.site(host, id); err != nil {
				a.fail(w, r, err)
				return
			}
			// the password only for people who may change the site
			writeJSON(w, 200, map[string]any{"items": a.siteDBs(host, id, currentUser(r).Can("sites.manage"))})
		}))
	})
}
