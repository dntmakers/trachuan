# Admin portal: visual rules

The [interface](admin-portal-ui.md) owns routes and interactions. This note owns
the shared shell, stylesheet and exact element token pairs.

## Shell

Header starts with “Bỏ qua đến nội dung”. Inline seal, “Tra Chuẩn” and quiet
“Quản trị” pill link to `/allowlist`, never the public site. Navigation is “Danh
sách cho phép” and “Lịch sử thay đổi”, with `aria-current="page"` on the active
page. Show verified operator email in monospace and “Đăng xuất” linking to
`/cdn-cgi/access/logout`, handled by Access before the origin. Logout affects
the user's other Access applications; verify in deployed acceptance.
[Access logout](https://developers.cloudflare.com/cloudflare-one/access-controls/access-settings/session-management/#log-out-as-an-end-user)

Footer: “Múi giờ hiển thị: UTC · Phiên đăng nhập tối đa 15 phút.” Show verified
expiry as “Phiên đăng nhập hết hạn lúc {time} UTC.” Link “Kiểm tra phiên đăng
nhập” to GET `/allowlist`, with this footer note: “Liên kết này chỉ kiểm tra
phiên hiện tại. Phiên 15 phút mới chỉ được cấp khi bạn đăng nhập lại sau khi
phiên hết hạn hoặc sau khi chọn Đăng xuất.” No timer or automatic resubmit.
Expired POST follows the [browser gate](admin-portal.md#request-boundary).

## Stylesheet

Author `apps/server/internal/adminportal/static/admin.css`; embed it directly
with `//go:embed` in `assets.go`, alongside the escaped templates.
`Stylesheet()` returns its immutable bytes to the transport dependency. There is
no generator or runtime read from the web checkout. Only the exact static CSS
path is served.

Copy matching light/dark values from `apps/web/app/assets/tokens.css`, following
`prefers-color-scheme`. Use `--color-page`, `--color-card`, `--color-mist`,
`--color-ink`, `--color-muted`, `--color-line`, `--color-control`,
`--color-primary`, `--color-primary-fill`, `--color-primary-hover`,
`--color-on-primary`, `--color-ring`, `--color-seal`, `--color-danger`,
`--color-danger-bg`, `--color-danger-line`, `--color-note-warn`,
`--color-ink-in-force`, `--color-stamp-in-force-bg`, `--color-ink-partial`,
`--color-stamp-partial-bg` and `--color-stamp-neutral-border`.

Use `--radius-md`, `--radius-input`, `--radius-pill`, `--type-account-title` and
`--type-card-heading`; cards keep the shared 22 px radius. The operator-only
portal is exempt from public webfonts and uses these exact stacks:

- `--font-sans`:
  `ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif`.
- `--font-mono`:
  `ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace`.

No external fonts/assets, inline styles, font route, gradients, shadows or load
animation. SVG colour uses CSS/presentation attributes. The
[visual system](web-visual.md) owns shared values and contrast requirements;
[voice](web-voice.md) owns wording.

## Element pairs

Each name below is the suffix of `--color-`. Text reaches 4.5:1 and meaningful
borders reach 3:1 in both themes; labels carry meaning without colour alone. All
pills use `--radius-pill`, sentence case and these exact pairs.

| Element / CSS class                        | Foreground     | Fill                | Border                 |
| ------------------------------------------ | -------------- | ------------------- | ---------------------- |
| Header “Quản trị” / `.admin-tag`           | `muted`        | `mist`              | `stamp-neutral-border` |
| Mode pill / `.mode-pill`                   | `ink`          | `mist`              | `control`              |
| History allow / `.action-allow`            | `ink-in-force` | `stamp-in-force-bg` | `ink-in-force`         |
| History manual revoke / `.action-revoke`   | `danger`       | `danger-bg`         | `danger`               |
| History restore revoke / `.action-restore` | `ink-partial`  | `stamp-partial-bg`  | `ink-partial`          |
| Scope `*` and success notice               | `ink-in-force` | `stamp-in-force-bg` | `ink-in-force`         |
| Revoke submit / `.btn-danger`              | `danger`       | `danger-bg`         | `danger`               |

The danger button uses that pair at every viewport width. Default border is 1
px; hover makes it 2 px, compensating padding to keep outer dimensions fixed.
Keep the normal 3 px focus ring. Never use white text on solid danger fill.
Mobile changes only width and placement, not the colour rule.

Frontend parity tests compare colour, radius and type-size values, excluding
font stacks and raw stylesheet syntax. They also assert every element pair
above, resolving actual light/dark values and contrast; browser tests assert
those styles on rendered header/mode/history pills and the danger button at 1280
and 390 px, including hover and focus.
