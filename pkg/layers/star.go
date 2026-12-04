package layers

import "encoding/json"

// absorbStar folds a layer's `*` block into every real site block in the adapted
// JSON config and removes the catch-all server, so the output never carries a
// `*` block of its own. On a clash the `*` block wins: a header key it sets
// overrides the site's, and any other directive of the same kind replaces the
// site's. It runs after the native caddyfile adapter has resolved every import,
// so a site pulled in through a top-level sigil reference is present and receives
// the `*` directives too, which a text-level merge could never reach.
func absorbStar(cfg []byte) ([]byte, error) {
	var root map[string]any
	if err := json.Unmarshal(cfg, &root); err != nil {
		// not JSON we recognize; leave it exactly as it was
		return cfg, nil
	}
	servers := httpServers(root)
	if len(servers) == 0 {
		return cfg, nil
	}

	star := collectStarHandlers(servers)
	if len(star) == 0 {
		return cfg, nil
	}

	for name, raw := range servers {
		server, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		routes, _ := server["routes"].([]any)
		kept := make([]any, 0, len(routes))
		for _, raw := range routes {
			route, ok := raw.(map[string]any)
			if !ok {
				kept = append(kept, raw)
				continue
			}
			if isStarRoute(route) {
				// the catch-all route is absorbed, not kept
				continue
			}
			route["handle"] = mergeHandlers(routeHandles(route), star)
			kept = append(kept, route)
		}
		if len(kept) == 0 {
			delete(servers, name)
			continue
		}
		server["routes"] = kept
	}

	out, err := json.Marshal(root)
	if err != nil {
		return cfg, nil
	}
	return out, nil
}

// httpServers returns the apps.http.servers map, or nil when the config has none.
func httpServers(root map[string]any) map[string]any {
	apps, _ := root["apps"].(map[string]any)
	http, _ := apps["http"].(map[string]any)
	servers, _ := http["servers"].(map[string]any)
	return servers
}

// collectStarHandlers flattens the handlers every `*` route contributes. A `*`
// block is adapted into a terminal route whose handler is a subroute, so the
// effective handlers are the inner routes' handlers.
func collectStarHandlers(servers map[string]any) []any {
	var handlers []any
	for _, raw := range servers {
		server, _ := raw.(map[string]any)
		routes, _ := server["routes"].([]any)
		for _, raw := range routes {
			route, _ := raw.(map[string]any)
			if isStarRoute(route) {
				handlers = append(handlers, effectiveHandlers(route)...)
			}
		}
	}
	return handlers
}

// isStarRoute reports whether the route carries a host matcher of "*".
func isStarRoute(route map[string]any) bool {
	matches, _ := route["match"].([]any)
	for _, raw := range matches {
		match, _ := raw.(map[string]any)
		hosts, _ := match["host"].([]any)
		for _, raw := range hosts {
			if host, _ := raw.(string); host == "*" {
				return true
			}
		}
	}
	return false
}

// effectiveHandlers returns the handlers a route applies. A subroute contributes
// the handlers of its inner routes; any other route contributes its own handlers.
func effectiveHandlers(route map[string]any) []any {
	var out []any
	for _, raw := range routeHandles(route) {
		handler, _ := raw.(map[string]any)
		if sub, ok := handler["routes"].([]any); ok && handler["handler"] == "subroute" {
			for _, raw := range sub {
				inner, _ := raw.(map[string]any)
				out = append(out, routeHandles(inner)...)
			}
			continue
		}
		out = append(out, raw)
	}
	return out
}

// routeHandles returns the handle list of a route.
func routeHandles(route map[string]any) []any {
	handles, _ := route["handle"].([]any)
	return handles
}

// mergeHandlers overlays the star handlers onto the site handlers, the star
// winning every clash, and returns the merged handle list. A star handler the
// site lacks is prepended, so it runs before a terminal handler such as
// file_server; a same-kind handler is a clash and the star wins it in place.
func mergeHandlers(site, star []any) []any {
	out := make([]any, len(site))
	copy(out, site)
	var prepend []any
	for _, raw := range star {
		starHandler, _ := raw.(map[string]any)
		kind, _ := starHandler["handler"].(string)
		idx := indexOfKind(out, kind)
		if idx < 0 {
			prepend = append(prepend, raw)
			continue
		}
		if kind == "headers" {
			siteHandler, _ := out[idx].(map[string]any)
			out[idx] = mergeHeaders(siteHandler, starHandler)
		} else {
			out[idx] = raw
		}
	}
	if len(prepend) == 0 {
		return out
	}
	return append(prepend, out...)
}

// indexOfKind returns the position of the first handler of the given kind, or -1.
func indexOfKind(handlers []any, kind string) int {
	for i, raw := range handlers {
		handler, _ := raw.(map[string]any)
		if handler["handler"] == kind {
			return i
		}
	}
	return -1
}

// mergeHeaders combines two headers handlers, the star's values winning per
// header key while the site's other keys and options are preserved.
func mergeHeaders(site, star map[string]any) map[string]any {
	response, _ := site["response"].(map[string]any)
	if response == nil {
		response = map[string]any{}
	}
	set, _ := response["set"].(map[string]any)
	if set == nil {
		set = map[string]any{}
	}
	if starResponse, ok := star["response"].(map[string]any); ok {
		if starSet, ok := starResponse["set"].(map[string]any); ok {
			for key, value := range starSet {
				set[key] = value
			}
		}
		for key, value := range starResponse {
			if key == "set" {
				continue
			}
			response[key] = value
		}
	}
	response["set"] = set

	// start from the star handler so its own fields (an "insistent" flag, a
	// request block, anything a plugin adds) survive; the star wins the clash
	merged := make(map[string]any, len(star)+1)
	for key, value := range star {
		if key == "response" {
			continue
		}
		merged[key] = value
	}
	merged["response"] = response
	// keep the site's extra fields the star does not set
	for key, value := range site {
		if key == "handler" || key == "response" {
			continue
		}
		if _, exists := merged[key]; !exists {
			merged[key] = value
		}
	}
	return merged
}
