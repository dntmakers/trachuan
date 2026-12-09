import { expect, test, type Page } from './test'
import { checkActionGeometry, checkControls } from './control-checks'

async function navigate(page: Page, path: string) {
  await page.evaluate(path => (document.querySelector('#__nuxt') as unknown as { __vue_app__: { config: { globalProperties: { $router: { push: (path: string) => Promise<void> } } } } }).__vue_app__.config.globalProperties.$router.push(path), path)
}

async function shapes(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  const buttons = page.locator('.search-header button:visible, .search-page button:visible, .reader-main button:visible')
  expect(await buttons.count()).toBeGreaterThan(0)
  for (const button of await buttons.all()) {
    const box = await button.boundingBox()
    expect(box!.height).toBeGreaterThanOrEqual(44)
    if (!await button.evaluate(el => el.classList.contains('ghost-button'))) expect(parseFloat(await button.evaluate(el => getComputedStyle(el).borderTopLeftRadius))).toBeGreaterThanOrEqual(box!.height / 2)
  }
  for (const chip of await page.locator('.chip:visible, .reader-relation-chip:visible').all()) {
    const box = await chip.boundingBox()
    expect(box!.height).toBeGreaterThanOrEqual(24)
    expect(parseFloat(await chip.evaluate(el => getComputedStyle(el).borderTopLeftRadius))).toBeGreaterThanOrEqual(box!.height / 2)
  }
}

const documentNumber = '1234/2099/NĐ-CP-BTC-NHNN-TTCP'
const articleHeading = 'Quy định về trách nhiệm phối hợp và tổ chức thực hiện công tác quản lý, giám sát, bảo vệ thông tin và quyền lợi của người tham gia hoạt động trực tuyến'

