import { expect, test } from './test'
import { fulfillFrameworkFixture } from './framework-route'

test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/frameworks**', route => fulfillFrameworkFixture(route, page))
})
test.afterEach(async ({ page }) => { await page.unrouteAll({ behavior: 'wait' }) })
async function fixture(context: import('@playwright/test').BrowserContext, mode: string, signedIn = true) {
  await context.addCookies([
    { name: 'framework-fixture', value: mode, url: 'http://127.0.0.1:3031' },
    ...(signedIn ? [{ name: 'account-fixture', value: '1', url: 'http://127.0.0.1:3031' }] : []),
  ])
}
const control = '/frameworks/fw-alpha/2.1/control?citation=A+%281%29%2F%23%25'

test('redirects a signed-out control visit and sends private headers', async ({ page, context }) => {
  await fixture(context, 'mixed', false)
  const response = await page.request.get(control, { maxRedirects: 0 })
  expect(response.status()).toBe(302)
  expect(response.headers()['cache-control']).toContain('no-store')
  expect(response.headers()['x-robots-tag']).toBe('noindex')
  const next = new URL(response.headers().location!, 'http://localhost').searchParams.get('next')
  expect(new URL(next!, 'http://localhost').searchParams.get('citation')).toBe('A (1)/#%')
})

test('renders the fixed 404 when the flag is off', async ({ page, context }) => {
  await fixture(context, 'off')
  for (const path of ['/frameworks', '/frameworks/search', '/frameworks/fw-alpha/2.1', control]) {
    const response = await page.goto(path)
    expect(response?.status()).toBe(404)
    await expect(page.getByRole('heading', { name: 'Không có trang này.' })).toBeVisible()
  }
})

for (const mode of ['reduced', 'mixed', 'full']) {
  test(`renders ${mode} records through SSR and navigation`, async ({ page, context }) => {
    await fixture(context, mode)
    const apiBodies: Promise<{ body: string, error?: string }>[] = []
    if (mode === 'reduced') page.on('response', (received) => {
      if (new URL(received.url()).pathname.startsWith('/api/v1/frameworks')) apiBodies.push(received.text().then(body => ({ body }), error => ({ body: '', error: String(error) })))
    })
    const response = await page.goto('/frameworks')
    expect(response?.headers()['cache-control']).toContain('no-store')
    expect(response?.headers()['x-robots-tag']).toBe('noindex')
    await expect(page.getByRole('link', { name: 'fw-alpha 2.1' })).toBeVisible()
    if (mode === 'reduced') await page.waitForLoadState('networkidle')
    await page.getByRole('link', { name: 'fw-alpha 2.1' }).click()
    await expect(page.getByText('Synthetic fw-alpha')).toBeVisible()
    if (mode === 'reduced') await page.waitForLoadState('networkidle')
    await page.getByRole('link', { name: /A \(1\)/ }).click()
    await expect(page.getByRole('heading', { name: /A \(1\)/ })).toBeVisible()
    if (mode === 'full') await expect(page.getByText('Synthetic publisher body')).toBeVisible()
    else {
      await expect(page.getByText('Nội dung của nhà xuất bản cần được cấp quyền mới đọc được. Tài khoản này chưa được cấp quyền.')).toBeVisible()
      const html = await (await page.request.get(control)).text()
      for (const field of ['title_original', 'Synthetic publisher title', 'Synthetic publisher body', '"body"', '"note"', '"table"', 'snippet']) expect(html).not.toContain(field)
      if (mode === 'reduced') {
        const decoded = ['__NUXT_CSP_DATA__', '__NUXT_CSP_CONFIG__'].map((id) => {
          const value = new RegExp(`<meta id="${id}"[^>]*? content="([^"]+)"`).exec(html)?.[1]
          expect(value).toBeTruthy()
          return Buffer.from(value!, 'base64').toString('utf8')
        })
        expect(decoded.every(value => value.length > 0)).toBe(true)
        const fields = ['title_original', '"body"', '"note"', '"table"', 'snippet', 'Synthetic publisher title', 'Synthetic publisher body', 'Synthetic publisher note', 'Synthetic publisher table', 'Synthetic snippet']
        for (const body of [html, ...decoded]) for (const field of fields) expect(body).not.toContain(field)
      }
    }
    if (mode === 'reduced') await page.waitForLoadState('networkidle')
    await page.goto('/frameworks/search')
    await page.getByLabel('Tra cứu', { exact: true }).fill('Synthetic query')
    await page.getByRole('button', { name: 'Tra cứu', exact: true }).click()
    await expect(page.getByText('Tra theo số hiệu').first()).toBeVisible()
    if (mode === 'reduced') {
      await page.waitForLoadState('networkidle')
      const bodies = await Promise.all(apiBodies)
      expect(bodies.length).toBeGreaterThan(0)
      const fields = ['title_original', '"body"', '"note"', '"table"', 'snippet', 'Synthetic publisher title', 'Synthetic publisher body', 'Synthetic publisher note', 'Synthetic publisher table', 'Synthetic snippet']
      for (const result of bodies) {
        expect(result.error).toBeUndefined()
        for (const field of fields) expect(result.body).not.toContain(field)
      }
    }
  })
}

