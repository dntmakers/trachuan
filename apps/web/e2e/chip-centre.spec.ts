import { expect, test, type Page } from './test'

const topic = 'Chủ đề giả lập có tên rất dài để chữ trong nút phải xuống nhiều dòng trên màn hình điện thoại hẹp'
const unbroken = 'Chủ đề giả lập tên rộng'.replaceAll(' ', '\u00a0')
const names = [1, 2, 3, 4].map(lines => Array<string>(lines).fill(unbroken).join(' '))
const push = (page: Page, path: string) => page.evaluate(target => (document.querySelector('#__nuxt') as unknown as { __vue_app__: { config: { globalProperties: { $router: { push: (path: string) => Promise<void> } } } } }).__vue_app__.config.globalProperties.$router.push(target), path)
const chips = (page: Page) => page.evaluate(() => [...document.querySelectorAll('.chip, .reader-relation-chip')].filter(chip => chip.getClientRects().length).map((chip) => {
  const range = document.createRange()
  range.selectNodeContents(chip)
  const [text, box] = [range.getBoundingClientRect(), chip.getBoundingClientRect()]
  const style = getComputedStyle(chip)
  const border = Number.parseFloat(style.borderTopWidth)
  const radius = Math.min(Number.parseFloat(style.borderTopLeftRadius), box.height / 2, box.width / 2)
  const room = Math.min(...[...range.getClientRects()].map((line) => {
    const [x, y] = [Math.min(line.left - box.left, box.right - line.right), Math.min(line.top - box.top, box.bottom - line.bottom)]
    return x >= radius || y >= radius ? Math.min(x, y) - border : radius - border - Math.hypot(radius - x, radius - y)
  }))
  return { round: radius >= Math.min(box.height, box.width) / 2, room, name: `${chip.parentElement!.className} ${chip.textContent}`, off: Math.abs(text.top + text.bottom - box.top - box.bottom) / 2, lines: new Set([...range.getClientRects()].map(rect => Math.round(rect.top))).size, button: chip.tagName === 'BUTTON' }
}))
async function centred(page: Page, area: string, count = 1) {
  await page.evaluate(() => document.body.offsetWidth > 0 && document.fonts.ready.then(() => true))
  const measured = await chips(page)
  expect(measured.filter(chip => chip.name.includes(area)).length).toBeGreaterThanOrEqual(count)
  expect(measured.filter(chip => chip.off > 1)).toEqual([])
  expect(measured.filter(chip => chip.room < 0)).toEqual([])
  expect(measured.filter(chip => chip.lines === 1 && !chip.round)).toEqual([])
  return measured
}

for (const width of [390, 1366]) {
  test(`centres the text of every chip inside its border at ${width}px`, async ({ page }) => {
    await page.route('**/api/v1/me', route => route.fulfill({ json: { id: 1, email: 'test@example.invalid', created_at: '2099-01-01T00:00:00Z', csrf_token: 'fixture' } }))
    await page.route('**/api/v1/public/taxonomy**', route => route.fulfill({ json: { nodes: [{ code: '1', name: topic }] } }))
    await page.route('**/api/v1/search', route => route.fulfill({ json: { release: '20990101', abstain: false, hits: [{ handle: 'vn:vbpl:1#dieu-1', doc: 'vn:vbpl:1', citation: 'Điều 1', text: 'Nội dung giả lập', complete: true, nodes: ['1', '2'] }], nodes: { '1': { name: 'Chủ đề mẫu' }, '2': { name: 'Chủ đề giả lập' } }, documents: { 'vn:vbpl:1': { number: '1/2099', type: 'Luật', issuer: 'Cơ quan giả lập', title: 'Luật mẫu', status: { class: 'in_force', current: true }, text_source: 'source_tree', text_complete: true } } } }))
    await page.route('**/api/v1/documents/*', route => route.fulfill({ json: { release: '20990101', nodes: Object.fromEntries(names.map((name, index) => [String(index), { name }])), item: { complete: true, document: { number: '1/2099', title: 'Luật mẫu', nodes: ['0', '1', '2', '3'], status: { class: 'in_force', current: true }, text_source: 'none', text_complete: false, related: [{ dir: 'out', kind: 'cites', number: '1234/2099/NĐ-CP-BTC-NHNN-TTCP-BTTTT-BXD' }, { dir: 'out', kind: 'legal_basis', number: '2/2099' }, { dir: 'out', kind: 'legal_basis', number: '3/2099', key: 'vn:vbpl:3', in_release: true }], related_counts: { 'out:legal_basis': 9 } }, units: [{ kind: 'provision', anchor: 'dieu-1', label: 'Điều 1', text: 'Nội dung giả lập' }] } } }))
    await page.setViewportSize({ width: 1366, height: 900 })
    await page.goto('/')
    await expect(page.getByRole('link', { name: /account|tài khoản/i })).toBeVisible()
    await page.setViewportSize({ width, height: 900 })
    await centred(page, 'home-suggestions', 4)

    await push(page, '/vn/search')
    await expect(page.locator('.search-idle')).toBeVisible()
    await centred(page, 'search-idle', 4)
    if (width < 768) await page.locator('.search-mobile-chips button').first().click()
    await page.locator('.search-filters:visible').getByLabel(topic).check()
    const picked = await centred(page, 'node-selected')
    if (width < 768) {
      expect(picked.some(chip => chip.name.includes('node-selected') && chip.lines > 1)).toBe(true)
      await page.keyboard.press('Escape')
      const filters = await centred(page, 'search-mobile-chips', 3)
      expect(filters.some(chip => chip.name.includes('search-mobile-chips') && chip.lines > 1)).toBe(true)
    }
    await page.locator('#search-query').fill('Giả lập')
    await page.locator('.search-box').evaluate(form => (form as HTMLFormElement).requestSubmit())
    await expect(page.locator('.result-nodes .chip')).toHaveCount(2)
    await centred(page, 'result-nodes', 2)

    await push(page, '/vn/documents/vn:vbpl:1#dieu-1')
    await expect(page.locator('.reader-relations button')).toBeVisible()
    const reader = await centred(page, 'reader-chips', 4)
    expect(reader.filter(chip => /^ (?:[23]\/2099|\+7)$/.test(chip.name)).map(chip => chip.button)).toEqual([false, false, true])
    if (width === 1366) {
      expect(reader.filter(chip => chip.name.includes('reader-chips')).map(chip => chip.lines)).toEqual([1, 2, 3, 4])
      expect(reader.find(chip => chip.name.includes('1234/2099'))!.lines).toBe(2)
    }
  })
}
