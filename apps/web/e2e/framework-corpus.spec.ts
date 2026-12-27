import type { BrowserContext, Page } from '@playwright/test'
import { expect, test } from './test'
import { fulfillFrameworkFixture } from './framework-route'

test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/frameworks**', route => fulfillFrameworkFixture(route, page))
})
test.afterEach(async ({ page }) => { await page.unrouteAll({ behavior: 'wait' }) })
const fixture = (context: BrowserContext, mode: string) => context.addCookies([
  { name: 'framework-fixture', value: mode, url: 'http://127.0.0.1:3031' },
  { name: 'account-fixture', value: '1', url: 'http://127.0.0.1:3031' },
])
const corpora = (page: Page) => page.getByRole('navigation', { name: 'Kho tra cứu' })
const frameworks = (page: Page) => corpora(page).getByRole('link', { name: 'Khung kiểm soát' })
const push = (page: Page, path: string) => page.evaluate(target => (document.querySelector('#__nuxt') as unknown as { __vue_app__: { config: { globalProperties: { $router: { push: (path: string) => Promise<void> } } } } }).__vue_app__.config.globalProperties.$router.push(target), path)
function countProbes(page: Page) {
  const probes: string[] = []
  page.on('request', (request) => { if (new URL(request.url()).pathname === '/api/v1/frameworks') probes.push(request.url()) })
  return probes
}

for (const [mode, links] of [['mixed', 1], ['off', 0]] as const) for (const width of [390, 767, 768, 1101, 1366]) {
  test(`keeps the law search in place over hydration at ${width}px with ${links ? '' : 'no '}frameworks`, async ({ page, context }) => {
    await fixture(context, mode)
    await page.setViewportSize({ width, height: 900 })
    const probes = countProbes(page)
    let release: () => void = () => {}
    const held = new Promise<void>((resolve) => { release = resolve })
    await page.route('**/_nuxt/**/*.js', async (route) => { await held; await route.fallback() })
    await page.route('**/_nuxt/*.js', async (route) => { await held; await route.fallback() })
    const measure = async () => {
      await page.evaluate(() => document.fonts.ready)
      return page.evaluate(() => Object.fromEntries(['.site-header', '.site-logo', '.search-box', '#search-query', '.search-mobile-chips', '.search-page', '.search-main > *'].map((selector) => {
        const { x, y, width, height } = document.querySelector(selector)!.getBoundingClientRect()
        return [selector, (selector === '.search-page' ? [x, y, width] : [x, y, width, height]).map(Math.round)]
      })))
    }
    await page.goto('/vn/search', { waitUntil: 'commit' })
    await expect(page.locator('#search-query')).toBeVisible()
    await expect(corpora(page)).toHaveCount(links)
    const before = await measure()
    expect(await page.evaluate(() => '__vue_app__' in document.querySelector('#__nuxt')!)).toBe(false)
    const facets = page.waitForResponse('**/api/v1/status')
    release()
    await facets
    await expect.poll(() => page.evaluate(() => '__vue_app__' in document.querySelector('#__nuxt')!)).toBe(true)
    await page.waitForTimeout(400)
    await expect(corpora(page)).toHaveCount(links)
    expect(await measure()).toEqual(before)
    expect(probes).toEqual([])
    const middle = ([, y, , height]: number[]) => y! + height! / 2
    if (width >= 768) expect(Math.abs(middle(before['.site-logo']!) - middle(before['.search-box']!))).toBeLessThan(8)
    if (!links) return
    const nav = (await corpora(page).boundingBox())!
    const [, top, , height] = before['.site-header']!
    if (width < 768) {
      expect(nav.y).toBeGreaterThan(top!)
      expect(nav.y + nav.height).toBeLessThanOrEqual(before['#search-query']![1]!)
      await page.locator('#search-query').focus()
      await page.keyboard.press('Shift+Tab')
      await expect(frameworks(page)).toBeFocused()
    } else {
      expect(nav.y).toBeGreaterThanOrEqual(top! + height!)
      expect(nav.y + nav.height).toBeLessThanOrEqual(before['.search-page']![1]!)
      await page.getByRole('main').focus()
      await page.keyboard.press('Tab')
      await expect(corpora(page).getByRole('link').first()).toBeFocused()
    }
  })
}