const corpora = (page: import('@playwright/test').Page) => page.getByRole('navigation', { name: 'Kho tra cứu' })

test('reuses the server read of a version and a control after hydration', async ({ page, context }) => {
  await fixture(context, 'full')
  const reads: string[] = []
  page.on('request', (request) => { if (new URL(request.url()).pathname.startsWith('/api/v1/frameworks')) reads.push(request.url()) })
  await page.goto('/frameworks/fw-alpha/2.1')
  await page.waitForLoadState('networkidle')
  await expect(page.getByText('Synthetic gap')).toBeVisible()
  expect(reads).toEqual([])
  await page.goto(control)
  await page.waitForLoadState('networkidle')
  expect(reads).toEqual([])
  await page.getByRole('button', { name: 'Xem tiếp' }).click()
  await expect(page.getByRole('link', { name: 'Synthetic later child' })).toBeVisible()
  await expect(page.getByText('Synthetic publisher body')).toBeVisible()
  expect(reads).toHaveLength(1)
})

test('keeps the text when show more fails and continues on the second try', async ({ page, context }) => {
  await fixture(context, 'full')
  let failures = 1
  await page.route('**/api/v1/frameworks/controls/**', route => new URL(route.request().url()).searchParams.has('next') && failures-- > 0 ? route.fulfill({ status: 503, json: { error: { code: 'unavailable' } } }) : route.fallback())
  await page.goto(control)
  await page.waitForLoadState('networkidle')
  const more = page.getByRole('button', { name: 'Xem tiếp' })
  await more.click()
  await expect(page.getByRole('alert')).toBeVisible()
  await expect(page.getByText('Synthetic publisher body')).toBeVisible()
  await expect(more).toHaveCount(0)
  await page.getByRole('button', { name: 'Thử lại' }).click()
  await expect(page.getByRole('link', { name: 'Synthetic later child' })).toBeVisible()
  await expect(page.getByRole('alert')).toHaveCount(0)
  await expect(more).toHaveCount(0)
})

test('leads from a control to the control it supersedes', async ({ page, context }) => {
  await fixture(context, 'mixed')
  await page.goto(control)
  const link = page.locator('header.fw-identity').getByRole('link', { name: 'fw-alpha 2.0 · A (1)/#%' })
  await expect(link).toBeVisible()
  const url = new URL((await link.getAttribute('href'))!, 'http://localhost')
  expect(url.pathname).toBe('/frameworks/fw-alpha/2.0/control')
  expect(url.searchParams.get('citation')).toBe('A (1)/#%')
})

test('marks no link to another control as the current page', async ({ page, context }) => {
  await fixture(context, 'mixed')
  await page.goto(control)
  await page.waitForLoadState('networkidle')
  expect(await page.locator('main a').count()).toBeGreaterThan(3)
  await expect(page.locator('main a[aria-current="page"]')).toHaveCount(0)
})

test('words an empty and a weak search', async ({ page, context }) => {
  await fixture(context, 'mixed')
  await page.goto('/frameworks/search')
  await page.waitForLoadState('networkidle')
  const query = page.locator('form.fw-form input')
  await query.fill('nothing')
  await query.press('Enter')
  await expect(page.getByText('Không tìm thấy mục nào.')).toBeVisible()
  await query.fill('weak')
  await query.press('Enter')
  await expect(page.getByText('Bằng chứng yếu')).toBeVisible()
  await expect(page.locator('article')).toHaveCount(2)
})