for (const colorScheme of ['light', 'dark'] as const) {
  for (const width of [320, 360, 390, 768, 1024, 1366]) {
    test(`dense screens at ${width} in ${colorScheme}`, async ({ page }) => {
      await page.setViewportSize({ width: 1366, height: 900 })
      await page.emulateMedia({ colorScheme })
      await page.route('**/api/v1/me', route => route.fulfill({ json: { id: 1, email: 'test@example.invalid', csrf_token: 'fixture' } }))
      let taxonomyFailed = true
      await page.route('**/api/v1/public/taxonomy**', route => taxonomyFailed ? route.fulfill({ status: 503 }) : route.fulfill({ json: { nodes: [{ code: '1', name: 'Fixture topic' }] } }))
      await page.route('**/api/v1/search', route => route.fulfill({ json: { release: '20990101', abstain: false, hits: [{ handle: 'vn:vbpl:1#dieu-1', doc: 'vn:vbpl:1', citation: 'Điều 1', text: 'Fixture law line one\nFixture law line two\nFixture law line three', complete: true, nodes: ['1'] }], nodes: { '1': { name: 'Fixture topic' } }, documents: { 'vn:vbpl:1': { number: documentNumber, type: 'Luật', issuer: 'Fixture issuer', title: 'Fixture law', status: { class: 'partial', current: true }, text_source: 'source_tree', text_complete: true, source_url: 'https://vbpl.vn/fixture' } } } }))
      await page.route('**/api/v1/documents/*', route => route.fulfill({ json: { release: '20990101', item: { complete: true, document: { number: documentNumber, title: 'Fixture law', status: { class: 'in_force', current: true }, text_source: 'none', text_complete: false, related: [{ dir: 'out', kind: 'legal_basis', number: '2/2099' }] }, units: [{ kind: 'provision', anchor: 'dieu-1', label: 'Điều 1', heading: articleHeading, text: 'Fixture law' }] } } }))
      await page.goto('/')
      await expect(page.getByRole('link', { name: /account|tài khoản/i })).toBeVisible()
      await page.setViewportSize({ width, height: 900 })
      await navigate(page, '/vn/search')
      await expect(page.locator('.search-idle')).toBeVisible()
      const example = page.locator('.search-idle .nowrap')
      await expect(example).toHaveText(/^\d+\/\d{4}\//)
      expect(await example.evaluate(el => { const range = document.createRange(); range.selectNodeContents(el); return range.getClientRects().length })).toBe(1)
      await shapes(page)
      if (width < 768) await page.locator('.search-mobile-chips button').first().click()
      const retry = page.locator('.search-filters:visible .node-picker .filter-error button').first()
      await expect(retry).toBeVisible()
      await expect(retry).toHaveCSS('text-decoration-line', 'underline')
      await expect(retry).toHaveCSS('text-underline-offset', '3px')
      await shapes(page)
      taxonomyFailed = false
      await retry.click()
      await expect(page.locator('.search-filters:visible').getByText('Fixture topic')).toBeVisible()
      await expect(page.locator('.search-filters:visible label:has(input[type=checkbox])').first()).toHaveCSS('gap', '8px')
      if (width < 768) await page.keyboard.press('Escape')
      await page.locator('#search-query').fill('Fixture')
      await page.locator('.search-box').evaluate(form => (form as HTMLFormElement).requestSubmit())
      await expect(page.locator('.result-card .stamp')).toBeVisible()
      await expect(page.locator('.result-card .chip')).toBeVisible()
      await expect(page.locator('.result-card')).toHaveCSS('border-top-left-radius', '16px')
      await expect(page.locator('.result-card-body h2')).toHaveCSS('font-family', /NotoSerif/)
      await expect(page.locator('.result-title')).toHaveCSS('font-family', /NotoSerif/)
      await checkControls(page.locator('.result-card').first())
      const source = page.locator('.result-source a')
      await expect(source).toBeVisible()
      const [sourceBox, iconBox] = await Promise.all([source.boundingBox(), source.locator('svg').boundingBox()])
      expect(iconBox!.y + iconBox!.height).toBeLessThanOrEqual(sourceBox!.y + sourceBox!.height + 1)
      expect(iconBox!.x).toBeGreaterThan(sourceBox!.x)
      expect(sourceBox!.height).toBeGreaterThanOrEqual(44)
      const head = page.locator('.result-card-head')
      const statusBox = (await head.locator('.result-status').boundingBox())!
      const actionsBox = (await head.locator('.result-actions').boundingBox())!
      if (width < 1200) expect(actionsBox.y).toBeGreaterThanOrEqual(statusBox.y + statusBox.height)
      else {
        expect(actionsBox.y).toBeLessThan(statusBox.y + statusBox.height)
        expect(actionsBox.y + actionsBox.height).toBeGreaterThan(statusBox.y)
      }
      for (const action of await page.locator('.result-card').first().locator('.result-actions a, .result-actions button').all()) expect(await action.evaluate(el => { const walker = document.createTreeWalker(el, NodeFilter.SHOW_TEXT); const tops = new Set<number>(); for (let node = walker.nextNode(); node; node = walker.nextNode()) { if (!node.textContent?.trim()) continue; const range = document.createRange(); range.selectNodeContents(node); for (const rect of range.getClientRects()) tops.add(Math.round(rect.top)) } return tops.size })).toBe(1)
      const resultNumber = head.locator('.result-number')
      await expect(resultNumber).toHaveText(documentNumber)
      await expect(resultNumber).not.toHaveCSS('text-overflow', 'ellipsis')
      expect(await resultNumber.evaluate(el => el.scrollWidth)).toBe(await resultNumber.evaluate(el => el.clientWidth))
      if (width >= 1200) expect(await resultNumber.evaluate(el => { const range = document.createRange(); range.selectNodeContents(el); return range.getClientRects().length })).toBe(1)
      const fontSizes = await page.locator('.result-card').evaluate((card) => {
        const walker = document.createTreeWalker(card, NodeFilter.SHOW_TEXT)
        const sizes: number[] = []
        while (walker.nextNode()) {
          const node = walker.currentNode
          const parent = node.parentElement!
          if (node.textContent?.trim() && parent.getClientRects().length) sizes.push(parseFloat(getComputedStyle(parent).fontSize))
        }
        return sizes
      })
      expect(fontSizes.length).toBeGreaterThan(0)
      for (const size of fontSizes) expect(size).toBeGreaterThanOrEqual(12)
      await expect(page.locator('.result-card-footer')).toHaveCount(0)
      for (const area of await page.locator('.result-card-head, .result-card-body, .result-nodes').all()) await expect(area).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)')
      for (const action of await head.locator('.result-actions a, .result-actions button').all()) {
        expect((await action.boundingBox())!.height).toBeGreaterThanOrEqual(44)
        await expect(action).toHaveCSS('text-decoration-line', await action.evaluate(el => el.tagName === 'A' ? 'underline' : 'none'))
        await expect(action).toHaveCSS('font-size', '13px')
      }
      if (width === 1366) {
        const text = page.locator('.result-text')
        expect((await text.boundingBox())!.height / parseFloat(await text.evaluate(el => getComputedStyle(el).lineHeight))).toBeCloseTo(3, 0)
        expect((await page.locator('.result-card').boundingBox())!.height).toBeLessThanOrEqual(220)
      }
      if ([320, 390, 1366].includes(width)) await checkActionGeometry(page.locator('.result-card').first(), width, true)
      await shapes(page)
      await page.locator('#search-query').focus()
      await page.keyboard.press('Tab')
      await expect(page.locator('.search-box button')).toBeFocused()
      await expect(page.locator('.search-box button')).toHaveCSS('outline-style', 'solid')
      await navigate(page, '/vn/documents/vn:vbpl:1#dieu-1')
      const target = page.locator('.reader-unit-target')
      await expect(target.locator('.reader-target-heading')).toHaveCSS('background-color', colorScheme === 'light' ? 'rgb(241, 244, 250)' : 'rgb(19, 26, 46)')
      await expect(target).toHaveCSS('border-left-width', '3px')
      await expect(target).toHaveCSS('border-left-color', colorScheme === 'light' ? 'rgb(30, 58, 138)' : 'rgb(157, 180, 245)')
      await expect(page.locator('.reader-card').first()).toHaveCSS('border-top-left-radius', '16px')
      await expect(page.locator('.reader-relation-chip').first()).toBeVisible()
      const heading = page.locator('.reader-unit-target h2')
      const number = page.locator('.reader-identity-line .num')
      await expect(heading).toContainText(articleHeading)
      await expect(number).toHaveText(documentNumber)
      for (const [element, container, wraps] of [[heading, '.reader-content', width === 320], [number, '.reader-identity-inner', false]] as const) {
        const geometry = await element.evaluate((el, selector) => {
          const parent = el.closest(selector)!.getBoundingClientRect()
          const range = document.createRange()
          range.selectNodeContents(el)
          const lines = Array.from(range.getClientRects(), rect => ({ left: rect.left, right: rect.right, width: rect.width }))
          return { left: parent.left, right: parent.right, lines }
        }, container)
        expect(geometry.lines.length).toBeGreaterThanOrEqual(wraps ? 2 : 1)
        for (const line of geometry.lines) {
          expect(line.width).toBeGreaterThan(0)
          expect(line.left).toBeGreaterThanOrEqual(geometry.left - 1)
          expect(line.right).toBeLessThanOrEqual(geometry.right + 1)
        }
      }
      await shapes(page)
    })
  }
}

