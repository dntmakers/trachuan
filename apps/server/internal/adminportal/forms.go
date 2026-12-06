package adminportal

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"danny.vn/trachuan/apps/server/internal/accountemail"
	"danny.vn/trachuan/apps/server/internal/adminform"
	"danny.vn/trachuan/apps/server/internal/store"
)

func recipient(raw, owner string, allowAny bool) (string, error) {
	if len(raw) > 254 {
		if !allowAny {
			return owner, errors.New("recipient locked")
		}
		return raw, errors.New("invalid recipient")
	}
	email, err := accountemail.Parse(raw)
	if !allowAny && (err != nil || email != owner) {
		return owner, errors.New("recipient locked")
	}
	if err != nil {
		return raw, err
	}
	return email, nil
}

func historyFilter(values url.Values) (store.FrameworkEventFilter, error) {
	var filter store.FrameworkEventFilter
	if !validFields(values, "before", "action", "reason", "scope", "entry") {
		return filter, errors.New("invalid filter fields")
	}
	filter.Action, filter.Reason, filter.Scope = values.Get("action"), values.Get("reason"), values.Get("scope")
	if filter.Action != "" && filter.Action != "allow" && filter.Action != "revoke" || filter.Reason != "" && filter.Reason != "operator" && filter.Reason != "restore" {
		return filter, errors.New("invalid filter")
	}
	if filter.Scope != "" {
		if len(filter.Scope) > 64 {
			return filter, errors.New("invalid scope")
		}
		if _, err := store.ParseFrameworkScope(filter.Scope); err != nil {
			return filter, err
		}
	}
	var err error
	if value := values.Get("before"); value != "" {
		filter.Before, err = positiveID(value)
		if err != nil {
			return filter, err
		}
	}
	if value := values.Get("entry"); value != "" {
		filter.Entry, err = positiveID(strings.TrimPrefix(value, "#"))
		if err != nil {
			return filter, err
		}
	}
	return filter, nil
}

func positiveID(value string) (int64, error) {
	if len(value) == 0 || len(value) > 19 {
		return 0, errors.New("invalid ID")
	}
	for _, c := range value {
		if c < '0' || c > '9' {
			return 0, errors.New("invalid ID")
		}
	}
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid ID")
	}
	return id, nil
}

func validFields(values url.Values, allowed ...string) bool {
	for key, items := range values {
		found := false
		for _, name := range allowed {
			if key == name {
				found = true
				break
			}
		}
		if !found || len(items) != 1 {
			return false
		}
	}
	return true
}

