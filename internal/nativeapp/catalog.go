// Package nativeapp is the store's catalog of native apps: one manifest per app saying where
// its official download is (pinned by SHA-256), how it runs, which port and how to change it,
// what each folder holds and whether to back it up, and what the panel can do with it.
package nativeapp

import (
	"strconv"
	"sync"

	"embed"
	"errors"
	"fmt"
	"github.com/wangsirco/berth/internal/trust"
	"io/fs"
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

//go:embed apps/*.yaml
var appsFS embed.FS

type Text map[string]string // locale → text

func (t Text) In(locale string) string {
	if v := t[locale]; v != "" {
		return v
	}
	if v := t["zh-CN"]; v != "" {
		return v
	}
	return t["en"]
}

type Source struct {
	URL      string   `yaml:"url" json:"url,omitempty"`
	Registry string   `yaml:"registry" json:"registry,omitempty"`
	Repo     string   `yaml:"repo" json:"repo,omitempty"`
	SHA256   string   `yaml:"sha256" json:"sha256"`
	Format   string   `yaml:"format" json:"format"`
	Paths    []string `yaml:"paths" json:"paths,omitempty"`
	Strip    int      `yaml:"strip" json:"strip,omitempty"`
	As       string   `yaml:"as" json:"as,omitempty"`
	// Track: where newer official versions of this download are found (read by the catalog
	// builder, scripts/appcatalog; the panel never fetches from here itself)
	Track *Track `yaml:"track" json:"-"`
}

// Track: how to find the newest official version of one download.
type Track struct {
	DockerTag string `yaml:"docker_tag"` // regexp over the image's tags; group 1 is the version
	GitHub    string `yaml:"github"`     // owner/repo whose releases name the versions
	Tag       string `yaml:"tag"`        // regexp over release tags; group 1 is the version
	URL       string `yaml:"url"`        // download address, {version} filled in
	Sum       bool   `yaml:"sum"`        // the project publishes <url>.sha256sum: compare with it
}

type Folder struct {
	Label  string `yaml:"label" json:"label"`   // user_data | config | cache | logs | media
	Backup string `yaml:"backup" json:"backup"` // required | recommended | never
	Note   Text   `yaml:"note" json:"note,omitempty"`
}

// GrantDecl: a folder outside the app it asks for (a media library), chosen at install
type GrantDecl struct {
	Key      string `yaml:"key" json:"key"`
	Name     Text   `yaml:"name" json:"name"`
	Note     Text   `yaml:"note" json:"note,omitempty"`
	Write    bool   `yaml:"write" json:"write"`
	Multiple bool   `yaml:"multiple" json:"multiple"`
	Required bool   `yaml:"required" json:"required"`
}

type Action struct {
	ID     string `yaml:"id" json:"id"`
	Kind   string `yaml:"kind" json:"kind"` // link
	Path   string `yaml:"path" json:"path"`
	Secret string `yaml:"secret" json:"secret,omitempty"` // shows this secret next to it (e.g. the admin token)
}

type Manifest struct {
	ID         string            `yaml:"id" json:"id"`
	Name       string            `yaml:"name" json:"name"`
	Category   string            `yaml:"category" json:"category"`
	Importance string            `yaml:"importance" json:"importance"` // critical | recommended | none
	Summary    Text              `yaml:"summary" json:"summary"`
	Homepage   string            `yaml:"homepage" json:"homepage"`
	License    string            `yaml:"license" json:"license"`
	Version    string            `yaml:"version" json:"version"`
	Origin     string            `yaml:"origin" json:"origin"`
	Docker     string            `yaml:"docker" json:"docker,omitempty"`
	SizeMB     int               `yaml:"size_mb" json:"size_mb"`
	MemoryMB   int               `yaml:"memory_mb" json:"memory_mb"`
	Sources    []Source          `yaml:"sources" json:"sources"`
	Exec       string            `yaml:"exec" json:"exec"`
	Args       []string          `yaml:"args" json:"args,omitempty"`
	Env        map[string]string `yaml:"env" json:"env,omitempty"`
	Secrets    map[string]string `yaml:"secrets" json:"-"`
	SecretKeys []string          `yaml:"-" json:"secrets,omitempty"`
	Port       struct {
		Default int    `yaml:"default" json:"default"`
		Health  string `yaml:"health" json:"health"`
	} `yaml:"port" json:"port"`
	LAN        bool              `yaml:"lan" json:"lan,omitempty"`
	NeedsHTTPS bool              `yaml:"needs_https" json:"needs_https,omitempty"`
	Folders    map[string]Folder `yaml:"folders" json:"folders"`
	Grants     []GrantDecl       `yaml:"grants" json:"grants,omitempty"`
	Actions    []Action          `yaml:"actions" json:"actions,omitempty"`
	Import     *struct {
		Where   string   `yaml:"where" json:"where"` // browser | server
		Formats []string `yaml:"formats" json:"formats"`
	} `yaml:"import" json:"import,omitempty"`
	Files []struct {
		Path    string `yaml:"path" json:"path"`
		Content string `yaml:"content" json:"-"`
		Replace bool   `yaml:"replace" json:"-"`
		Patch   []struct {
			Regex string `yaml:"regex" json:"regex"`
			With  string `yaml:"with" json:"with"`
		} `yaml:"patch" json:"-"`
	} `yaml:"files" json:"-"`
	Packages struct {
		DNF []string `yaml:"dnf" json:"dnf,omitempty"`
		APT []string `yaml:"apt" json:"apt,omitempty"`
	} `yaml:"packages" json:"packages"`
	// Security: how the app should be protected once it has an address — the preset the
	// install wizard offers (see panel/secpresets.go), its official clients, paths only the
	// LAN should reach, and its sign-in endpoint (failed sign-ins count against a visitor)
	Security struct {
		Preset       string   `yaml:"preset" json:"preset,omitempty"`
		Clients      []string `yaml:"clients" json:"clients,omitempty"`
		PrivatePaths []string `yaml:"private_paths" json:"private_paths,omitempty"`
		LoginPath    string   `yaml:"login_path" json:"login_path,omitempty"`
	} `yaml:"security" json:"security"`
	// Update: how the catalog builder names a new release (the version comes from source
	// VersionFrom; Origin is rewritten with {version} and {v<N>} for source N's version)
	Update struct {
		VersionFrom int    `yaml:"version_from"`
		Origin      string `yaml:"origin"`
	} `yaml:"update" json:"-"`
	ThirdParty bool `yaml:"-" json:"third_party,omitempty"`
	// Trust: who stands behind a third-party manifest (official apps leave it empty)
	Trust *trust.Level `yaml:"-" json:"trust,omitempty"`
	// BuiltinVersion: the version built into this Berth, when the update catalog offers a
	// newer one (then Version, Origin and Sources come from the catalog)
	BuiltinVersion string `yaml:"-" json:"builtin_version,omitempty"`
}

var idRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,30}$`)
var shaRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (m *Manifest) Validate() error {
	if !idRe.MatchString(m.ID) || m.Name == "" || m.Version == "" || m.Exec == "" {
		return errors.New("id, name, version and exec are needed")
	}
	if m.Port.Default < 1 || m.Port.Default > 65535 {
		return errors.New("a default port is needed")
	}
	if len(m.Sources) == 0 {
		return errors.New("no download")
	}
	for _, s := range m.Sources {
		if !shaRe.MatchString(s.SHA256) {
			return errors.New("every download needs its SHA-256")
		}
		if s.URL == "" && (s.Registry == "" || s.Repo == "") {
			return errors.New("a download needs a URL or a registry layer")
		}
		switch s.Format {
		case "tar.gz", "tar.xz", "tar", "file":
		default:
			return fmt.Errorf("format %q", s.Format)
		}
	}
	for k := range m.Folders {
		switch k {
		case "data", "config", "cache", "logs":
		default:
			return fmt.Errorf("folder %q", k)
		}
	}
	for k := range m.Secrets {
		m.SecretKeys = append(m.SecretKeys, k)
	}
	sort.Strings(m.SecretKeys)
	return nil
}

var catalog []Manifest

func init() {
	ents, _ := fs.Glob(appsFS, "apps/*.yaml")
	for _, e := range ents {
		b, _ := appsFS.ReadFile(e)
		var m Manifest
		if err := yaml.Unmarshal(b, &m); err != nil {
			panic(e + ": " + err.Error())
		}
		if err := m.Validate(); err != nil {
			panic(e + ": " + err.Error())
		}
		catalog = append(catalog, m)
	}
	sort.Slice(catalog, func(i, j int) bool { return catalog[i].Name < catalog[j].Name })
}

// Catalog: the built-in apps (with newer versions from the update catalog applied), then
// third-party apps added in developer mode.
func Catalog() []Manifest {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Manifest, 0, len(catalog)+len(extra))
	for _, m := range catalog {
		out = append(out, withOverride(m))
	}
	for _, m := range extra {
		out = append(out, m)
	}
	return out
}

func Get(id string) (Manifest, bool) {
	for _, m := range Catalog() {
		if m.ID == id {
			return m, true
		}
	}
	return Manifest{}, false
}

// Builtin: the app exactly as built into this Berth (no catalog update applied).
func Builtin(id string) (Manifest, bool) {
	for _, m := range catalog {
		if m.ID == id {
			return m, true
		}
	}
	return Manifest{}, false
}

// Override: what the update catalog says about a newer release of a built-in app.
type Override struct {
	Version string   `json:"version"`
	Origin  string   `json:"origin"`
	Sources []Source `json:"sources"`
	Notes   string   `json:"notes,omitempty"`
}

var (
	mu        sync.RWMutex
	overrides = map[string]Override{}
	extra     []Manifest
)

// SetOverrides replaces the catalog updates in use (only newer versions take effect).
func SetOverrides(o map[string]Override) {
	mu.Lock()
	overrides = o
	mu.Unlock()
}

// SetThirdParty replaces the third-party apps (ids of built-in apps are ignored).
func SetThirdParty(l []Manifest) {
	var keep []Manifest
	for _, m := range l {
		if _, ok := Builtin(m.ID); !ok {
			m.ThirdParty = true
			keep = append(keep, m)
		}
	}
	mu.Lock()
	extra = keep
	mu.Unlock()
}

func withOverride(m Manifest) Manifest {
	o, ok := overrides[m.ID]
	if !ok || len(o.Sources) != len(m.Sources) || !Newer(o.Version, m.Version) {
		return m
	}
	for _, s := range o.Sources {
		if !shaRe.MatchString(s.SHA256) || (s.URL == "" && (s.Registry == "" || s.Repo == "")) {
			return m
		}
	}
	m.BuiltinVersion = m.Version
	m.Version, m.Sources = o.Version, o.Sources
	if o.Origin != "" {
		m.Origin = o.Origin
	}
	return m
}

var numRe = regexp.MustCompile(`\d+`)

// Newer: is version a later than b? Compared number by number ("1.38.0" > "1.37.12",
// "7.1.4-3" > "7.1.4-2"); text between numbers is ignored.
func Newer(a, b string) bool {
	x, y := numRe.FindAllString(a, -1), numRe.FindAllString(b, -1)
	for i := 0; i < max(len(x), len(y)); i++ {
		var p, q int
		if i < len(x) {
			p, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			q, _ = strconv.Atoi(y[i])
		}
		if p != q {
			return p > q
		}
	}
	return false
}

// Parse: a manifest the person supplies (developer mode)
func Parse(b []byte) (Manifest, error) {
	var m Manifest
	if err := yaml.Unmarshal(b, &m); err != nil {
		return m, err
	}
	m.ThirdParty = true
	return m, m.Validate()
}

// Render fills {{app}} {{data}} {{config}} {{cache}} {{logs}} {{port}} {{url}}; a value left
// empty (no address yet) drops the variable
func Render(tpl map[string]string, vars map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range tpl {
		empty := false
		for name, val := range vars {
			if strings.Contains(v, "{{"+name+"}}") && val == "" {
				empty = true
			}
			v = strings.ReplaceAll(v, "{{"+name+"}}", val)
		}
		if !empty {
			out[k] = v
		}
	}
	return out
}

// Pointer: an app the store lists whose best form here is the container template — said
// plainly, with the reason, instead of a native build that would not be the official one
type Pointer struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Template string `json:"template"` // the container template's id
	Summary  Text   `json:"summary"`
	Why      Text   `json:"why"`
}

var Pointers = []Pointer{
	{ID: "home-assistant", Name: "Home Assistant", Category: "home", Template: "home-assistant",
		Summary: Text{"zh-CN": "智能家居中枢：把灯、插座、传感器、空调接到一起，自动化控制。", "zh-TW": "智慧家庭中樞：把燈、插座、感測器、冷氣接到一起，自動化控制。", "en": "Smart home hub: lights, plugs, sensors and climate in one place, with automations."},
		Why:     Text{"zh-CN": "Home Assistant 官方只支持容器版和自己的系统；直接装要临时拼装几百个 Python 依赖，做不到「只用官方发布、校验和写死」，所以这里用官方容器。", "zh-TW": "Home Assistant 官方只支援容器版和自己的系統；直接安裝要臨時拼裝幾百個 Python 相依套件，做不到「只用官方發布、校驗和寫死」，所以這裡用官方容器。", "en": "Home Assistant officially supports only its container and its own OS; a native install would assemble hundreds of unpinned Python packages, so the official container is used."}},
	{ID: "nextcloud", Name: "Nextcloud", Category: "cloud", Template: "nextcloud",
		Summary: Text{"zh-CN": "私有网盘：文件同步、相册、日历、通讯录、在线协作。", "zh-TW": "私有雲端硬碟：檔案同步、相簿、行事曆、通訊錄、線上協作。", "en": "Private cloud: file sync, photos, calendars, contacts, collaboration."},
		Why:     Text{"zh-CN": "Nextcloud 需要 PHP、数据库、缓存一起配好；官方容器版已经全部配好，升级也最稳，所以这里用官方容器。", "zh-TW": "Nextcloud 需要 PHP、資料庫、快取一起設好；官方容器版已經全部設好，升級也最穩，所以這裡用官方容器。", "en": "Nextcloud needs PHP, a database and a cache set up together; the official container has all of it and upgrades most safely."}},
}
