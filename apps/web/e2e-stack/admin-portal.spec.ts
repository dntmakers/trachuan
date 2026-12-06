import {
  expect,
  test,
  type APIRequestContext,
  type Locator,
  type Page,
} from "@playwright/test";

const base = process.env.E2E_ADMIN_URL;
const control = process.env.E2E_ADMIN_CONTROL_URL;
if (Boolean(base) !== Boolean(control))
  throw new Error(
    "E2E_ADMIN_URL and E2E_ADMIN_CONTROL_URL must be set together",
  );
for (const address of [base, control]) {
  if (!address) continue;
  const url = new URL(address);
  if (
    url.protocol !== "http:" ||
    !["127.0.0.1", "[::1]", "localhost"].includes(url.hostname) ||
    url.pathname !== "/" ||
    url.search ||
    url.hash ||
    url.username ||
    url.password
  )
    throw new Error("admin fixture URLs must be loopback HTTP origins");
}
test.describe.configure({ mode: "serial" });

async function command(
  request: APIRequestContext,
  path: string,
  data: object = {},
) {
  const response = await request.post(`${control}${path}`, { data });
  expect(response.status()).toBe(204);
}
async function open(page: Page, path = "/allowlist") {
  return page.goto(`${base}${path}`);
}
async function seed(
  request: APIRequestContext,
  entries: { email: string; scope: string }[],
) {
  await command(request, "/seed", { entries });
}
async function pair(
  locator: Locator,
  foreground: string,
  background: string,
  border: string,
) {
  const values = await locator.evaluate(
    (element, tokens) => {
      const style = getComputedStyle(element);
      const probe = document.createElement("span");
      document.body.append(probe);
      const resolve = (name: string) => {
        probe.style.color = `var(--color-${name})`;
        return getComputedStyle(probe).color;
      };
      const result = {
        actual: [style.color, style.backgroundColor, style.borderTopColor],
        expected: tokens.map(resolve),
        radius: style.borderRadius,
        pill: getComputedStyle(document.documentElement)
          .getPropertyValue("--radius-pill")
          .trim(),
      };
      probe.remove();
      return result;
    },
    [foreground, background, border],
  );
  expect(values.actual).toEqual(values.expected);
  expect(values.radius).toBe(values.pill);
}

async function mobileTable(table: Locator, columns: number) {
  await expect(table).toHaveAttribute('role', 'table');
  for (const group of await table.locator('thead, tbody').all()) await expect(group).toHaveAttribute('role', 'rowgroup');
  const header = table.locator('thead');
  await expect(header).not.toHaveCSS('display', 'none');
  const rows = table.getByRole('row');
  expect(await rows.count()).toBeGreaterThan(1);
  const details = await table.evaluate((element) => {
    const table = element as HTMLTableElement;
    const wrapper = table.parentElement!;
    const header = table.tHead!;
    const rows = [...table.tBodies[0]!.rows];
    return {
      tableDisplay: getComputedStyle(table).display,
      headerDisplay: getComputedStyle(header).display,
      headerClip: getComputedStyle(header).clip,
      wrapperOverflow: getComputedStyle(wrapper).overflowX,
      wrapperFits: wrapper.scrollWidth <= wrapper.clientWidth,
      tableFits: table.scrollWidth <= table.clientWidth,
      rows: rows.map(row => ({
        role: row.getAttribute('role'), display: getComputedStyle(row).display,
        cells: [...row.cells].map(cell => ({
          role: cell.getAttribute('role'), headers: cell.headers,
          headerRole: table.querySelector(`#${CSS.escape(cell.headers)}`)?.getAttribute('role'),
          top: cell.getBoundingClientRect().top,
        })),
      })),
    };
  });
  expect(details.tableDisplay).toBe('block');
  expect(details.headerDisplay).not.toBe('none');
  expect(details.headerClip).toBe('rect(0px, 0px, 0px, 0px)');
  expect(details.wrapperOverflow).not.toMatch(/auto|scroll/);
  expect(details.wrapperFits).toBe(true);
  expect(details.tableFits).toBe(true);
  for (const row of details.rows) {
    expect(row.role).toBe('row');
    expect(['block', 'flex']).toContain(row.display);
    expect(row.cells).toHaveLength(columns);
    expect(new Set(row.cells.map(cell => cell.top)).size).toBeGreaterThan(1);
    for (const cell of row.cells) {
      expect(cell.role).toBe('cell');
      expect(cell.headers).not.toBe('');
      expect(cell.headerRole).toBe('columnheader');
    }
  }
  for (const prefix of await table.locator('.mobile-label').all()) await expect(prefix).toHaveAttribute('aria-hidden', 'true');
}

test.beforeEach(async ({ request }) => {
  await command(request, "/reset");
});

