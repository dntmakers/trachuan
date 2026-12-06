package adminportal

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"danny.vn/trachuan/apps/server/internal/adminform"
	"danny.vn/trachuan/apps/server/internal/store"
)

type PagesStore interface {
	Allow(context.Context, store.FrameworkAllowance) (store.InsertPortalFrameworkAllowanceRow, error)
	Revoke(context.Context, int64, string) error
	ListPage(context.Context, int64) (store.PortalListPage, error)
	RevokeTarget(context.Context, int64, int64) (store.PortalRevokeTarget, error)
	Events(context.Context, store.FrameworkEventFilter) ([]store.ReadPortalFrameworkEventsRow, error)
	HasLiveWildcard(context.Context, string) (bool, error)
}

var _ PagesStore = (*store.PortalEntitlements)(nil)

type pages struct {
	store     PagesStore
	owner     string
	allowAny  bool
	tokens    *formState
	templates *template.Template
}
type pageData struct {
	Title, Page, Token, Email, Scope, Error, InvalidField, Notice, After, Next string
	Identity                                                                   Identity
	AllowAny, RestoreWarning, Overflow, Filtered                               bool
	Rows                                                                       []store.ReadPortalFrameworkEntitlementsRow
	Entry                                                                      store.GetPortalFrameworkLiveEntryRow
	OtherScopes                                                                []store.ReadPortalFrameworkOtherScopesRow
	Events                                                                     []store.ReadPortalFrameworkEventsRow
	Filter                                                                     store.FrameworkEventFilter
	FilterDescription, OlderURL, LatestURL                                     string
	ErrorLink, ErrorLinkText                                                   string
	InvalidFilters                                                             map[string]bool
	EntryInput                                                                 string
}

func NewPages(s PagesStore, owner string, allowAny bool, clock func() time.Time, random io.Reader) (http.Handler, error) {
	if s == nil || clock == nil {
		return nil, errors.New("missing pages dependency")
	}
	canonical, err := recipient(owner, owner, true)
	if err != nil || canonical != owner {
		return nil, errors.New("invalid owner email")
	}
	if random == nil {
		random = rand.Reader
	}
	templates, err := parseTemplates()
	if err != nil {
		return nil, fmt.Errorf("parse admin templates: %w", err)
	}
	return &pages{store: s, owner: owner, allowAny: allowAny, tokens: newFormState(clock, random), templates: templates}, nil
}

