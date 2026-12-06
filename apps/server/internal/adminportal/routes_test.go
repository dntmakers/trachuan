package adminportal

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/server/internal/store"
)

type fakePagesStore struct {
	page        store.PortalListPage
	target      store.PortalRevokeTarget
	wildcard    bool
	err         error
	writes      int
	allowance   store.FrameworkAllowance
	revokeID    int64
	revokeActor string
}

func (s *fakePagesStore) Allow(_ context.Context, allowance store.FrameworkAllowance) (store.InsertPortalFrameworkAllowanceRow, error) {
	s.writes++
	s.allowance = allowance
	return store.InsertPortalFrameworkAllowanceRow{}, s.err
}
func (s *fakePagesStore) Revoke(_ context.Context, id int64, actor string) error {
	s.writes++
	s.revokeID, s.revokeActor = id, actor
	return s.err
}
func (s *fakePagesStore) ListPage(context.Context, int64) (store.PortalListPage, error) {
	return s.page, s.err
}
func (s *fakePagesStore) RevokeTarget(context.Context, int64, int64) (store.PortalRevokeTarget, error) {
	return s.target, s.err
}
func (s *fakePagesStore) Events(context.Context, store.FrameworkEventFilter) ([]store.ReadPortalFrameworkEventsRow, error) {
	return nil, s.err
}
func (s *fakePagesStore) HasLiveWildcard(context.Context, string) (bool, error) {
	return s.wildcard, s.err
}
func pageRequest(t *testing.T, s *fakePagesStore, target string) *httptest.ResponseRecorder {
	t.Helper()
	pages, err := NewPages(s, "owner@example.com", false, time.Now, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, target, nil)
	r = r.WithContext(context.WithValue(r.Context(), identityKey{}, Identity{Email: "owner@example.com", Subject: "owner", Expires: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}))
	w := httptest.NewRecorder()
	pages.ServeHTTP(w, r)
	return w
}
func TestPagesListOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		store  fakePagesStore
		path   string
		status int
		text   string
	}{
		{"empty", fakePagesStore{}, "/allowlist", 200, "Chưa có email nào"},
		{"empty history", fakePagesStore{}, "/allowlist/history", 200, "Chưa có bản ghi lịch sử nào"},
		{"bad history cursor", fakePagesStore{}, "/allowlist/history?before=-1", 400, "Liên kết phân trang không hợp lệ."},
		{"invalid history", fakePagesStore{}, "/allowlist/history?scope=INVALID", 400, "Bộ lọc lịch sử không hợp lệ"},
		{"later page", fakePagesStore{page: store.PortalListPage{Redirect: true, RedirectAfter: 12}}, "/allowlist?after=99", 303, ""},
		{"store failure", fakePagesStore{err: errors.New("database")}, "/allowlist", 503, "Trang quản trị đang gián đoạn"},
		{"stale", fakePagesStore{err: store.ErrFrameworkStale}, "/allowlist/revoke?id=3", 409, "Dữ liệu đã thay đổi"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := pageRequest(t, &tc.store, tc.path)
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.text) {
				t.Fatalf("got %d %s", w.Code, w.Body.String())
			}
			if tc.name == "stale" && (!strings.Contains(w.Body.String(), "Tra Chuẩn") || !strings.Contains(w.Body.String(), "Dòng #3 không còn trong danh sách đang mở. Quyền này có thể đã được thu hồi ở một tab khác, bằng lệnh trên máy chủ, hoặc khi khôi phục bản sao lưu. Mình chưa ghi thêm thay đổi nào.")) {
				t.Fatal("stale page missing authenticated shell or copy")
			}
			if tc.name == "later page" && w.Header().Get("Location") != "/allowlist?after=12" {
				t.Fatal(w.Header().Get("Location"))
			}
		})
	}
}