for (const width of [1280, 390])
  for (const colorScheme of ["light", "dark"] as const) {
    test(`rendered layout and element pairs at ${width} ${colorScheme}`, async ({
      page,
      request,
    }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.emulateMedia({ colorScheme });
      await seed(request, [
        { email: "owner@example.com", scope: "*" },
        { email: "owner@example.com", scope: "pci-dss" },
      ]);
      await open(page);
      await expect(page.locator("html")).toHaveAttribute("lang", "vi");
      await expect(
        page.getByRole("heading", { name: "Danh sách cho phép" }),
      ).toBeVisible();
      await expect(page.getByLabel("Email", { exact: true })).toHaveAttribute(
        "readonly",
        "",
      );
      await pair(
        page.locator(".admin-tag"),
        "muted",
        "mist",
        "stamp-neutral-border",
      );
      await pair(page.locator(".mode-pill"), "ink", "mist", "control");
      await pair(
        page.locator(".scope-all").first(),
        "ink-in-force",
        "stamp-in-force-bg",
        "ink-in-force",
      );
      const table = page.getByRole("table", {
        name: "Email và phạm vi đang mở",
      });
      await expect(table.getByRole("columnheader", { includeHidden: true })).toHaveCount(5);
      await expect(table.getByRole("cell")).toHaveCount(10);
      if (width === 390) await mobileTable(table, 5);
      expect(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
      ).toBe(true);
      await page
        .getByRole("link", {
          name: "Thu hồi quyền đọc pci-dss owner@example.com",
        })
        .click();
      await expect(page.getByText(/Các phạm vi khác đang mở/)).toContainText(
        "*",
      );
      const danger = page.getByRole("button", { name: "Thu hồi quyền đọc" });
      const before = await danger.boundingBox();
      const colors = await danger.evaluate((element) => {
        const s = getComputedStyle(element);
        return [s.color, s.backgroundColor, s.borderTopColor];
      });
      const expected = await page.evaluate(() => {
        const p = document.createElement("span");
        document.body.append(p);
        const v = ["danger", "danger-bg", "danger"].map((n) => {
          p.style.color = `var(--color-${n})`;
          return getComputedStyle(p).color;
        });
        p.remove();
        return v;
      });
      expect(colors).toEqual(expected);
      await danger.hover();
      expect(await danger.evaluate(element => { const s = getComputedStyle(element); return [s.color, s.backgroundColor, s.borderTopColor]; })).toEqual(expected);
      await expect(danger).toHaveCSS("border-top-width", "2px");
      const after = await danger.boundingBox();
      expect(after?.width).toBe(before?.width);
      expect(after?.height).toBe(before?.height);
      await danger.focus();
      await expect(danger).toHaveCSS("outline-width", "3px");
      await expect(danger).toHaveCSS("outline-style", "solid");
      await expect(danger).toHaveCSS("outline-offset", "2px");
      const ring = await danger.evaluate(element => {
        const probe = document.createElement('span');
        probe.style.color = 'var(--color-ring)';
        document.body.append(probe);
        const expected = getComputedStyle(probe).color;
        probe.remove();
        return { actual: getComputedStyle(element).outlineColor, expected };
      });
      expect(ring.actual).toBe(ring.expected);
      await danger.click();
      await expect(page.getByRole("status")).toContainText(
        "Đã thu hồi quyền đọc đã chọn.",
      );
      await pair(
        page.getByRole("status"),
        "ink-in-force",
        "stamp-in-force-bg",
        "ink-in-force",
      );
      await open(page, "/allowlist/history");
      await pair(
        page.locator(".action-allow").first(),
        "ink-in-force",
        "stamp-in-force-bg",
        "ink-in-force",
      );
      await pair(
        page.locator(".action-revoke").first(),
        "danger",
        "danger-bg",
        "danger",
      );
      await expect(
        page.getByRole("table").getByRole("columnheader", { includeHidden: true }),
      ).toHaveCount(8);
      if (width === 390) await mobileTable(page.getByRole('table'), 8);
      await command(request, "/restore");
      await open(page, "/allowlist/history");
      await pair(page.locator(".action-restore").first(), "ink-partial", "stamp-partial-bg", "ink-partial");
      await open(page);
      await expect(page.getByText(/Quá trình khôi phục cơ sở dữ liệu/)).toBeVisible();
    });
  }

