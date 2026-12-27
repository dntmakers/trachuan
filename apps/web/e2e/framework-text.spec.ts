import { expect, test, type BrowserContext, type Locator, type Page } from './test'
import { fulfillFrameworkFixture } from './framework-route'
import { hydrated } from './hydrated'

const marked = '/frameworks/fw-alpha/2.1/control?citation=Marked'
const children = '/frameworks/fw-alpha/2.1/control?citation=A+(1)%2F%23%25'
const plain = '/frameworks/fw-alpha/2.1/control?citation=Plain'
const command = '#!/usr/bin/env invented\n\ninvented --first \\\n    --second "<value> & more" \\\n    --third\n\n# done'
const policy = 'invented-policy:\n  first: 1\n\n  second: 2 \\\n  third: 3'
const code = 'Đoạn mã, cuộn ngang được'
const table = 'Bảng dạng chữ, cuộn ngang được'

test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/frameworks**', route => fulfillFrameworkFixture(route, page))
})
test.afterEach(async ({ page }) => { await page.unrouteAll({ behavior: 'wait' }) })
async function open(page: Page, context: BrowserContext, path: string, width: number, mode = 'full', height = 900) {
  await context.addCookies([
    { name: 'framework-fixture', value: mode, url: 'http://127.0.0.1:3031' },
    { name: 'account-fixture', value: '1', url: 'http://127.0.0.1:3031' },
  ])
  await page.setViewportSize({ width, height })
  await page.goto(path)
  await hydrated(page)
}
async function readAll(page: Page) {
  const more = page.getByRole('button', { name: 'Xem tiếp', exact: true })
  await more.click()
  await expect(page.locator('.fw-frame--literal code').last()).toContainText('second: 2')
  await more.click()
  await expect(more).toHaveCount(0)
}
const belowHeader = async (page: Page, target: Locator) => {
  const header = (await page.locator('.site-header').boundingBox())!
  return Math.round((await target.boundingBox())!.y - header.y - header.height)
}
const scrolled = (page: Page) => page.evaluate(() => Math.round(window.scrollY))
const push = (page: Page, path: string) => page.evaluate(target => (document.querySelector('#__nuxt') as unknown as { __vue_app__: { config: { globalProperties: { $router: { push: (path: string) => Promise<void> } } } } }).__vue_app__.config.globalProperties.$router.push(target), path)
const colour = (page: Page, name: string) => page.evaluate((token) => {
  const probe = document.body.appendChild(document.createElement('i'))
  probe.style.color = `var(--color-${token})`
  const value = getComputedStyle(probe).color
  probe.remove()
  return value
}, name)
const sideways = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)