func postFields(r *http.Request, allowed ...string) (url.Values, error) {
	if r.URL.RawQuery != "" {
		return nil, errors.New("query on POST")
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, (64<<10)+1))
	if err != nil || len(b) > 64<<10 {
		return nil, errors.New("invalid body")
	}
	fields, err := url.ParseQuery(string(b))
	if err != nil || !validFields(fields, allowed...) {
		return nil, errors.New("invalid fields")
	}
	return fields, nil
}
func (p *pages) allow(w http.ResponseWriter, r *http.Request, id Identity) {
	fields, err := postFields(r, "email", "scope", "form_token", "confirm_all")
	if err != nil || !hasFields(fields, "email", "scope", "form_token") {
		p.malformed(w, id)
		return
	}
	token := fields.Get("form_token")
	binding := p.binding(id, "allow", 0, adminform.StageForm)
	payload, err := p.tokens.consume(token, binding)
	stage := adminform.StageForm
	if err != nil {
		binding.Stage = adminform.StageConfirm
		payload, err = p.tokens.consume(token, binding)
		stage = adminform.StageConfirm
	}
	if err != nil {
		tokenError(w)
		return
	}
	email := fields.Get("email")
	scope := fields.Get("scope")
	confirmation := fields.Get("confirm_all")
	_, confirmationPresent := fields["confirm_all"]
	if stage == adminform.StageConfirm && (email != payload.email || scope != payload.scope) {
		tokenError(w)
		return
	}
	d := pageData{Email: email, Scope: scope}
	if len(d.Email) > 254 {
		d.Email = d.Email[:254]
	}
	if len(d.Scope) > 64 {
		d.Scope = d.Scope[:64]
	}
	if !p.allowAny {
		d.Email = p.owner
	}
	if (stage == adminform.StageForm && confirmationPresent) || (stage == adminform.StageConfirm && confirmation != "yes") {
		d.Error = "Biểu mẫu xác nhận không hợp lệ. Bạn mở lại danh sách cho phép nhé."
		d.ErrorLink = "/allowlist"
		p.list(w, r, id, d, 400)
		return
	}
	canonical, err := recipient(email, p.owner, p.allowAny)
	d.Email = canonical
	if len(d.Email) > 254 {
		d.Email = d.Email[:254]
	}
	if err != nil {
		d.InvalidField = "email"
		if !p.allowAny {
			d.Error = "Trong khi chờ rà soát điều khoản bản quyền, chỉ email quản trị được cấu hình mới được thêm. Mình đã đặt lại trường email về địa chỉ đó."
		} else {
			d.Error = "Địa chỉ email không hợp lệ. Bạn kiểm tra lại định dạng email."
		}
		p.list(w, r, id, d, 400)
		return
	}
	if len(scope) > 64 {
		err = errors.New("scope too long")
	} else {
		_, err = store.ParseFrameworkScope(scope)
	}
	if err != nil {
		d.InvalidField = "scope"
		d.Error = "Mã khung chỉ gồm chữ thường a-z, chữ số 0-9 và dấu gạch ngang đơn ở giữa, hoặc ký tự *."
		p.list(w, r, id, d, 400)
		return
	}
	if stage == adminform.StageForm && scope == "*" {
		exists, lookupErr := p.store.HasLiveWildcard(r.Context(), canonical)
		if lookupErr != nil {
			fixedError(w, 503)
			return
		}
		if exists {
			d.Error = "Email này đã có quyền đọc cho phạm vi đó trong danh sách đang mở."
			p.list(w, r, id, d, 409)
			return
		}
		d.Title = "Xác nhận cho phép tất cả khung kiểm soát"
		d.Page = "confirm"
		d.Identity = id
		if !p.token(&d, p.binding(id, "allow", 0, adminform.StageConfirm), formPayload{email: canonical, scope: scope}) {
			fixedError(w, 503)
			return
		}
		p.render(w, 200, d)
		return
	}
	if stage == adminform.StageConfirm && scope != "*" {
		p.malformed(w, id)
		return
	}
	_, err = p.store.Allow(r.Context(), store.FrameworkAllowance{Email: canonical, Scope: scope, By: id.Actor})
	if errors.Is(err, store.ErrFrameworkAlreadyAllowed) {
		d.Error = "Email này đã có quyền đọc cho phạm vi đó trong danh sách đang mở."
		p.list(w, r, id, d, 409)
		return
	}
	if err != nil {
		fixedError(w, 503)
		return
	}
	http.Redirect(w, r, "/allowlist?notice=allowed", http.StatusSeeOther)
}
func (p *pages) revokePage(w http.ResponseWriter, r *http.Request, id Identity) {
	q, err := parseQuery(r)
	if err != nil || !validFields(q, "id", "after") {
		p.malformed(w, id)
		return
	}
	if !hasFields(q, "id") {
		p.malformed(w, id)
		return
	}
	target, err := positiveID(q.Get("id"))
	if err != nil {
		p.malformed(w, id)
		return
	}
	after, err := cursor(q.Get("after"))
	if err != nil {
		p.badCursor(w, id, "/allowlist")
		return
	}
	result, err := p.store.RevokeTarget(r.Context(), target, after)
	if errors.Is(err, store.ErrFrameworkAnchorNotFound) {
		p.badCursor(w, id, "/allowlist")
		return
	}
	if errors.Is(err, store.ErrFrameworkStale) {
		p.stale(w, id, target)
		return
	}
	if err != nil {
		fixedError(w, 503)
		return
	}
	d := pageData{Title: "Xác nhận thu hồi quyền đọc", Page: "revoke", Identity: id, Entry: result.Entry, OtherScopes: result.OtherScopes, After: q.Get("after")}
	if len(d.OtherScopes) > 50 {
		d.OtherScopes = d.OtherScopes[:50]
		d.Overflow = true
	}
	if !p.token(&d, p.binding(id, "revoke", target, adminform.StageForm), formPayload{after: d.After}) {
		fixedError(w, 503)
		return
	}
	p.render(w, 200, d)
}
func (p *pages) revoke(w http.ResponseWriter, r *http.Request, id Identity) {
	fields, err := postFields(r, "id", "after", "form_token")
	if err != nil {
		p.malformed(w, id)
		return
	}
	if !hasFields(fields, "id", "form_token") {
		p.malformed(w, id)
		return
	}
	target, err := positiveID(fields.Get("id"))
	if err != nil {
		p.malformed(w, id)
		return
	}
	if _, err = cursor(fields.Get("after")); err != nil {
		p.badCursor(w, id, "/allowlist")
		return
	}
	payload, err := p.tokens.consume(fields.Get("form_token"), p.binding(id, "revoke", target, adminform.StageForm))
	if err != nil || payload.after != fields.Get("after") {
		tokenError(w)
		return
	}
	err = p.store.Revoke(r.Context(), target, id.Actor)
	if errors.Is(err, store.ErrFrameworkStale) {
		p.stale(w, id, target)
		return
	}
	if err != nil {
		fixedError(w, 503)
		return
	}
	q := url.Values{"notice": {"revoked"}}
	if payload.after != "" {
		q.Set("after", payload.after)
	}
	http.Redirect(w, r, "/allowlist?"+q.Encode(), http.StatusSeeOther)
}

func hasFields(values url.Values, names ...string) bool {
	for _, name := range names {
		if _, ok := values[name]; !ok {
			return false
		}
	}
	return true
}
