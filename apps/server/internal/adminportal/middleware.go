package adminportal

import (
	"bytes"
	"context"
	"io"
	"mime"
	"net/http"
)

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
		w.ResponseWriter.WriteHeader(code)
	}
}
func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (p *Portal) ServeHTTP(output http.ResponseWriter, r *http.Request) {
	w := &statusWriter{ResponseWriter: output}
	started := p.deps.Clock()
	label, forced := routeLabel(r.Method, r.URL.Path)
	defer func() {
		if p.deps.Metrics != nil {
			outcome := requestOutcome(w.status)
			if forced != "" {
				outcome = forced
			}
			labels := map[string]string{"route": label, "outcome": outcome}
			p.deps.Metrics.Observe("trachuan_admin_requests_total", labels, 1)
			p.deps.Metrics.Observe("trachuan_admin_request_duration_seconds", labels, p.deps.Clock().Sub(started).Seconds())
		}
	}()
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	if r.Host != p.config.Host {
		fixedError(w, http.StatusForbidden)
		return
	}
	if label == "stylesheet" {
		if p.deps.Stylesheet == nil {
			fixedError(w, http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write(p.deps.Stylesheet)
		return
	}
	select {
	case p.admission <- struct{}{}:
		defer func() { <-p.admission }()
	default:
		fixedError(w, http.StatusServiceUnavailable)
		return
	}
	identity, verifier := p.verify(r)
	if p.deps.Metrics != nil {
		p.deps.Metrics.Observe("trachuan_admin_verifier_total", map[string]string{"outcome": verifier}, 1)
	}
	if verifier != "accepted" {
		code := http.StatusForbidden
		if verifier == "keys_unavailable" || verifier == "unknown_kid" {
			code = http.StatusServiceUnavailable
		}
		fixedError(w, code)
		return
	}
	if len(readHolds(p.config.HoldsDir)) != 0 {
		fixedError(w, http.StatusServiceUnavailable)
		return
	}
	if forced == "not_found" {
		fixedError(w, http.StatusNotFound)
		return
	}
	if forced == "method" {
		allow := "GET"
		if r.URL.Path == "/allowlist/allow" {
			allow = "POST"
		}
		if r.URL.Path == "/allowlist/revoke" {
			allow = "GET, POST"
		}
		w.Header().Set("Allow", allow)
		fixedError(w, http.StatusMethodNotAllowed)
		return
	}
	if r.Method == http.MethodPost {
		origins := r.Header.Values("Origin")
		if len(origins) != 1 || origins[0] != "https://"+p.config.Host {
			fixedError(w, http.StatusForbidden)
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/x-www-form-urlencoded" {
			fixedError(w, http.StatusUnsupportedMediaType)
			return
		}
		if r.URL.RawQuery != "" {
			if p.deps.Pages == nil {
				fixedError(w, http.StatusServiceUnavailable)
				return
			}
			p.deps.Pages.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, identity)))
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, (64<<10)+1))
		if err != nil {
			fixedError(w, http.StatusServiceUnavailable)
			return
		}
		if len(body) > 64<<10 {
			fixedError(w, http.StatusRequestEntityTooLarge)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	if p.deps.Pages == nil {
		fixedError(w, http.StatusServiceUnavailable)
		return
	}
	p.deps.Pages.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, identity)))
}

func requestOutcome(status int) string {
	switch {
	case status == 0 || status >= 200 && status < 300:
		return "ok"
	case status >= 300 && status < 400:
		return "redirect"
	case status == 400:
		return "bad_input"
	case status == 403:
		return "denied"
	case status == 404:
		return "not_found"
	case status == 405:
		return "method"
	case status == 409:
		return "conflict"
	case status == 413:
		return "too_large"
	case status == 415:
		return "media_type"
	default:
		return "unavailable"
	}
}