for (const width of [320, 390, 768, 1366]) for (const colorScheme of ['light', 'dark'] as const) {
  test(`lays out every block at ${width}px in ${colorScheme} theme without a sideways page scroll`, async ({ page, context }) => {
    await page.emulateMedia({ colorScheme })
    await open(page, context, marked, width)
    expect(await sideways(page)).toBe(0)
    const muted = await colour(page, 'muted')
    expect(muted).not.toBe(await colour(page, 'ink'))
    await expect(page.locator('.fw-frame-head p')).toHaveCSS('color', muted)
    await readAll(page)
    expect(await sideways(page)).toBe(0)
    const looks = await page.evaluate(() => {
      const look = (selector: string) => {
        const element = document.querySelector(selector)!
        const style = getComputedStyle(element)
        return { size: style.fontSize, family: style.fontFamily.split(',')[0], ground: style.backgroundColor, radius: style.borderTopLeftRadius, border: style.borderTopWidth }
      }
      const colour = (name: string) => {
        const probe = document.body.appendChild(document.createElement('i'))
        probe.style.color = `var(--color-${name})`
        const value = getComputedStyle(probe).color
        probe.remove()
        return value
      }
      return { literal: look('.fw-frame--literal'), table: look('.fw-frame--table'), code: look('.fw-frame--literal code'), cells: look('.fw-frame--table pre'), label: look('.fw-text h3'), title: look('.fw-text h2'), prose: look('.fw-text > p'), mist: colour('mist'), page: colour('page') }
    })
    const phone = width < 768
    expect(looks.literal).toMatchObject({ ground: looks.mist, radius: '10px', border: '0px' })
    expect(looks.table).toMatchObject({ ground: looks.page, radius: '10px', border: '1px' })
    expect(looks.mist).not.toBe(looks.page)
    for (const mono of [looks.code, looks.cells]) expect(mono).toMatchObject({ size: '14px', family: 'RobotoMono' })
    for (const serif of [looks.label, looks.prose]) expect(serif).toMatchObject({ size: phone ? '16px' : '17px', family: 'NotoSerif' })
    expect(looks.title).toMatchObject({ size: phone ? '18px' : '20px', family: 'NotoSerif' })
    const gaps = await page.evaluate(() => {
      const items = Array.from(document.querySelectorAll('.fw-text > *'))
      const gap = (from: Element, to: Element) => Math.round(to.getBoundingClientRect().top - from.getBoundingClientRect().bottom)
      const label = items.findIndex(item => item.textContent === 'Description:')
      return { before: gap(items[label - 1]!, items[label]!), after: gap(items[label]!, items[label + 1]!), prose: gap(items[label + 1]!, items[label + 2]!) }
    })
    expect(gaps).toEqual({ before: 24, after: 8, prose: 12 })
    const targets = await page.locator('main .fw-parts a:visible, main .fw-parts summary:visible, main .fw-text button:visible').evaluateAll(items => items.map(item => item.getBoundingClientRect().height))
    expect(targets.length).toBeGreaterThan(3)
    expect(Math.min(...targets)).toBeGreaterThanOrEqual(44)
  })
}

test('keeps unmarked text as wrapping lines at 320px', async ({ page, context }) => {
  await open(page, context, plain, 320)
  expect(await sideways(page)).toBe(0)
  const lines = page.locator('.fw-text > *')
  await expect(lines).toHaveCount(5)
  expect(await lines.evaluateAll(items => items.map(item => item.tagName))).toEqual(['P', 'P', 'P', 'P', 'P'])
  expect(await lines.nth(3).evaluate(item => item.textContent)).toBe('    --other')
  expect((await lines.nth(1).boundingBox())!.y - (await lines.nth(0).boundingBox())!.y - (await lines.nth(0).boundingBox())!.height).toBeCloseTo(8, 0)
  await expect(page.locator('.fw-frame, main nav, .fw-text h2, .fw-text h3, .fw-text button')).toHaveCount(0)
})

test('shows no block of a reduced control', async ({ page, context }) => {
  await open(page, context, marked, 390, 'mixed')
  await expect(page.locator('.fw-withheld')).toBeVisible()
  await expect(page.locator('.fw-text, .fw-frame, .fw-parts')).toHaveCount(0)
})

test('copies a whole literal and offers a split one after its last part', async ({ page, context }) => {
  await page.addInitScript(() => {
    const copied: string[] = []
    Object.defineProperty(window, '__copied', { value: copied })
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: async (text: string) => { copied.push(text) } } })
  })
  const copied = () => page.evaluate(() => (window as unknown as { __copied: string[] }).__copied)
  await open(page, context, marked, 390)
  const frames = page.locator('.fw-frame--literal')
  const last = frames.last()
  await frames.first().getByRole('button', { name: 'Sao chép đoạn mã' }).click()
  expect(await copied()).toEqual([command])
  await expect(last.getByRole('button')).toHaveCount(0)
  await expect(last).toContainText('Đoạn này còn tiếp. Bấm "Xem tiếp".')
  const top = (await last.locator('pre').boundingBox())!.y - (await last.boundingBox())!.y
  await readAll(page)
  await expect(frames).toHaveCount(3)
  expect((await last.locator('pre').boundingBox())!.y - (await last.boundingBox())!.y).toBeCloseTo(top, 0)
  await last.getByRole('button', { name: 'Sao chép đoạn mã' }).click()
  expect(await copied()).toEqual([command, policy])
})

