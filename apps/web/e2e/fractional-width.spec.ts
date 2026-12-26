import { expect, test } from './test'
import { fulfillFrameworkFixture } from './framework-route'

test.use({ deviceScaleFactor: 1.5, launchOptions: { args: ['--force-device-scale-factor=1.5'] } })
test.afterEach(async ({ page }) => { await page.unrouteAll({ behavior: 'wait' }) })

test('shows one collection row and a full query field between 767px and 768px', async ({ page, context }) => {
  await context.addCookies([['framework-fixture', 'mixed'], ['account-fixture', '1']].map(([name, value]) => ({ name: name!, value: value!, url: 'http://127.0.0.1:3031' })))
  await page.route('**/api/v1/frameworks**', route => fulfillFrameworkFixture(route, page))
  await page.route('**/fractional-frame', route => route.fulfill({ contentType: 'text/html', body: '<!doctype html><body style="margin:0"><iframe src="/vn/search" style="display:block;border:0;width:767.3334px;height:800px"></iframe>' }))
  await page.route('**/vn/search', async (route) => {
    const response = await route.fetch()
    const headers = Object.fromEntries(Object.entries(response.headers()).filter(([name]) => !/^(?:content-security-policy|x-frame-options|cross-origin-.*)$/.test(name)))
    await route.fulfill({ response, headers })
  })
  await page.goto('/fractional-frame')
  const frame = page.frameLocator('iframe')
  await expect(frame.locator('#search-query')).toBeVisible()
  const seen = await frame.locator('body').evaluate(() => ({
    between: matchMedia('(min-width: 767.1px) and (max-width: 767.9px)').matches,
    rows: [...document.querySelectorAll('.fw-corpus')].filter(nav => nav.getClientRects().length).length,
    query: document.querySelector('#search-query')!.getBoundingClientRect().width,
  }))
  expect(seen).toMatchObject({ between: true, rows: 1 })
  expect(seen.query).toBeGreaterThan(400)
})
