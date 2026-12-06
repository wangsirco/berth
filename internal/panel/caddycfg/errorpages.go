package caddycfg

// The pages visitors see when something is wrong: blocked, not found, too many requests, the
// application behind the site not answering, or the site stopped; and the page a new site
// shows until it has content. In the visitor's browser language (with a switcher), a small
// "Powered by Berth" link at the bottom, and nothing the visitor sent is written into the
// page — only the request id and the time, for whoever runs the site.

import (
	"encoding/json"
	"strconv"
	"strings"
)

type errPage struct {
	code  int
	match string // extra condition on {http.error.message}, e.g. stopped sites
	key   string // its words in pageText
	icon  string // a small inline SVG path set
}

const (
	iconBlock  = `<circle cx="24" cy="24" r="17"/><path d="M12 12l24 24"/>`
	iconFind   = `<circle cx="21" cy="21" r="12"/><path d="M30 30l9 9"/><path d="M17 21h8"/>`
	iconClock  = `<circle cx="24" cy="24" r="17"/><path d="M24 14v10l7 4"/>`
	iconPlug   = `<path d="M18 6v10M30 6v10M14 16h20v8a10 10 0 0 1-20 0z"/><path d="M24 34v8"/>`
	iconPause  = `<circle cx="24" cy="24" r="17"/><path d="M20 17v14M28 17v14"/>`
	iconWarn   = `<path d="M24 7l19 33H5z"/><path d="M24 20v9M24 34v1"/>`
	iconSprout = `<path d="M24 41V23"/><path d="M24 27c0-8 6-13 15-13 0 9-6 13-15 13z"/><path d="M24 31c0-7-5-11-13-11 0 8 5 11 13 11z"/>`
)

// StoppedMessage marks the error a stopped site answers with.
const StoppedMessage = "site stopped"

var errPages = []errPage{
	{503, StoppedMessage, "stopped", iconPause},
	{403, "", "403", iconBlock},
	{404, "", "404", iconFind},
	{429, "", "429", iconClock},
	{502, "", "502", iconPlug},
	{504, "", "504", iconPlug},
	{503, "", "503", iconPause},
	{500, "", "500", iconWarn},
}

const repoURL = "https://github.com/wangsirco/berth"

// visitorPage: a page in the visitor's language (picked by the browser, with a switcher).
// code is shown above the title (empty for none); meta adds the request id and time.
func visitorPage(key, icon, code string, meta bool) string {
	texts, _ := json.Marshal(pageText[key])
	ui, _ := json.Marshal(pageUI)
	css := `*{box-sizing:border-box}body{margin:0;min-height:100vh;display:flex;flex-direction:column;align-items:center;justify-content:center;font:15px/1.6 -apple-system,BlinkMacSystemFont,"PingFang SC","Hiragino Sans","Microsoft YaHei","Segoe UI",sans-serif;background:#f7f5f0;color:#26251f;padding:24px}` +
		`main{max-width:560px;width:100%;background:#fffdf9;border:1px solid #e4e0d6;border-radius:18px;padding:36px 32px}` +
		`main svg{width:44px;height:44px;fill:none;stroke:#6f6b62;stroke-width:3;stroke-linecap:round;stroke-linejoin:round}` +
		`.code{font:600 13px/1 ui-monospace,SFMono-Regular,Menlo,monospace;color:#6f6b62;letter-spacing:.08em;margin:18px 0 6px}` +
		`h1{font-size:22px;margin:14px 0 6px}.code+h1{margin-top:0}p{margin:0;color:#6f6b62}.host{font:13px ui-monospace,SFMono-Regular,Menlo,monospace;color:#8b877c;margin-top:14px;word-break:break-all}` +
		`.lang{margin-top:22px;display:flex;align-items:center;gap:8px;font-size:13px;color:#8b877c}select{font:inherit;color:inherit;background:transparent;border:1px solid #e4e0d6;border-radius:8px;padding:3px 6px}` +
		`.meta{margin-top:18px;padding-top:14px;border-top:1px solid #e4e0d6;font:12px/1.7 ui-monospace,SFMono-Regular,Menlo,monospace;color:#8b877c;word-break:break-all}` +
		`footer{margin-top:22px;font-size:12.5px;color:#8b877c}footer a{color:inherit;text-decoration:none;display:inline-flex;align-items:center;gap:7px}footer a:hover{color:#26251f}footer b{font-weight:650;letter-spacing:.01em}` +
		`footer svg{width:18px;height:18px}` +
		`@media (prefers-color-scheme:dark){body{background:#171714;color:#ecebe5}main{background:#22211d;border-color:#34322c}p{color:#a19d92}main svg{stroke:#a19d92}.meta,select{border-color:#34322c}footer a:hover{color:#ecebe5}}`
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex">`)
	title := pageText[key]["en"][0]
	if code != "" {
		title = code + " · " + title
	}
	b.WriteString(`<title>` + title + `</title><style>` + css + `</style></head><body><main>`)
	b.WriteString(`<svg viewBox="0 0 48 48" aria-hidden="true">` + icon + `</svg>`)
	if code != "" {
		b.WriteString(`<div class="code">` + code + `</div>`)
	}
	b.WriteString(`<h1 id="t">` + pageText[key]["en"][0] + `</h1><p id="m">` + pageText[key]["en"][1] + `</p>`)
	if key == "welcome" {
		b.WriteString(`<div class="host" id="h"></div>`)
	}
	b.WriteString(`<div class="lang"><label for="l" id="ll">Language</label><select id="l">`)
	for _, l := range pageLangs {
		b.WriteString(`<option value="` + l[0] + `">` + l[1] + `</option>`)
	}
	b.WriteString(`</select></div>`)
	if meta {
		b.WriteString(`<div class="meta"><span id="rq">Request</span> {http.request.uuid}<br>{time.now.common_log}</div>`)
	}
	b.WriteString(`</main><footer><a href="` + repoURL + `" target="_blank" rel="noopener"><svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3" y="11" width="4" height="9" rx="1.5" fill="#3f8f78"/><rect x="10" y="6" width="4" height="14" rx="1.5" fill="#3f8f78"/><rect x="17" y="9" width="4" height="11" rx="1.5" fill="#3f8f78"/></svg><b>Berth</b><span id="pw">` + pageUI["en"][2] + `</span></a></footer>`)
	// the visitor's language: one chosen here before, else the browser's, else English
	b.WriteString(`<script>(function(){var T=` + string(texts) + `,U=` + string(ui) + `;` +
		`function g(i){return document.getElementById(i)}` +
		`function pick(){var s;try{s=localStorage.getItem("berth.pagelang")}catch(e){}if(s&&T[s])return s;` +
		`var ls=navigator.languages||[navigator.language||"en"];for(var i=0;i<ls.length;i++){var l=String(ls[i]),b=l.toLowerCase();` +
		`if(b.indexOf("zh")===0)return /tw|hk|mo|hant/.test(b)?"zh-TW":"zh-CN";if(T[l])return l;var p=b.split("-")[0];if(T[p])return p}return "en"}` +
		`function show(l){var t=T[l]||T.en,u=U[l]||U.en;document.documentElement.lang=l;g("t").textContent=t[0];g("m").textContent=t[1];g("l").value=l;g("ll").textContent=u[0];g("pw").textContent=u[2];if(g("rq"))g("rq").textContent=u[1]}` +
		`if(g("h"))g("h").textContent=location.hostname;` +
		`g("l").onchange=function(){try{localStorage.setItem("berth.pagelang",this.value)}catch(e){}show(this.value)};show(pick())})()</script>`)
	b.WriteString(`</body></html>`)
	return b.String()
}