async function tabStops(page: Page) {
  await page.locator('h1').evaluate((heading) => { heading.setAttribute('tabindex', '-1'); heading.focus() })
  const stops: string[] = []
  for (;;) {
    await page.keyboard.press('Tab')
    const stop = await page.evaluate(() => {
      const active = document.activeElement
      return active?.closest('main') ? `${active.tagName} ${(document.getElementById(active.getAttribute('aria-labelledby') ?? '') ?? active).textContent!.trim()}` : ''
    })
    if (!stop) return stops
    stops.push(stop)
  }
}

test('scrolls a wide frame by keyboard and drops its tab stop when it fits', async ({ page, context }) => {
  await open(page, context, marked, 390)
  const frames = page.getByRole('group', { name: code })
  await expect(frames).toHaveCount(1)
  const frame = page.locator('.fw-frame--literal pre').nth(1)
  await expect(frame).toHaveAttribute('tabindex', '0')
  await frame.focus()
  await page.keyboard.press('ArrowRight')
  await expect.poll(() => frame.evaluate(element => element.scrollLeft)).toBeGreaterThan(0)
  expect(await sideways(page)).toBe(0)
  await readAll(page)
  await expect(page.getByRole('group', { name: table })).toHaveCount(1)
  const narrow = (await tabStops(page)).filter(stop => stop.startsWith('PRE'))
  expect(narrow).toEqual([`PRE ${code}`, `PRE ${table}`])
  await page.setViewportSize({ width: 1366, height: 900 })
  await expect(page.getByRole('group', { name: table })).toHaveCount(0)
  for (const attribute of ['tabindex', 'role', 'aria-labelledby']) expect(await page.locator('.fw-frame--table pre').first().getAttribute(attribute)).toBeNull()
  expect((await tabStops(page)).filter(stop => stop.startsWith('PRE'))).toEqual([`PRE ${code}`])
  await page.setViewportSize({ width: 390, height: 900 })
  await expect(page.getByRole('group', { name: table })).toHaveCount(1)
})

for (const colorScheme of ['light', 'dark'] as const) {
  test(`names a frame that scrolls in a line under it in ${colorScheme} theme`, async ({ page, context }) => {
    await page.emulateMedia({ colorScheme })
    await open(page, context, marked, 390)
    await readAll(page)
    const names = page.locator('.fw-frame-name')
    await expect(names).toHaveText([code, table])
    const muted = await colour(page, 'muted')
    for (const name of await names.all()) {
      await expect(name).toHaveCSS('color', muted)
      const places = await name.evaluate((line) => { const frame = line.previousElementSibling!; return { wide: frame.matches('.fw-frame'), gap: line.getBoundingClientRect().top - frame.getBoundingClientRect().bottom } })
      expect(places).toEqual({ wide: true, gap: 8 })
    }
    await page.setViewportSize({ width: 1366, height: 900 })
    await expect(names).toHaveText([code])
  })
}

for (const width of [320, 1366]) {
  test(`draws the focus ring outside a scrolling frame at ${width}px`, async ({ page, context }) => {
    await open(page, context, marked, width)
    await readAll(page)
    for (const [name, corners] of width === 320 ? [[code, '0px 0px 10px 10px'], [table, '10px']] as const : [[code, '0px 0px 10px 10px']] as const) {
      const frame = page.getByRole('group', { name })
      await frame.first().focus()
      await page.keyboard.press('ArrowRight')
      const ring = await frame.first().evaluate((element) => {
        const style = getComputedStyle(element)
        const box = element.getBoundingClientRect()
        const reach = parseFloat(style.outlineWidth) + parseFloat(style.outlineOffset)
        return { style: style.outlineStyle, offset: parseFloat(style.outlineOffset), corners: style.borderRadius, inside: box.left - reach >= 0 && box.right + reach <= document.documentElement.clientWidth }
      })
      expect(ring).toEqual({ style: 'solid', offset: 2, corners, inside: true })
      expect(await sideways(page)).toBe(0)
    }
  })
}

