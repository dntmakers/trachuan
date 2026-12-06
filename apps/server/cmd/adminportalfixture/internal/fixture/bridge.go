package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
)

type entry struct {
	Email string `json:"email"`
	Scope string `json:"scope"`
}
type controlBackend interface {
	seed(context.Context, []entry) error
	reset(context.Context) error
	restore(context.Context) error
}
type controls struct {
	keys    *keys
	backend controlBackend
	holds   string
	reset   func(context.Context) error
	restore func(context.Context) error
	clock   *fixtureClock
}

func newControls(k *keys, b controlBackend) *controls {
	return &controls{keys: k, backend: b, clock: newFixtureClock()}
}
func decode(r *http.Request, dst any) error {
	d := json.NewDecoder(io.LimitReader(r.Body, 65537))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("invalid JSON")
	}
	return nil
}
func (c *controls) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == "/cdn-cgi/access/certs" && c.keys != nil {
		w.Header().Set("Content-Type", "application/json")
		if err := c.keys.writeJWKS(w); err != nil {
			http.Error(w, "keys unavailable", http.StatusServiceUnavailable)
		}
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "invalid request", 400)
		return
	}
	var err error
	switch r.URL.Path {
	case "/assertion":
		var body struct {
			Mode string `json:"mode"`
		}
		if decode(r, &body) != nil || c.keys == nil {
			err = errors.New("invalid assertion")
		} else {
			err = c.keys.setMode(body.Mode)
		}
	case "/keys":
		var body struct {
			Action string `json:"action"`
		}
		if decode(r, &body) != nil || c.keys == nil {
			err = errors.New("invalid keys")
			break
		}
		switch body.Action {
		case "rotate":
			err = c.keys.rotate()
		case "available":
			c.keys.setAvailability(true)
		case "unavailable":
			c.keys.setAvailability(false)
		default:
			err = errors.New("invalid action")
		}
	case "/holds":
		var body struct {
			State string `json:"state"`
		}
		if decode(r, &body) != nil || c.holds == "" {
			err = errors.New("invalid holds")
			break
		}
		path := filepath.Join(c.holds, "operator-hold")
		switch body.State {
		case "held":
			err = os.WriteFile(path, []byte("held\n"), 0600)
		case "clear":
			err = os.Remove(path)
			if errors.Is(err, os.ErrNotExist) {
				err = nil
			}
		default:
			err = errors.New("invalid state")
		}
	case "/seed":
		var body struct {
			Entries []entry `json:"entries"`
		}
		if decode(r, &body) != nil || body.Entries == nil || len(body.Entries) > 512 || c.backend == nil {
			err = errors.New("invalid entries")
		} else {
			err = c.backend.seed(r.Context(), body.Entries)
		}
	case "/clock":
		var body struct {
			AdvanceSeconds int64 `json:"advance_seconds"`
		}
		if decode(r, &body) != nil || c.clock == nil {
			err = errors.New("invalid clock")
		} else {
			err = c.clock.advance(body.AdvanceSeconds)
		}
	case "/restore":
		var body struct{}
		if decode(r, &body) != nil || c.backend == nil {
			err = errors.New("invalid restore")
		} else if c.restore != nil {
			err = c.restore(r.Context())
		} else {
			err = c.backend.restore(r.Context())
		}
	case "/reset":
		var body struct{}
		if decode(r, &body) != nil || c.backend == nil {
			err = errors.New("invalid reset")
		} else {
			if c.reset != nil {
				err = c.reset(r.Context())
			} else {
				err = c.backend.reset(r.Context())
				if err == nil && c.clock != nil {
					c.clock.reset()
				}
			}
			if err == nil && c.keys != nil {
				err = c.keys.setMode("valid")
				c.keys.setAvailability(true)
			}
			if err == nil && c.holds != "" {
				err = os.Remove(filepath.Join(c.holds, "operator-hold"))
				if errors.Is(err, os.ErrNotExist) {
					err = nil
				}
			}
		}
	default:
		err = errors.New("invalid route")
	}
	if err != nil {
		http.Error(w, "invalid request", 400)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func bridge(socket, browserOrigin string, k *keys) http.Handler {
	target := &url.URL{Scheme: "http", Host: "admin.example.com"}
	proxy := &httputil.ReverseProxy{}
	proxy.Transport = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	proxy.Rewrite = func(request *httputil.ProxyRequest) {
		request.SetURL(target)
		r := request.Out
		r.Host = target.Host
		if r.Header.Get("Origin") == browserOrigin && len(r.Header.Values("Origin")) == 1 {
			r.Header.Set("Origin", "https://"+target.Host)
		}
		r.Header.Del("Cf-Access-Jwt-Assertion")
		assertion, err := k.assertion()
		if err == nil && assertion != "" {
			r.Header.Set("Cf-Access-Jwt-Assertion", assertion)
		}
	}
	return proxy
}
