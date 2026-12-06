package adminportal

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"danny.vn/trachuan/apps/server/internal/store"
)

func TestTemplatesEscapeOperatorIdentity(t *testing.T) {
	var output bytes.Buffer
	templates, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	err = templates.ExecuteTemplate(&output, "shell", map[string]any{"Title": "Danh sách cho phép", "Identity": Identity{Email: "<script>alert(1)</script>"}, "Page": "allowlist", "Rows": []string{}, "InvalidField": ""})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "<script>") || !strings.Contains(output.String(), "&lt;script&gt;") {
		t.Fatalf("unsafe HTML: %s", output.String())
	}
}

func TestConfirmationEscapesRecipient(t *testing.T) {
	templates, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	err = templates.ExecuteTemplate(&output, "confirm", map[string]any{"Page": "confirm", "Email": "<b>person@example.com</b>", "Token": "token"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "<b>person") || !strings.Contains(output.String(), "&lt;b&gt;person") {
		t.Fatalf("unsafe HTML: %s", output.String())
	}
}

func TestPageAccessibilityAndErrors(t *testing.T) {
	for _, tc := range []struct{ path, want string }{
		{"/allowlist?after=-1", `href="/allowlist">Về trang đầu</a>`},
		{"/allowlist?after=-1", `Liên kết phân trang không hợp lệ. Bạn mở lại từ đầu danh sách nhé.`},
		{"/allowlist?unknown=1", `Yêu cầu không hợp lệ. Bạn mở lại danh sách cho phép nhé.`},
		{"/allowlist/history?scope=BAD&entry=no", `Nhập mã dòng là số nguyên dương, ví dụ #42.`},
		{"/allowlist/history?scope=BAD&entry=no", `Nhập mã phạm vi hợp lệ hoặc *.`},
		{"/allowlist/history?before=-1&action=allow", `href="/allowlist/history?action=allow">Về trang đầu</a>`},
		{"/allowlist?unknown=1", `href="/allowlist">Về danh sách cho phép</a>`},
		{"/allowlist?unknown=1", `<h1>Yêu cầu không hợp lệ</h1>`},
		{"/allowlist?after=-1", `<h1>Liên kết phân trang không hợp lệ</h1>`},
		{"/allowlist/history?before=-1&entry=%230042&action=allow&reason=", `href="/allowlist/history?action=allow&amp;entry=42">Về trang đầu</a>`},
		{"/allowlist/history", `id="entry-help"`},
	} {
		w := pageRequest(t, &fakePagesStore{}, tc.path)
		if !strings.Contains(w.Body.String(), tc.want) {
			t.Errorf("%s missing %q: %s", tc.path, tc.want, w.Body.String())
		}
	}
	row := store.ReadPortalFrameworkEntitlementsRow{ID: 42}
	rowPage := pageRequest(t, &fakePagesStore{page: store.PortalListPage{Rows: []store.ReadPortalFrameworkEntitlementsRow{row}}}, "/allowlist")
	if !strings.Contains(rowPage.Body.String(), `aria-hidden="true">Mã dòng: </span><a class="row-id"`) {
		t.Error("missing mobile row ID label")
	}
	w := pageRequest(t, &fakePagesStore{}, "/allowlist")
	if strings.Contains(w.Body.String(), `aria-label="Phân trang"`) {
		t.Error("empty pagination rendered")
	}
	var output bytes.Buffer
	templates, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	if err := templates.ExecuteTemplate(&output, "confirm", pageData{Page: "confirm"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`class="scope-all"`, `class="warning warning-panel"`, `for="confirm-all"`, `id="confirm-all"`} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("confirmation missing %s", want)
		}
	}
}

func TestPortalPostQueryMalformed(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1900000000, 0)
	pages, err := NewPages(&fakePagesStore{}, "owner@example.com", false, func() time.Time { return now }, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p, err := New(Config{Host: "admin.example.com", TeamDomain: "example.cloudflareaccess.com", Audience: "aud", OwnerEmail: "owner@example.com", HoldsDir: t.TempDir()}, Dependencies{Keys: testKeys{&key.PublicKey}, Clock: func() time.Time { return now }, Pages: pages})
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "test"))
	if err != nil {
		t.Fatal(err)
	}
	token, err := jwt.Signed(signer).Claims(map[string]any{"iss": "https://example.cloudflareaccess.com", "aud": []string{"aud"}, "sub": "subject", "email": "owner@example.com", "type": "app", "iat": now.Unix(), "exp": now.Add(time.Minute).Unix()}).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "https://admin.example.com/allowlist/allow?email=bad", strings.NewReader(""))
	r.Header.Set("Cf-Access-Jwt-Assertion", token)
	r.Header.Set("Origin", "https://admin.example.com")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	p.ServeHTTP(w, r)
	for _, want := range []string{"<h1>Yêu cầu không hợp lệ</h1>", "Yêu cầu không hợp lệ. Bạn mở lại danh sách cho phép nhé.", `href="/allowlist">Về danh sách cho phép</a>`} {
		if w.Code != 400 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("status %d missing %q: %s", w.Code, want, w.Body.String())
		}
	}
	if strings.Contains(w.Body.String(), "form_token") {
		t.Error("malformed page contains a form token")
	}
}

func TestFixedErrorPages(t *testing.T) {
	for _, tc := range []struct {
		code    int
		message string
	}{
		{413, "Biểu mẫu gửi lên quá lớn. Bạn hãy mở lại trang và thử lại."},
		{415, "Biểu mẫu được gửi sai định dạng. Bạn hãy mở lại trang rồi gửi lại."},
	} {
		w := httptest.NewRecorder()
		fixedError(w, tc.code)
		for _, want := range []string{tc.message, `href="/allowlist">Mở lại danh sách cho phép</a>`, `lang="vi"`, `charset="utf-8"`, `name="viewport"`} {
			if !strings.Contains(w.Body.String(), want) {
				t.Errorf("%d missing %q", tc.code, want)
			}
		}
	}
	w := httptest.NewRecorder()
	tokenError(w)
	if !strings.Contains(w.Body.String(), `name="viewport"`) {
		t.Error("token page missing viewport")
	}
}

func TestStylesheetReturnsIndependentBytes(t *testing.T) {
	first := Stylesheet()
	if len(first) == 0 {
		t.Fatal("empty stylesheet")
	}
	first[0] ^= 1
	if bytes.Equal(first, Stylesheet()) {
		t.Fatal("caller mutated embedded stylesheet")
	}
}