func (p *pages) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	identity, ok := IdentityFromContext(r.Context())
	if !ok {
		fixedError(w, 403)
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/":
		if r.URL.RawQuery != "" {
			p.malformed(w, identity)
			return
		}
		http.Redirect(w, r, "/allowlist", http.StatusSeeOther)
	case r.Method == http.MethodGet && r.URL.Path == "/allowlist":
		p.list(w, r, identity, pageData{}, 200)
	case r.Method == http.MethodPost && r.URL.Path == "/allowlist/allow":
		p.allow(w, r, identity)
	case r.Method == http.MethodGet && r.URL.Path == "/allowlist/revoke":
		p.revokePage(w, r, identity)
	case r.Method == http.MethodPost && r.URL.Path == "/allowlist/revoke":
		p.revoke(w, r, identity)
	case r.Method == http.MethodGet && r.URL.Path == "/allowlist/history":
		p.history(w, r, identity)
	default:
		fixedError(w, 404)
	}
}
func (p *pages) binding(id Identity, route string, target int64, stage adminform.Stage) adminform.Binding {
	return adminform.Binding{Issuer: id.Issuer, Audience: id.Audience, Subject: id.Subject, Email: id.Email, Route: route, TargetID: target, Stage: stage}
}
func (p *pages) render(w http.ResponseWriter, status int, d pageData) {
	var buf bytes.Buffer
	if err := p.templates.ExecuteTemplate(&buf, "shell", d); err != nil {
		fixedError(w, 503)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}
func (p *pages) token(d *pageData, b adminform.Binding, payload formPayload) bool {
	var err error
	d.Token, err = p.tokens.issue(b, payload)
	return err == nil
}
func parseQuery(r *http.Request) (url.Values, error) { return url.ParseQuery(r.URL.RawQuery) }
func cursor(v string) (int64, error) {
	if v == "" {
		return 0, nil
	}
	return positiveID(v)
}
func (p *pages) list(w http.ResponseWriter, r *http.Request, id Identity, d pageData, status int) {
	q, err := parseQuery(r)
	if err != nil {
		p.malformed(w, id)
		return
	}
	notices := q["notice"]
	delete(q, "notice")
	if !validFields(q, "after") {
		p.malformed(w, id)
		return
	}
	after, err := cursor(q.Get("after"))
	if err != nil {
		p.badCursor(w, id, "/allowlist")
		return
	}
	result, err := p.store.ListPage(r.Context(), after)
	if errors.Is(err, store.ErrFrameworkAnchorNotFound) {
		p.badCursor(w, id, "/allowlist")
		return
	}
	if err != nil {
		fixedError(w, 503)
		return
	}
	if result.Redirect {
		v := url.Values{}
		if result.RedirectAfter > 0 {
			v.Set("after", strconv.FormatInt(result.RedirectAfter, 10))
		}
		if len(notices) == 1 && (notices[0] == "allowed" || notices[0] == "revoked") {
			v.Set("notice", notices[0])
		}
		dest := "/allowlist"
		if len(v) > 0 {
			dest += "?" + v.Encode()
		}
		http.Redirect(w, r, dest, http.StatusSeeOther)
		return
	}
	d.Title = "Danh sách cho phép"
	d.Page = "allowlist"
	d.Identity = id
	d.AllowAny = p.allowAny
	d.After = q.Get("after")
	if r.Method == http.MethodGet && d.Email == "" {
		d.Email = p.owner
	}
	d.Rows = result.Rows
	if len(d.Rows) > 50 {
		d.Rows = d.Rows[:50]
		d.Next = strconv.FormatInt(d.Rows[49].ID, 10)
	}
	d.RestoreWarning = result.LatestEvent != nil && result.LatestEvent.Reason == "restore"
	if len(notices) == 1 {
		if notices[0] == "allowed" {
			d.Notice = "Đã thêm quyền đọc vào danh sách cho phép."
		}
		if notices[0] == "revoked" {
			d.Notice = "Đã thu hồi quyền đọc đã chọn."
		}
	}
	if !p.token(&d, p.binding(id, "allow", 0, adminform.StageForm), formPayload{}) {
		fixedError(w, 503)
		return
	}
	p.render(w, status, d)
}
func (p *pages) history(w http.ResponseWriter, r *http.Request, id Identity) {
	q, err := parseQuery(r)
	if err != nil {
		p.malformed(w, id)
		return
	}
	if !validFields(q, "before", "action", "reason", "scope", "entry") {
		p.malformed(w, id)
		return
	}
	if values := q["before"]; len(values) == 1 {
		if _, cursorErr := cursor(values[0]); cursorErr != nil {
			q.Del("before")
			for key, values := range q {
				filter, filterErr := historyFilter(url.Values{key: values})
				if filterErr != nil || values[0] == "" {
					q.Del(key)
				} else if key == "entry" {
					q.Set(key, strconv.FormatInt(filter.Entry, 10))
				}
			}
			dest := "/allowlist/history"
			if len(q) > 0 {
				dest += "?" + q.Encode()
			}
			p.badCursor(w, id, dest)
			return
		}
	}
	f, err := historyFilter(q)
	d := pageData{Title: "Lịch sử thay đổi", Page: "history", Identity: id, Filter: f}
	if err != nil {
		d.Error = "Bộ lọc lịch sử không hợp lệ. Bạn hãy kiểm tra thao tác, lý do thu hồi, phạm vi và mã dòng."
		d.InvalidFilters = make(map[string]bool)
		for _, key := range []string{"action", "reason", "scope", "entry", "before"} {
			if values, exists := q[key]; exists {
				if _, fieldErr := historyFilter(url.Values{key: values}); fieldErr != nil {
					d.InvalidFilters[key] = true
				}
			}
		}
		if len(d.Filter.Scope) > 64 {
			d.Filter.Scope = d.Filter.Scope[:64]
		}
		d.EntryInput = q.Get("entry")
		if len(d.EntryInput) > 20 {
			d.EntryInput = d.EntryInput[:20]
		}
		p.render(w, 400, d)
		return
	}
	rows, err := p.store.Events(r.Context(), f)
	if err != nil {
		fixedError(w, 503)
		return
	}
	d.Events = rows
	d.Filtered = f.Action != "" || f.Reason != "" || f.Scope != "" || f.Entry != 0
	var descriptions []string
	if f.Action == "allow" {
		descriptions = append(descriptions, "Cho phép")
	}
	if f.Action == "revoke" {
		descriptions = append(descriptions, "Thu hồi")
	}
	if f.Reason == "operator" {
		descriptions = append(descriptions, "Thu hồi thủ công")
	}
	if f.Reason == "restore" {
		descriptions = append(descriptions, "Khôi phục sao lưu")
	}
	if f.Scope != "" {
		descriptions = append(descriptions, f.Scope)
	}
	if f.Entry != 0 {
		descriptions = append(descriptions, "#"+strconv.FormatInt(f.Entry, 10))
		q.Set("entry", strconv.FormatInt(f.Entry, 10))
	}
	d.FilterDescription = strings.Join(descriptions, ", ")
	for key, values := range q {
		if len(values) == 1 && values[0] == "" {
			q.Del(key)
		}
	}
	q.Del("before")
	d.LatestURL = "/allowlist/history"
	if len(q) > 0 {
		d.LatestURL += "?" + q.Encode()
	}
	if len(rows) > 50 {
		d.Events = rows[:50]
		q.Set("before", strconv.FormatInt(rows[49].ID, 10))
		d.OlderURL = "/allowlist/history?" + q.Encode()
	}
	p.render(w, 200, d)
}
func (p *pages) malformed(w http.ResponseWriter, id Identity) {
	p.render(w, 400, pageData{Title: "Yêu cầu không hợp lệ", Page: "message", Identity: id, Error: "Yêu cầu không hợp lệ. Bạn mở lại danh sách cho phép nhé.", ErrorLink: "/allowlist", ErrorLinkText: "Về danh sách cho phép"})
}
func (p *pages) badCursor(w http.ResponseWriter, id Identity, dest string) {
	p.render(w, 400, pageData{Title: "Liên kết phân trang không hợp lệ", Page: "message", Identity: id, Error: "Liên kết phân trang không hợp lệ. Bạn mở lại từ đầu danh sách nhé.", ErrorLink: dest, ErrorLinkText: "Về trang đầu"})
}
func (p *pages) stale(w http.ResponseWriter, identity Identity, id int64) {
	p.render(w, http.StatusConflict, pageData{Title: "Dữ liệu đã thay đổi trước khi thao tác hoàn tất", Page: "stale", Identity: identity, Entry: store.GetPortalFrameworkLiveEntryRow{ID: id}})
}
func tokenError(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(403)
	_, _ = io.WriteString(w, `<!doctype html><html lang="vi"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Biểu mẫu hết hạn</title><link rel="stylesheet" href="/static/admin.css"></head><body><main><p>Biểu mẫu này đã hết hạn, đã được gửi hoặc không còn hiệu lực. Mình chưa ghi thay đổi mới nào. Bạn mở lại trang để lấy biểu mẫu mới nhé.</p><a href="/allowlist">Tải lại trang</a></main></body></html>`)
}