for (const [query, words] of [['Synthetic query', 'Tra theo số hiệu'], ['nothing', 'Không tìm thấy mục nào.'], ['weak', 'Bằng chứng yếu'], ['failed', 'Bạn thử lại sau.']] as const) {
  test(`says that a slow search is loading until "${words}"`, async ({ page, context }) => {
    await fixture(context, 'mixed')
    await page.emulateMedia({ reducedMotion: 'reduce' })
    let answer: () => void = () => {}
    const held = new Promise<void>((resolve) => { answer = resolve })
    await page.route('**/api/v1/frameworks/search', async (route) => { await held; await (query === 'failed' ? route.fulfill({ status: 503, json: { error: { code: 'unavailable' } } }) : route.fallback()) })
    await page.goto('/frameworks/search')
    await page.waitForLoadState('networkidle')
    const region = page.locator('main').getByRole('status')
    await expect(region).toHaveCount(1)
    await expect(region).toHaveText('')
    await page.locator('form.fw-form input').fill(query)
    await page.locator('form.fw-form input').press('Enter')
    await expect(region).toHaveText('Đang tải…')
    await expect(region.locator('.search-spinner')).toHaveCSS('animation-name', 'none')
    const line = (await region.boundingBox())!
    const form = (await page.locator('form.fw-form').boundingBox())!
    expect(line.y).toBeGreaterThanOrEqual(form.y + form.height)
    expect(line.y - form.y - form.height).toBeLessThan(40)
    answer()
    await expect(page.getByText(words).first()).toBeVisible()
    await expect(region).toHaveText('')
    await expect(page.locator('main .search-loading')).toHaveCount(0)
  })
}

test('keeps the hits in place while more are loading', async ({ page, context }) => {
  await fixture(context, 'mixed')
  await page.setViewportSize({ width: 390, height: 844 })
  let answer: () => void = () => {}
  const held = new Promise<void>((resolve) => { answer = resolve })
  await page.route('**/api/v1/frameworks/search', async (route) => { if (route.request().postDataJSON().cursor) await held; await route.fallback() })
  await page.goto('/frameworks/search')
  await page.waitForLoadState('networkidle')
  await page.locator('form.fw-form input').fill('Synthetic query')
  await page.locator('form.fw-form input').press('Enter')
  const more = page.getByRole('button', { name: 'Xem thêm' })
  await expect(more).toBeVisible()
  const before = { button: await more.boundingBox(), page: await page.evaluate(() => document.documentElement.scrollHeight) }
  await more.click()
  await expect(page.locator('main').getByRole('status')).toHaveText('Đang tải…')
  await expect(page.locator('.fw-more .search-loading')).toBeVisible()
  await expect(page.locator('article')).toHaveCount(2)
  expect({ button: await more.boundingBox(), page: await page.evaluate(() => document.documentElement.scrollHeight) }).toEqual(before)
  answer()
  await expect(page.locator('article')).toHaveCount(4)
  await expect(page.locator('main .search-loading')).toHaveCount(0)
})

test('shows a loading line instead of an empty page while a control reloads', async ({ page, context }) => {
  await fixture(context, 'full')
  let answer: () => void = () => {}
  const held = new Promise<void>((resolve) => { answer = resolve })
  await page.route('**/api/v1/frameworks/controls/**', async (route) => {
    if (new URL(route.request().url()).searchParams.has('next')) return route.fulfill({ json: { release: '20990101', items: [{ error: 'invalid_next', complete: false }] } })
    await held
    await route.fallback()
  })
  await page.goto(control)
  await page.waitForLoadState('networkidle')
  await page.getByRole('button', { name: 'Xem tiếp' }).click()
  await expect(page.getByText('Synthetic publisher body')).toHaveCount(0)
  await expect(page.getByRole('heading', { level: 1, name: 'A (1)/#%' })).toBeVisible()
  await expect(page.locator('main').getByRole('status')).toHaveText('Đang tải…')
  await expect(page.locator('main .search-loading')).toBeVisible()
  answer()
  await expect(page.getByText('Synthetic publisher body')).toBeVisible()
  await expect(page.locator('main').getByRole('status')).toHaveText('Dữ liệu đã được cập nhật; trang hiện lại từ đầu.')
  await expect(page.locator('main p[aria-hidden]', { hasText: 'trang hiện lại từ đầu.' })).toBeVisible()
  await expect(page.getByText('Đang tải…')).toHaveCount(0)
})