test('keeps keyboard focus on "Xem tiếp" and then moves it to the block that the last part completes', async ({ page, context }) => {
  await open(page, context, marked, 390)
  let answer: () => void = () => {}
  const held = new Promise<void>((resolve) => { answer = resolve })
  let calls = 0
  await page.route('**/api/v1/frameworks/controls/**', async (route) => { if (++calls === 1) await held; await route.fallback() })
  const more = page.getByRole('button', { name: 'Xem tiếp', exact: true })
  await more.focus()
  await page.keyboard.press('Enter')
  await expect(more).toHaveAttribute('aria-disabled', 'true')
  await expect(more).toBeFocused()
  await page.keyboard.press('Enter')
  answer()
  const last = page.locator('.fw-frame--literal').last()
  await expect(last).toContainText('second: 2')
  await expect(more).toBeFocused()
  expect(calls).toBe(1)
  await page.keyboard.press('Enter')
  await expect(more).toHaveCount(0)
  await expect(last).toContainText('third: 3')
  await expect(last).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(last.getByRole('button', { name: 'Sao chép đoạn mã' })).toBeFocused()
})

test('moves keyboard focus to the first item that "Xem tiếp" adds', async ({ page, context }) => {
  await open(page, context, children, 390)
  await page.getByRole('button', { name: 'Xem tiếp', exact: true }).focus()
  await page.keyboard.press('Enter')
  const added = page.locator('.fw-row', { hasText: 'Synthetic later child' })
  await expect(added).toBeFocused()
  await expect(added).toBeInViewport()
  await page.keyboard.press('Tab')
  await expect(page.getByRole('link', { name: 'Synthetic later child' })).toBeFocused()
})

for (const [kind, path, name] of [['control', marked, 'Marked'], ['version', '/frameworks/fw-alpha/2.1', 'fw-alpha 2.1']] as const) {
  test(`repeats a failed first read of a ${kind} and moves focus to the outcome`, async ({ page, context }) => {
    await open(page, context, path, 390, 'down')
    await expect(page.getByRole('heading', { level: 1 })).toHaveText(name)
    const retry = page.getByRole('button', { name: 'Thử lại', exact: true })
    await retry.focus()
    await page.keyboard.press('Enter')
    await expect(page.locator('main').getByRole('alert')).toBeFocused()
    await context.addCookies([{ name: 'framework-fixture', value: 'full', url: 'http://127.0.0.1:3031' }])
    await page.keyboard.press('Tab')
    await expect(retry).toBeFocused()
    await page.keyboard.press('Enter')
    await expect(page.locator('main').getByRole('alert')).toHaveCount(0)
    await expect(page.getByRole('heading', { level: 1 })).toBeFocused()
    await expect(retry).toHaveCount(0)
  })
}

test('repeats a failed reload without the expired continuation', async ({ page, context }) => {
  await open(page, context, marked, 390)
  const sent: string[] = []
  let failures = 1
  await page.route('**/api/v1/frameworks/controls/**', (route) => {
    const next = new URL(route.request().url()).searchParams.get('next') ?? ''
    sent.push(next)
    if (next) return route.fulfill({ status: 409, json: { error: { code: 'release_expired' } } })
    return failures-- > 0 ? route.fulfill({ status: 503, json: { error: { code: 'unavailable' } } }) : route.fallback()
  })
  await page.getByRole('button', { name: 'Xem tiếp', exact: true }).focus()
  await page.keyboard.press('Enter')
  const retry = page.getByRole('button', { name: 'Thử lại', exact: true })
  await expect(retry).toBeFocused()
  await expect(page.locator('.fw-frame--literal').first()).toBeVisible()
  await expect(page.getByText('Đoạn này còn tiếp')).toHaveCount(0)
  await page.keyboard.press('Enter')
  await expect(page.getByRole('heading', { level: 1 })).toBeFocused()
  await expect(page.locator('main').getByRole('status')).toHaveText('Dữ liệu đã được cập nhật; trang hiện lại từ đầu.')
  expect(sent).toEqual(['text-2', '', ''])
})