test('gives an account without frameworks the same header and no empty row', async ({ browser }) => {
  for (const width of [390, 768, 1366]) {
    const places = []
    for (const mode of ['mixed', 'off']) {
      const context = await browser.newContext({ viewport: { width, height: 900 }, baseURL: 'http://127.0.0.1:3031' })
      await fixture(context, mode)
      const page = await context.newPage()
      await page.goto('/vn/search')
      places.push(await page.evaluate(() => ({ header: document.querySelector('.site-header')!.getBoundingClientRect().bottom, page: document.querySelector('.search-page')!.getBoundingClientRect().top, padding: Number.parseFloat(getComputedStyle(document.querySelector('main')!).paddingTop) })))
      await context.close()
    }
    if (width >= 768) expect(places[0]!.header).toBe(places[1]!.header)
    expect(places[1]!.page - places[1]!.header).toBeCloseTo(places[1]!.padding, 0)
  }
})

test('keeps focus on a collection link when the layout crosses 768px', async ({ page, context }) => {
  await fixture(context, 'mixed')
  await page.setViewportSize({ width: 768, height: 900 })
  await page.goto('/vn/search')
  await page.waitForLoadState('load')
  await expect.poll(() => page.evaluate(() => '__vue_app__' in document.querySelector('#__nuxt')!)).toBe(true)
  await frameworks(page).focus()
  for (const width of [767, 768, 390, 1366]) {
    await page.setViewportSize({ width, height: 900 })
    await expect(corpora(page)).toHaveCount(1)
    await expect(frameworks(page)).toBeFocused()
  }
  await page.locator('#search-query').focus()
  await page.setViewportSize({ width: 390, height: 900 })
  await expect(page.locator('#search-query')).toBeFocused()
})

for (const mode of ['held', 'broken']) {
  test(`serves the law search without the links when the probe is ${mode}`, async ({ page, context }) => {
    await fixture(context, mode)
    const probes = countProbes(page)
    const started = Date.now()
    const response = await page.request.get('/vn/search')
    expect(response.status()).toBe(200)
    expect(Date.now() - started).toBeLessThan(2500)
    expect(await response.text()).toContain('id="search-query"')
    await page.goto('/vn/search')
    await expect(corpora(page)).toHaveCount(0)
    if (mode === 'held') await page.waitForTimeout(3200)
    await expect(corpora(page)).toHaveCount(0)
    await expect(page.locator('main').getByRole('alert')).toHaveCount(0)
    expect(probes).toEqual([])
  })
}

test('waits a moment for the probe in the browser and drops a late answer', async ({ page, context }) => {
  await fixture(context, 'mixed')
  await page.goto('/frameworks/search')
  await page.waitForLoadState('networkidle')
  let answer: () => void = () => {}
  const held = new Promise<void>((resolve) => { answer = resolve })
  await page.route('**/api/v1/frameworks', async (route) => { await held; await route.fulfill({ json: {} }).catch(() => {}) })
  await corpora(page).getByRole('link', { name: 'Văn bản pháp luật' }).click()
  await expect(page.locator('#search-query')).toBeVisible({ timeout: 2500 })
  await expect(corpora(page)).toHaveCount(0)
  answer()
  await page.waitForTimeout(300)
  await expect(corpora(page)).toHaveCount(0)
})

test('asks the server on a load, the browser on a navigation, and carries no query', async ({ page, context }) => {
  await fixture(context, 'mixed')
  const probes = countProbes(page)
  await page.goto('/vn/search')
  await expect(corpora(page)).toBeVisible()
  await page.reload()
  await expect(corpora(page)).toBeVisible()
  expect(probes).toEqual([])
  await page.locator('#search-query').fill('Synthetic private query')
  await frameworks(page).click()
  await expect(page).toHaveURL(/\/frameworks\/search$/)
  await expect(frameworks(page)).toHaveAttribute('aria-current', 'page')
  await expect(page.getByRole('heading', { name: 'Khung kiểm soát', exact: true })).toBeVisible()
  probes.length = 0
  await page.locator('form.fw-form input').fill('Synthetic private query')
  await corpora(page).getByRole('link', { name: 'Văn bản pháp luật' }).click()
  await expect(page).toHaveURL(/\/vn\/search$/)
  await expect(page.locator('#search-query')).toBeVisible()
  await expect(corpora(page)).toBeVisible()
  expect(probes).toHaveLength(1)
})

test('hides the links when frameworks are gone on the next visit', async ({ page, context }) => {
  await fixture(context, 'mixed')
  await page.goto('/vn/search')
  await expect(corpora(page)).toBeVisible()
  await page.waitForLoadState('load')
  await push(page, '/frameworks/search')
  await expect(page.getByRole('heading', { name: 'Khung kiểm soát', exact: true })).toBeVisible()
  await page.route('**/api/v1/frameworks', route => route.fulfill({ status: 404, json: { error: { code: 'not_found' } } }))
  await page.goBack()
  await expect(page.locator('#search-query')).toBeVisible()
  await expect(corpora(page)).toHaveCount(0)
})