async function checkSearchForm(page: import('@playwright/test').Page, width: number) {
  const form = (await page.locator('form.fw-form').boundingBox())!
  const fields = await page.locator('form.fw-form label').evaluateAll(labels => labels.map((label) => {
    const range = document.createRange(); range.selectNodeContents(label.firstChild!)
    const field = label.querySelector('input, select')!.getBoundingClientRect()
    return { words: range.getBoundingClientRect().bottom, top: field.top, width: field.width }
  }))
  expect(fields).toHaveLength(2)
  for (const field of fields) expect(field.top).toBeGreaterThanOrEqual(field.words)
  if (width >= 768) expect(Math.abs(fields[0]!.words - fields[1]!.words)).toBeLessThan(1)
  if (width < 768) for (const field of fields) expect(Math.abs(field.width - form.width)).toBeLessThan(1)
  else expect(fields[0]!.width).toBeGreaterThanOrEqual(width === 768 ? 280 : 480)
}

for (const width of [768, 1366]) {
  test(`shows an ordinary query whole at ${width}px`, async ({ page, context }) => {
    await fixture(context, 'mixed')
    await page.setViewportSize({ width, height: 900 })
    await page.goto('/frameworks/search')
    await checkSearchForm(page, width)
    const input = page.locator('form.fw-form input')
    await input.fill('ghi nhật ký tài khoản quản trị')
    expect(await input.evaluate(field => field.scrollWidth <= field.clientWidth)).toBe(true)
    const bottoms = await page.locator('form.fw-form input, form.fw-form select, form.fw-form button').evaluateAll(items => items.map(item => item.getBoundingClientRect().bottom))
    expect(Math.max(...bottoms) - Math.min(...bottoms)).toBeLessThan(2)
  })
}

async function checkFrameworkPage(page: import('@playwright/test').Page, width: number) {
  await expect(page.locator('main')).toHaveCount(1)
  await expect(page.locator('h1')).toHaveCount(1)
  const targets = page.locator('main a:visible, main button:visible')
  const heights = await targets.evaluateAll(items => items.map(item => ({ name: item.textContent, height: item.getBoundingClientRect().height })))
  expect(heights).not.toEqual([])
  expect(heights.filter(target => target.height < 44)).toEqual([])
  const left = await page.locator('h1').evaluate((heading) => { const range = document.createRange(); range.selectNodeContents(heading); return range.getBoundingClientRect().left })
  expect(Math.abs(left - (width < 768 ? 16 : Math.max(0, (await page.evaluate(() => document.documentElement.clientWidth) - 1248) / 2) + 24))).toBeLessThan(2)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
}

for (const width of [320, 390, 1366]) for (const colorScheme of ['light', 'dark'] as const) {
  test(`fits ${width}px in ${colorScheme} theme`, async ({ page, context }) => {
    await fixture(context, 'mixed')
    await page.setViewportSize({ width, height: 900 })
    await page.emulateMedia({ colorScheme })
    for (const path of ['/frameworks', '/frameworks/search', '/frameworks/fw-alpha/2.1', control]) {
      const response = await page.goto(path)
      expect(response?.headers()['cache-control']).toContain('no-store')
      expect(response?.headers()['x-robots-tag']).toBe('noindex')
      if (path.startsWith('/frameworks/fw-alpha/2.1')) {
        const band = page.locator('header.reader-identity.fw-identity')
        await expect(band).toBeVisible()
        const meta = (await band.locator('.fw-meta').first().innerText()).trim()
        expect(meta).not.toMatch(/^[·\s]|[·\s]$/)
        expect(meta).not.toContain('· ·')
      }
      const lines = (await page.locator('.fw-meta').allInnerTexts()).map(text => text.trim()).filter(Boolean)
      if (path !== '/frameworks/search') expect(lines, path).not.toEqual([])
      expect(lines.filter(text => /^·|·$/.test(text)), path).toEqual([])
      await checkFrameworkPage(page, width)
    }
    await page.goto('/frameworks/search')
    await page.waitForLoadState('networkidle')
    await checkSearchForm(page, width)
    await page.locator('form.fw-form input').fill('Synthetic query')
    await page.locator('form.fw-form button').click()
    await expect(page.locator('article')).toHaveCount(2)
    await checkFrameworkPage(page, width)
    await page.goto('/vn/search')
    await expect(corpora(page)).toBeVisible()
    const links = await corpora(page).getByRole('link').evaluateAll(items => items.map(item => item.getBoundingClientRect().height))
    expect(links).toHaveLength(2)
    expect(Math.min(...links)).toBeGreaterThanOrEqual(44)
    expect((await page.locator('#search-query').boundingBox())!.width).toBeGreaterThan(150)
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  })
}