func TestWildcardRequiresConfirmationAndRejectsReplay(t *testing.T) {
	s := &fakePagesStore{}
	h, err := NewPages(s, "owner@example.com", false, time.Now, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path string, values url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(values.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r = r.WithContext(context.WithValue(r.Context(), identityKey{}, Identity{Email: "owner@example.com", Subject: "owner", Actor: "access:test/owner", Expires: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	extract := func(w *httptest.ResponseRecorder) string {
		t.Helper()
		match := regexp.MustCompile(`name="form_token" value="([^"]+)"`).FindStringSubmatch(w.Body.String())
		if len(match) != 2 {
			t.Fatalf("missing token: %s", w.Body.String())
		}
		return match[1]
	}
	bypass := extract(request("GET", "/allowlist", nil))
	bad := request("POST", "/allowlist/allow", url.Values{"email": {"owner@example.com"}, "scope": {"*"}, "form_token": {bypass}, "confirm_all": {"yes"}})
	if !strings.Contains(bad.Body.String(), `href="/allowlist">Về danh sách cho phép</a>`) {
		t.Error("invalid confirmation stage missing allowlist link")
	}
	if bad.Code != 400 || s.writes != 0 {
		t.Fatalf("bypass = %d, writes %d", bad.Code, s.writes)
	}
	first := extract(request("GET", "/allowlist", nil))
	values := url.Values{"email": {"owner@example.com"}, "scope": {"*"}, "form_token": {first}}
	confirm := request("POST", "/allowlist/allow", values)
	if confirm.Code != 200 || s.writes != 0 {
		t.Fatalf("initial = %d, writes %d", confirm.Code, s.writes)
	}
	values.Set("form_token", extract(confirm))
	values.Set("confirm_all", "yes")
	result := request("POST", "/allowlist/allow", values)
	if result.Code != 303 || s.writes != 1 {
		t.Fatalf("confirm = %d, writes %d", result.Code, s.writes)
	}
	replay := request("POST", "/allowlist/allow", values)
	if replay.Code != 403 || s.writes != 1 {
		t.Fatalf("replay = %d, writes %d", replay.Code, s.writes)
	}
}
func TestWildcardDuplicateAndOverlapOverflow(t *testing.T) {
	s := &fakePagesStore{target: store.PortalRevokeTarget{Entry: store.GetPortalFrameworkLiveEntryRow{ID: 7, Email: "owner@example.com", Scope: "*"}}}
	for i := 0; i < 51; i++ {
		s.target.OtherScopes = append(s.target.OtherScopes, store.ReadPortalFrameworkOtherScopesRow{Scope: "example"})
	}
	w := pageRequest(t, s, "/allowlist/revoke?id=7")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Còn phạm vi khác đang mở.") || strings.Count(w.Body.String(), "example, ") != 49 {
		t.Fatalf("overlap = %d %s", w.Code, w.Body.String())
	}
	s.wildcard = true
	h, err := NewPages(s, "owner@example.com", false, time.Now, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := Identity{Email: "owner@example.com", Subject: "owner", Expires: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
	get := httptest.NewRequest("GET", "/allowlist", nil)
	get = get.WithContext(context.WithValue(get.Context(), identityKey{}, id))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, get)
	match := regexp.MustCompile(`name="form_token" value="([^"]+)"`).FindStringSubmatch(w.Body.String())
	if len(match) != 2 {
		t.Fatal("missing token")
	}
	values := url.Values{"email": {"owner@example.com"}, "scope": {"*"}, "form_token": {match[1]}}
	post := httptest.NewRequest("POST", "/allowlist/allow", strings.NewReader(values.Encode()))
	post = post.WithContext(context.WithValue(post.Context(), identityKey{}, id))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, post)
	if w.Code != 409 || s.writes != 0 || !strings.Contains(w.Body.String(), "Tra Chuẩn") || !strings.Contains(w.Body.String(), "Email này đã có quyền đọc cho phạm vi đó trong danh sách đang mở.") {
		t.Fatalf("duplicate = %d, writes %d: %s", w.Code, s.writes, w.Body.String())
	}
}

func TestRevokeTamperedAnchorAndStaleWrite(t *testing.T) {
	s := &fakePagesStore{target: store.PortalRevokeTarget{Entry: store.GetPortalFrameworkLiveEntryRow{ID: 7, Email: "owner@example.com", Scope: "pci-dss"}}}
	h, err := NewPages(s, "owner@example.com", false, time.Now, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	identity := Identity{Email: "owner@example.com", Subject: "owner", Actor: "access:test/owner", Expires: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
	request := func(method, path string, values url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(values.Encode()))
		r = r.WithContext(context.WithValue(r.Context(), identityKey{}, identity))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	getToken := func() string {
		w := request("GET", "/allowlist/revoke?id=7&after=3", nil)
		m := regexp.MustCompile(`name="form_token" value="([^"]+)"`).FindStringSubmatch(w.Body.String())
		if len(m) != 2 {
			t.Fatalf("missing token: %d %s", w.Code, w.Body.String())
		}
		return m[1]
	}
	values := url.Values{"id": {"7"}, "after": {"4"}, "form_token": {getToken()}}
	w := request("POST", "/allowlist/revoke", values)
	if w.Code != 403 || s.writes != 0 {
		t.Fatalf("tamper = %d writes=%d", w.Code, s.writes)
	}
	values.Set("after", "3")
	values.Set("form_token", getToken())
	s.err = store.ErrFrameworkStale
	w = request("POST", "/allowlist/revoke", values)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "Dữ liệu đã thay đổi") {
		t.Fatalf("stale = %d %s", w.Code, w.Body.String())
	}
}
func TestStoreErrorsNeverRenderEmptySuccess(t *testing.T) {
	for _, path := range []string{"/allowlist", "/allowlist/revoke?id=1", "/allowlist/history"} {
		t.Run(path, func(t *testing.T) {
			w := pageRequest(t, &fakePagesStore{err: errors.New("unavailable")}, path)
			if w.Code != 503 || strings.Contains(w.Body.String(), "Chưa có") {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestAllowAnyPreservesEmptyEmailAfterValidation(t *testing.T) {
	s := &fakePagesStore{}
	h, err := NewPages(s, "owner@example.com", true, time.Now, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	identity := Identity{Email: "owner@example.com", Subject: "owner", Expires: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
	request := func(method, path string, values url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(values.Encode()))
		r = r.WithContext(context.WithValue(r.Context(), identityKey{}, identity))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	get := request("GET", "/allowlist", nil)
	if !strings.Contains(get.Body.String(), `name="email" type="email" maxlength="254" autocomplete="off" spellcheck="false" required value="owner@example.com"`) {
		t.Fatal("fresh form missing owner default")
	}
	match := regexp.MustCompile(`name="form_token" value="([^"]+)"`).FindStringSubmatch(get.Body.String())
	if len(match) != 2 {
		t.Fatal("missing token")
	}
	post := request("POST", "/allowlist/allow", url.Values{"email": {""}, "scope": {"pci-dss"}, "form_token": {match[1]}})
	if post.Code != 400 || !strings.Contains(post.Body.String(), `required value=""`) || !strings.Contains(post.Body.String(), "Địa chỉ email không hợp lệ.") {
		t.Fatalf("empty email = %d %s", post.Code, post.Body.String())
	}
}