for (const colorScheme of ['light', 'dark'] as const) {
  for (const width of [320, 390, 1366]) {
    test(`result toggle and missing source at ${width} in ${colorScheme}`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 })
      await page.emulateMedia({ colorScheme })
      await page.route('**/api/v1/search', route => route.fulfill({ json: { release: '20990101', abstain: false, hits: [{ handle: 'vn:vbpl:1#dieu-1', doc: 'vn:vbpl:1', citation: 'Điều 1', text: 'Fixture text\n'.repeat(12), complete: true }], documents: { 'vn:vbpl:1': { number: '1/2099', title: 'Fixture law', status: { class: 'in_force', current: true }, text_source: 'source_tree', text_complete: true, source_url: 'http://example.invalid/fixture' } } } }))
      await page.route('**/api/v1/me', route => route.fulfill({ json: { id: 1, email: 'test@example.invalid', csrf_token: 'fixture' } }))
      await page.goto('/')
      await page.waitForFunction(() => Boolean((document.querySelector('#__nuxt') as unknown as { __vue_app__?: unknown } | null)?.__vue_app__))
      await navigate(page, '/vn/search')
      await page.locator('#search-query').fill('Fixture')
      await page.locator('.search-box').evaluate(form => (form as HTMLFormElement).requestSubmit())
      const card = page.locator('.result-card').first()
      await expect(card.locator('.result-source')).toHaveCount(0)
      const toggle = card.locator('.result-toggle')
      await expect(toggle).toHaveAttribute('aria-expanded', 'false')
      await expect(toggle.locator('svg path')).toHaveAttribute('d', 'm3 6 5 5 5-5')
      await expect(toggle).toHaveCSS('border-top-width', '0px')
      await expect(toggle).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)')
      await toggle.click()
      await expect(toggle).toHaveAttribute('aria-expanded', 'true')
      await expect(toggle.locator('svg path')).toHaveAttribute('d', 'm3 10 5-5 5 5')
      await checkControls(card)
    })
  }
}