test("wildcard requires confirmation and only writes on final submit", async ({
  page,
}) => {
  await open(page);
  await page.getByLabel("Phạm vi khung kiểm soát").fill("*");
  const response = page.waitForResponse(
    (r) =>
      r.request().method() === "POST" && r.url().endsWith("/allowlist/allow"),
  );
  await page.getByRole("button", { name: "Cho phép đọc" }).click();
  expect((await response).status()).toBe(200);
  await expect(
    page.getByRole("heading", {
      name: "Xác nhận cho phép tất cả khung kiểm soát",
    }),
  ).toBeVisible();
  const other = await page.context().newPage();
  await open(other);
  await expect(
    other.getByText("Chưa có email nào trong danh sách cho phép.", {
      exact: false,
    }),
  ).toBeVisible();
  await other.close();
  await page.getByRole("checkbox").check();
  const redirect = page.waitForResponse(
    (r) =>
      r.request().method() === "POST" && r.url().endsWith("/allowlist/allow"),
  );
  await page.getByRole("button", { name: "Xác nhận cho phép tất cả" }).click();
  expect((await redirect).status()).toBe(303);
  await expect(page.getByRole("status")).toContainText("Đã thêm quyền đọc");
});

test("invalid input focuses the alert and retains help", async ({ page }) => {
  await open(page);
  const scope = page.getByLabel("Phạm vi khung kiểm soát");
  await scope.fill("Invalid");
  await scope.evaluate((element) =>
    element.closest("form")?.setAttribute("novalidate", ""),
  );
  await page.getByRole("button", { name: "Cho phép đọc" }).click();
  const alert = page.getByRole("alert");
  await expect(alert).toBeFocused();
  await expect(scope).toHaveAttribute("aria-invalid", "true");
  await expect(scope).toHaveAttribute(
    "aria-describedby",
    "scope-error scope-help",
  );
  await expect(scope).toHaveValue("Invalid");
  await expect(page.locator("#scope-help")).toBeVisible();
});

test("history filters, notices, token replay and minimal failures", async ({
  page,
  request,
}) => {
  await seed(request, [{ email: "owner@example.com", scope: "pci-dss" }]);
  await open(page, "/allowlist?notice=unknown");
  await expect(page.getByRole("status")).toHaveCount(0);
  await open(page, "/allowlist/history?entry=%231");
  await expect(page.getByLabel("Mã dòng")).toHaveValue("1");
  await expect(
    page.getByText("Đang lọc theo:", { exact: false }),
  ).toBeVisible();
  await open(page, "/allowlist/history?entry=bad");
  await expect(page.getByRole("alert")).toBeFocused();
  await expect(page.getByLabel("Mã dòng")).toHaveAttribute(
    "aria-describedby",
    "filter-entry-error entry-help",
  );
  await open(page);
  const token = await page.locator("input[name=form_token]").inputValue();
  const post = () =>
    request.post(`${base}/allowlist/allow`, {
      headers: { Origin: base! },
      form: {
        email: "owner@example.com",
        scope: "test-scope",
        form_token: token,
      },
      maxRedirects: 0,
    });
  expect((await post()).status()).toBe(303);
  const replay = await post();
  expect(replay.status()).toBe(403);
  expect(await replay.text()).not.toContain("owner@example.com");
  await command(request, "/assertion", { mode: "invalid" });
  expect((await open(page))?.status()).toBe(403);
  await expect(
    page.locator("script, header, input[name=form_token]"),
  ).toHaveCount(0);
  expect((await request.get(`${base}/static/admin.css`)).status()).toBe(200);
  await command(request, "/assertion", { mode: "valid" });
  await command(request, "/holds", { state: "held" });
  expect((await open(page))?.status()).toBe(503);
  await expect(
    page.locator("script, header, input[name=form_token]"),
  ).toHaveCount(0);
  expect((await request.get(`${base}/static/admin.css`)).status()).toBe(200);
});

test("form token expiry, eviction and reissue", async ({ page, request }) => {
  const submit = (token: string, scope: string) => request.post(`${base}/allowlist/allow`, {
    headers: { Origin: base! }, form: { email: "owner@example.com", scope, form_token: token }, maxRedirects: 0,
  });
  await open(page);
  const expired = await page.locator('input[name="form_token"]').inputValue();
  await command(request, "/clock", { advance_seconds: 301 });
  expect((await submit(expired, "expired-test")).status()).toBe(403);
  await open(page);
  const oldest = await page.locator('input[name="form_token"]').inputValue();
  for (let i = 0; i < 512; i++) expect((await request.get(`${base}/allowlist`)).status()).toBe(200);
  expect((await submit(oldest, "evicted-test")).status()).toBe(403);
  await open(page);
  const fresh = await page.locator('input[name="form_token"]').inputValue();
  expect((await submit(fresh, "fresh-test")).status()).toBe(303);
  await open(page);
  await expect(page.getByRole("table")).toContainText("fresh-test");
  await expect(page.getByRole("table")).not.toContainText("expired-test");
  await expect(page.getByRole("table")).not.toContainText("evicted-test");
});