for (const width of [390, 1366]) {
  test(`keeps the mark columns aligned at ${width}px`, async ({ page, context }) => {
    await open(page, context, marked, width)
    await readAll(page)
    await page.evaluate(() => document.fonts.ready)
    expect(await page.evaluate(() => document.fonts.check('14px RobotoMono', 'IG 1'))).toBe(true)
    const shifts = await page.locator('.fw-frame--table .fw-frame-lines').first().evaluate((lines) => {
      const probe = document.createElement('span')
      probe.textContent = '0'.repeat(100)
      lines.parentElement!.append(probe)
      const cell = probe.getBoundingClientRect().width / 100
      probe.remove()
      const left = lines.getBoundingClientRect().left + parseFloat(getComputedStyle(lines).paddingLeft)
      const found: { mark: boolean, shift: number }[] = []
      const walker = document.createTreeWalker(lines, NodeFilter.SHOW_TEXT)
      let column = 0
      for (let node = walker.nextNode(); node; node = walker.nextNode()) {
        const mark = node.parentElement!.classList.contains('fw-mark')
        for (let index = 0; index < node.textContent!.length; index++) {
          const character = node.textContent![index]!
          if (character === '\n') { column = 0; continue }
          if (character !== ' ') {
            const range = document.createRange()
            range.setStart(node, index)
            range.setEnd(node, index + 1)
            const box = mark ? node.parentElement!.getBoundingClientRect() : range.getBoundingClientRect()
            found.push({ mark, shift: Math.abs(box.left - left - column * cell) })
          }
          column++
        }
      }
      return found
    })
    expect(shifts.filter(item => item.mark)).toHaveLength(7)
    expect(Math.max(...shifts.map(item => item.shift))).toBeLessThan(1)
  })
}

test('selects a table with its marks as plain aligned lines', async ({ page, context }) => {
  await open(page, context, marked, 1366)
  await readAll(page)
  const lines = page.locator('.fw-frame--table .fw-frame-lines').first()
  const selected = await lines.evaluate((element) => { getSelection()!.selectAllChildren(element); return getSelection()!.toString() })
  expect(selected).toBe(await lines.evaluate(element => element.textContent))
})

for (const width of [390, 768, 1366]) {
  test(`jumps to a part at ${width}px without a new read`, async ({ page, context }) => {
    await open(page, context, marked, width, 'full', 600)
    await readAll(page)
    const reads: string[] = []
    page.on('request', (request) => { if (new URL(request.url()).pathname.startsWith('/api/')) reads.push(request.url()) })
    const nav = page.getByRole('navigation', { name: 'Các phần của mục này' })
    if (width < 1024) {
      await expect(nav.getByRole('link')).toHaveCount(0)
      await nav.locator('summary').press('Enter')
    } else await expect(nav.locator('summary')).toBeHidden()
    await expect(nav.getByRole('link')).toHaveText(['Profile Applicability:', 'Description:', 'Audit:', 'Remediation:', 'CIS Controls:'])
    await nav.getByRole('link', { name: 'Audit:' }).focus()
    await page.evaluate(() => window.scrollTo(0, 40))
    await expect.poll(() => scrolled(page)).toBe(40)
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(`${marked}#phan-3`)
    const heading = page.getByRole('heading', { level: 3, name: 'Audit:' })
    await expect(heading).toHaveId('phan-3')
    await expect.poll(() => belowHeader(page, heading)).toBe(16)
    await expect(page.locator('.fw-frame--table').first()).toBeAttached()
    await page.keyboard.press('Tab')
    expect(await page.evaluate(() => document.activeElement!.closest('.fw-frame--literal') === document.querySelector('.fw-frame--literal'))).toBe(true)
    expect(reads).toEqual([])
    const jumped = await scrolled(page)
    await page.evaluate(() => window.scrollBy(0, 120))
    await expect.poll(() => scrolled(page)).toBe(jumped + 120)
    await page.goBack()
    await expect(page).toHaveURL(marked)
    await expect.poll(() => scrolled(page)).toBe(40)
    await page.goForward()
    await expect(page).toHaveURL(`${marked}#phan-3`)
    await expect.poll(() => scrolled(page)).toBe(jumped + 120)
    await nav.getByRole('link', { name: 'Audit:' }).press('Enter')
    await expect.poll(() => belowHeader(page, heading)).toBe(16)
    await expect(page.locator('.fw-frame--table').first()).toBeAttached()
    expect(reads).toEqual([])
  })
}

