package adminportal

import (
	"embed"
	"html/template"
	"time"
)

//go:embed templates/*.html static/admin.css
var assets embed.FS

func Stylesheet() []byte {
	data, _ := assets.ReadFile("static/admin.css")
	return data
}

func parseTemplates() (*template.Template, error) {
	return template.New("pages").Funcs(template.FuncMap{
		"utc":         func(t time.Time) string { return t.UTC().Format("2006-01-02 15:04 UTC") },
		"utcSeconds":  func(t time.Time) string { return t.UTC().Format("2006-01-02 15:04:05 UTC") },
		"machineTime": func(t time.Time) string { return t.UTC().Format(time.RFC3339) },
		"actionClass": func(action string, reason *string) string {
			if action == "allow" {
				return "action-allow"
			}
			if reason != nil && *reason == "restore" {
				return "action-restore"
			}
			return "action-revoke"
		},
		"actionText": func(action string, reason *string) string {
			if action == "allow" {
				return "Cho phép"
			}
			if reason != nil && *reason == "restore" {
				return "Thu hồi khi khôi phục"
			}
			return "Thu hồi"
		},
		"reasonText": func(reason *string) string {
			if reason == nil {
				return "Không áp dụng"
			}
			if *reason == "restore" {
				return "Khôi phục sao lưu"
			}
			return "Thu hồi thủ công"
		},
	}).ParseFS(assets, "templates/*.html")
}
