package adminportal

type route struct{ method, path, label string }

func routeLabel(method, path string) (string, string) {
	routes := [...]route{
		{"GET", "/", "root"},
		{"GET", "/allowlist", "allowlist"},
		{"POST", "/allowlist/allow", "allow"},
		{"GET", "/allowlist/revoke", "revoke_confirm"},
		{"POST", "/allowlist/revoke", "revoke"},
		{"GET", "/allowlist/history", "history"},
		{"GET", "/static/admin.css", "stylesheet"},
	}
	known := false
	for _, r := range routes {
		if r.path == path {
			known = true
			if r.method == method {
				return r.label, ""
			}
		}
	}
	if known {
		return "other", "method"
	}
	return "other", "not_found"
}
