package adminportal

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/server/internal/store"
)

func postTestRequest(h http.Handler, method, path string, values url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(values.Encode()))
	r = r.WithContext(context.WithValue(r.Context(), identityKey{}, Identity{Email: "owner@example.com", Subject: "owner", Actor: "access:test/owner", Expires: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func postTestToken(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	m := regexp.MustCompile(`name="form_token" value="([^"]+)"`).FindStringSubmatch(w.Body.String())
	if len(m) != 2 {
		t.Fatalf("missing token: %d %s", w.Code, w.Body.String())
	}
	return m[1]
}

func postTestPages(t *testing.T) (*fakePagesStore, http.Handler) {
	t.Helper()
	s := &fakePagesStore{target: store.PortalRevokeTarget{Entry: store.GetPortalFrameworkLiveEntryRow{ID: 7, Email: "recipient@example.com", Scope: "pci-dss"}}}
	h, err := NewPages(s, "owner@example.com", true, time.Now, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return s, h
}

func TestPostConfirmationPayloadTampering(t *testing.T) {
	for _, field := range []string{"email", "scope", "id"} {
		t.Run(field, func(t *testing.T) {
			s, h := postTestPages(t)
			var path string
			var values url.Values
			if field == "id" {
				path = "/allowlist/revoke"
				token := postTestToken(t, postTestRequest(h, "GET", path+"?id=7", nil))
				values = url.Values{"id": {"8"}, "form_token": {token}}
			} else {
				path = "/allowlist/allow"
				token := postTestToken(t, postTestRequest(h, "GET", "/allowlist", nil))
				values = url.Values{"email": {"recipient@example.com"}, "scope": {"*"}, "form_token": {token}}
				confirmation := postTestRequest(h, "POST", path, values)
				if confirmation.Code != 200 || s.writes != 0 {
					t.Fatalf("confirmation = %d, writes %d", confirmation.Code, s.writes)
				}
				values.Set("form_token", postTestToken(t, confirmation))
				values.Set("confirm_all", "yes")
				if field == "email" {
					values.Set("email", "other@example.com")
				} else {
					values.Set("scope", "pci-dss")
				}
			}
			w := postTestRequest(h, "POST", path, values)
			if w.Code != 403 || s.writes != 0 {
				t.Fatalf("tampered %s = %d, writes %d: %s", field, w.Code, s.writes, w.Body.String())
			}
		})
	}
}

func TestPostRejectsMalformedFields(t *testing.T) {
	for _, route := range []string{"allow", "revoke"} {
		for _, defect := range []string{"unknown", "repeated", "missing"} {
			t.Run(route+"/"+defect, func(t *testing.T) {
				s, h := postTestPages(t)
				path := "/allowlist/" + route
				var values url.Values
				if route == "allow" {
					token := postTestToken(t, postTestRequest(h, "GET", "/allowlist", nil))
					values = url.Values{"email": {"recipient@example.com"}, "scope": {"pci-dss"}, "form_token": {token}}
				} else {
					token := postTestToken(t, postTestRequest(h, "GET", path+"?id=7", nil))
					values = url.Values{"id": {"7"}, "form_token": {token}}
				}
				key := "id"
				if route == "allow" {
					key = "email"
				}
				switch defect {
				case "unknown":
					values.Set("extra", "x")
				case "repeated":
					values.Add(key, values.Get(key))
				case "missing":
					values.Del("form_token")
				}
				w := postTestRequest(h, "POST", path, values)
				body := w.Body.String()
				if w.Code != 400 || !strings.Contains(body, "Tra Chuẩn") || strings.Contains(body, `name="form_token"`) || s.writes != 0 {
					t.Fatalf("malformed = %d, writes %d: %s", w.Code, s.writes, body)
				}
			})
		}
	}
}

func TestPostWritesExactArguments(t *testing.T) {
	t.Run("allow", func(t *testing.T) {
		s, h := postTestPages(t)
		token := postTestToken(t, postTestRequest(h, "GET", "/allowlist", nil))
		w := postTestRequest(h, "POST", "/allowlist/allow", url.Values{"email": {"recipient@example.com"}, "scope": {"pci-dss"}, "form_token": {token}})
		want := store.FrameworkAllowance{Email: "recipient@example.com", Scope: "pci-dss", By: "access:test/owner"}
		if w.Code != 303 || s.writes != 1 || s.allowance != want {
			t.Fatalf("allow = %d, writes %d, args %+v", w.Code, s.writes, s.allowance)
		}
	})
	t.Run("revoke", func(t *testing.T) {
		s, h := postTestPages(t)
		token := postTestToken(t, postTestRequest(h, "GET", "/allowlist/revoke?id=7", nil))
		w := postTestRequest(h, "POST", "/allowlist/revoke", url.Values{"id": {"7"}, "form_token": {token}})
		if w.Code != 303 || s.writes != 1 || s.revokeID != 7 || s.revokeActor != "access:test/owner" {
			t.Fatalf("revoke = %d, writes %d, id %d actor %q", w.Code, s.writes, s.revokeID, s.revokeActor)
		}
	})
}