test("recipient lock, wildcard bypass and stale revoke", async ({ page, request }) => {
  await open(page);
  const token = await page.locator('input[name="form_token"]').inputValue();
  const submit = (form: Record<string, string>) => request.post(`${base}/allowlist/allow`, { headers: { Origin: base! }, form, maxRedirects: 0 });
  const bypass = await submit({ email: "owner@example.com", scope: "*", form_token: token, confirm_all: "yes" });
  expect(bypass.status()).toBe(400);
  await open(page);
  await page.locator('#email').evaluate((element: HTMLInputElement) => { element.readOnly = false; element.value = 'other@example.com'; });
  await page.getByLabel('Phạm vi khung kiểm soát').fill('pci-dss');
  await page.getByRole('button', { name: 'Cho phép đọc' }).click();
  await expect(page.getByRole('alert')).toBeFocused();
  await expect(page.getByLabel('Email', { exact: true })).toHaveValue('owner@example.com');
  await expect(page.getByLabel('Phạm vi khung kiểm soát')).toHaveValue('pci-dss');
  await seed(request, [{ email: 'owner@example.com', scope: 'pci-dss' }]);
  const revokePost = (tab: Page) => tab.waitForResponse(r => r.request().method() === 'POST' && r.url().endsWith('/allowlist/revoke'));
  expect((await open(page, '/allowlist/revoke?id=1'))?.status()).toBe(200);
  await expect(page.getByRole('heading', { name: 'Xác nhận thu hồi quyền đọc' })).toBeVisible();
  const second = await page.context().newPage();
  expect((await open(second, '/allowlist/revoke?id=1'))?.status()).toBe(200);
  const revoked = revokePost(second);
  await second.getByRole('button', { name: 'Thu hồi quyền đọc' }).click();
  expect((await revoked).status()).toBe(303);
  await second.close();
  const stale = revokePost(page);
  await page.getByRole('button', { name: 'Thu hồi quyền đọc' }).click();
  expect((await stale).status()).toBe(409);
  await expect(page.getByRole('heading', { name: 'Dữ liệu đã thay đổi trước khi thao tác hoàn tất' })).toBeVisible();
});

test("keyboard order and fixed error responses", async ({ page, request }) => {
  await open(page);
  await page.keyboard.press('Tab');
  await expect(page.getByRole('link', { name: 'Bỏ qua đến nội dung' })).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(page.locator('.brand')).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(page.locator('nav').first().getByRole('link', { name: 'Danh sách cho phép' })).toBeFocused();
  const cases = [
    { response: await request.get(`${base}/missing`), status: 404, copy: 'Không tìm thấy trang quản trị này.' },
    { response: await request.put(`${base}/allowlist`), status: 405, copy: 'Trang này không hỗ trợ cách gửi yêu cầu vừa dùng.' },
    { response: await request.post(`${base}/allowlist/allow`, { headers: { Origin: base!, 'Content-Type': 'text/plain' }, data: 'invalid' }), status: 415, copy: 'Biểu mẫu được gửi sai định dạng.' },
    { response: await request.post(`${base}/allowlist/allow`, { headers: { Origin: base!, 'Content-Type': 'application/x-www-form-urlencoded' }, data: 'x=' + 'a'.repeat(70000) }), status: 413, copy: 'Biểu mẫu gửi lên quá lớn.' },
  ];
  for (const item of cases) {
    expect(item.response.status()).toBe(item.status);
    const html = await item.response.text();
    expect(html).toContain(item.copy);
    expect(html).not.toContain('owner@example.com');
    expect(html).not.toContain('<script');
    expect(html).not.toContain('form_token');
  }
});

test("paging, long values and filter retention", async ({ page, request }) => {
  await page.setViewportSize({ width: 390, height: 900 });
  const entries = Array.from({ length: 51 }, (_, i) => ({ email: `${String(i).padStart(2, '0')}${'a'.repeat(50)}@example.com`, scope: 'long-' + 'a'.repeat(59) }));
  await seed(request, entries);
  await open(page);
  await mobileTable(page.getByRole('table'), 5);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.getByRole('link', { name: 'Trang tiếp' }).click();
  await expect(page.getByRole('link', { name: 'Về trang đầu' })).toBeVisible();
  await open(page, '/allowlist/history?action=allow&scope=' + entries[0]!.scope);
  await mobileTable(page.getByRole('table'), 8);
  await page.getByRole('link', { name: 'Xem 50 mục cũ hơn' }).click();
  await expect(page).toHaveURL(/action=allow/);
  await expect(page).toHaveURL(/scope=long-/);
  await expect(page.getByRole('link', { name: 'Về mục mới nhất' })).toBeVisible();
});
