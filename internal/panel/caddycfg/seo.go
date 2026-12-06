package caddycfg

// Routes for the search-engine push: the IndexNow key file, and the sitemap and llms.txt
// the panel generated for a site that has none. For files sites (static, PHP), a sitemap
// or llms.txt the owner uploaded always wins over the generated one.

func seoRoutes(s Site, env Env) []any {
	x := s.Options.SEO
	if x == nil {
		return nil
	}
	var out []any
	if x.IndexNowKey != "" {
		out = append(out, obj{"match": []any{obj{"path": []string{"/" + x.IndexNowKey + ".txt"}}},
			"handle": []any{obj{"handler": "static_response", "status_code": 200, "body": x.IndexNowKey,
				"headers": obj{"Content-Type": []string{"text/plain; charset=utf-8"}}}}, "terminal": true})
	}
	serve := func(file, ctype string) {
		m := obj{"path": []string{"/" + file}}
		if s.Target.Type == "static" || s.Target.Type == "php" {
			root := env.SitesRoot + "/" + s.Primary()
			if s.Target.RootSub != "" {
				root += "/" + s.Target.RootSub
			}
			m["not"] = []any{obj{"file": obj{"root": root, "try_files": []string{"/" + file}}}}
		}
		out = append(out, obj{"match": []any{m}, "handle": []any{
			obj{"handler": "headers", "response": obj{"set": obj{"Content-Type": []string{ctype}, "Cache-Control": []string{"public, max-age=3600"}}}},
			obj{"handler": "file_server", "root": x.Dir}}, "terminal": true})
	}
	if x.Sitemap && x.Dir != "" {
		serve("sitemap.xml", "application/xml; charset=utf-8")
	}
	if x.LLMs && x.Dir != "" {
		serve("llms.txt", "text/plain; charset=utf-8")
	}
	return out
}