test('keeps a control reached with Shift+Tab clear of the site header', async ({ page, context }) => {
  await open(page, context, marked, 390)
  await page.getByRole('button', { name: 'Xem tiếp', exact: true }).focus()
  for (let press = 0; press < 3; press++) {
    await page.keyboard.press('Shift+Tab')
    await expect.poll(() => belowHeader(page, page.locator(':focus'))).toBeGreaterThanOrEqual(0)
  }
  await expect(page.locator('.fw-frame--literal').first().getByRole('button')).toBeFocused()
})

for (const width of [390, 768, 1366]) {
  test(`opens a part from its link and keeps the reading place after a reload at ${width}px`, async ({ page, context }) => {
    await open(page, context, `${marked}#phan-3`, width, 'full', 600)
    const heading = page.getByRole('heading', { level: 3, name: 'Audit:' })
    const measured = page.locator('main [style*="--site-header-height"]')
    await expect(measured).toBeAttached()
    await expect.poll(() => belowHeader(page, heading)).toBe(16)
    await page.reload()
    await hydrated(page)
    await expect(measured).toBeAttached()
    await expect.poll(() => belowHeader(page, heading)).toBe(16)
    await page.evaluate(() => window.scrollTo(0, 60))
    await expect.poll(() => page.evaluate(() => window.scrollY)).toBe(60)
    await page.reload()
    await hydrated(page)
    await expect(measured).toBeAttached()
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
    expect(await page.evaluate(() => window.scrollY)).toBe(60)
  })
}

test('opens a part reached from another page of the site', async ({ page, context }) => {
  await open(page, context, '/frameworks/fw-alpha/2.1', 768, 'full', 600)
  await push(page, `${marked}#phan-3`)
  await expect.poll(async () => await page.locator('#phan-3').count() ? belowHeader(page, page.locator('#phan-3')) : undefined).toBe(16)
})

test('opens a child at its top and returns to the place of the link', async ({ page, context }) => {
  await open(page, context, children, 390, 'full', 400)
  await page.getByRole('link', { name: 'Synthetic child' }).focus()
  const place = await scrolled(page)
  expect(place).toBeGreaterThan(0)
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/%25\.1$/)
  await expect.poll(() => scrolled(page)).toBe(0)
  await page.goBack()
  await expect(page).toHaveURL(/%25$/)
  await expect.poll(() => scrolled(page)).toBe(place)
  await page.goForward()
  await expect(page).toHaveURL(/%25\.1$/)
  await expect.poll(() => scrolled(page)).toBe(0)
})

test('keeps a linked part clear of a header that changes late, until the reader scrolls', async ({ page, context }) => {
  await open(page, context, `${marked}#phan-3`, 768, 'full', 600)
  const heading = page.locator('#phan-3')
  await expect.poll(() => belowHeader(page, heading)).toBe(16)
  const resize = (padding: number) => page.locator('.header-inner').evaluate((inner, size) => { inner.style.paddingBlock = `${size}px` }, padding)
  const height = async () => (await page.locator('.site-header').boundingBox())!.height
  for (const padding of [50, 4]) {
    const before = await height()
    await resize(padding)
    await expect.poll(height).not.toBe(before)
    await expect.poll(() => belowHeader(page, heading)).toBe(16)
  }
  const place = await scrolled(page)
  await page.mouse.move(400, 400)
  await page.mouse.wheel(0, 30)
  await expect.poll(() => scrolled(page)).toBe(place + 30)
  const before = await height()
  await resize(40)
  await expect.poll(height).not.toBe(before)
  await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
  expect(await belowHeader(page, heading)).toBeLessThan(0)
})
