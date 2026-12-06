package adminportal

import (
	"fmt"
	"net/http"
)

func fixedError(w http.ResponseWriter, code int) {
	message := "Trang quản trị đang gián đoạn. Bạn thử tải lại sau ít giây nhé."
	switch code {
	case http.StatusForbidden:
		message = "Phiên đăng nhập quản trị đã hết hạn hoặc không hợp lệ. Bạn đăng nhập lại để tiếp tục nhé."
	case http.StatusNotFound:
		message = "Không tìm thấy trang quản trị này."
	case http.StatusMethodNotAllowed:
		message = "Trang này không hỗ trợ cách gửi yêu cầu vừa dùng."
	case http.StatusRequestEntityTooLarge:
		message = "Biểu mẫu gửi lên quá lớn. Bạn hãy mở lại trang và thử lại."
	case http.StatusUnsupportedMediaType:
		message = "Biểu mẫu được gửi sai định dạng. Bạn hãy mở lại trang rồi gửi lại."
	}
	link := "Về danh sách cho phép"
	if code == http.StatusRequestEntityTooLarge || code == http.StatusUnsupportedMediaType {
		link = "Mở lại danh sách cho phép"
	}
	if code == http.StatusForbidden {
		link = "Đăng nhập lại"
	}
	if code == http.StatusServiceUnavailable {
		link = "Thử lại"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="vi"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Trang quản trị</title><link rel="stylesheet" href="/static/admin.css"></head><body><main><p>%s</p><a href="/allowlist">%s</a></main></body></html>`, message, link)
}