func errorHTML(p errPage, code string) string { return visitorPage(p.key, p.icon, code, true) }

// WelcomeRoute is the shared route that answers a new site's front page while its folder
// is still empty (see welcomeIfEmpty).
const WelcomeRoute = "berth_welcome"

func welcomeNamedRoute() obj {
	return obj{"handle": []any{obj{"handler": "static_response", "status_code": 200, "body": visitorPage("welcome", iconSprout, "", false),
		"headers": obj{"Content-Type": []string{"text/html; charset=utf-8"}, "Cache-Control": []string{"no-store"}, "X-Content-Type-Options": []string{"nosniff"}}}}, "terminal": true}
}

// welcomeIfEmpty: a static or PHP site's front page, while there is nothing to show yet
// (no index file in its folder), is the "just created" page. It disappears on its own
// once the owner uploads an index.html or index.php.
func welcomeIfEmpty(root string) obj {
	return obj{"match": []any{obj{"path": []string{"/"}, "not": []any{obj{"file": obj{"root": root, "try_files": []string{"index.html", "index.htm", "index.php"}}}}}},
		"handle": []any{obj{"handler": "invoke", "name": WelcomeRoute}}, "terminal": true}
}

// errorRoutes: what a server answers when a handler fails or refuses. Matched on the status
// (and, for stopped sites, the error's message); anything else falls back to the 500 page.
func errorRoutes() []any {
	var out []any
	for _, p := range errPages {
		expr := "{http.error.status_code} == " + strconv.Itoa(p.code)
		if p.match != "" {
			expr += ` && {http.error.message} == "` + p.match + `"`
		}
		out = append(out, obj{
			"match":    []any{obj{"expression": expr}},
			"handle":   []any{errResponse(p, strconv.Itoa(p.code))},
			"terminal": true,
		})
	}
	// any other 4xx/5xx: the generic page with its real code
	gen := errPages[len(errPages)-1]
	out = append(out, obj{"handle": []any{errResponse(gen, "{http.error.status_code}")}})
	return out
}

func errResponse(p errPage, code string) obj {
	return obj{"handler": "static_response", "status_code": "{http.error.status_code}", "body": errorHTML(p, code),
		"headers": obj{"Content-Type": []string{"text/html; charset=utf-8"}, "Cache-Control": []string{"no-store"}, "X-Content-Type-Options": []string{"nosniff"}}}
}

// refuse: stop with an error so the error page answers (instead of an empty response).
func refuse(code int, msg string) obj {
	return obj{"handler": "error", "status_code": code, "error": msg}
}
