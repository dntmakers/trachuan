// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import type { components } from '@trachuan/schema/gen/openapi'
import { computed, defineComponent, h, onBeforeUnmount, onUnmounted, ref, Suspense } from 'vue'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import FrameworkRead from '../app/components/FrameworkRead.vue'
import FrameworkUnits from '../app/components/FrameworkUnits.vue'

type Unit = components['schemas']['FrameworkReadUnit']
const handle = 'fw:fw-alpha:2.1#A'
const head = (withheld = false): Unit => ({ kind: 'head', head: { handle, citation: 'A', kind: 'control', access: 'licensed', text_withheld: withheld } })
const body = (format: Unit['format'], text: string, rest: Partial<Unit> = {}): Unit => ({ kind: 'body', ...(format ? { format } : {}), text, ...rest })
const label = (text: string) => body('label', text)
const blocks = '.fw-text'

function stub(language: 'vi' | 'en' = 'vi') {
  vi.stubGlobal('useState', () => ref(language))
  vi.stubGlobal('ref', ref)
  vi.stubGlobal('computed', computed)
  vi.stubGlobal('onUnmounted', onUnmounted)
}
function units(list: Unit[], language: 'vi' | 'en' = 'vi') {
  stub(language)
  return mount(FrameworkUnits, { props: { handle, units: list }, global: { stubs: { NuxtLink: true } } })
}
type Reply = { units: Unit[], next?: string, error?: string } | { call: string }
const reply = (page: Reply) => 'call' in page
  ? { error: { error: { code: page.call } }, response: { status: 503 } }
  : { data: { release: '20990101', items: [{ complete: true, ...page }] }, response: { status: 200 } }
async function read(pages: Reply[], language: 'vi' | 'en' = 'vi') {
  stub(language)
  vi.stubGlobal('onBeforeUnmount', onBeforeUnmount)
  vi.stubGlobal('useAsyncData', async (_key: string, callback: () => Promise<unknown>) => ({ data: ref(await callback()), clear: vi.fn() }))
  vi.stubGlobal('useFrameworkPage', () => ({ language: ref(language), notFound: vi.fn(), api: { client: { GET: async () => reply(pages.shift()!) } } }))
  const root = defineComponent({ render: () => h(Suspense, null, { default: () => h(FrameworkRead, { handle, kind: 'control' }) }) })
  const wrapper = mount(root, { global: { components: { FrameworkUnits }, stubs: { NuxtLink: true } } })
  await flushPromises()
  return wrapper
}
const more = async (wrapper: Awaited<ReturnType<typeof read>>) => {
  await wrapper.get('button.btn').trigger('click')
  await flushPromises()
}
const writeText = vi.fn()
beforeEach(() => {
  writeText.mockReset().mockResolvedValue(undefined)
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
})
afterEach(() => vi.unstubAllGlobals())

it('gives every kind of unit its own element', () => {
  const wrapper = units([
    head(),
    { kind: 'title_original', text: 'Invented title' },
    label('Invented label:'),
    body('text', 'Invented prose.'),
    body('literal', 'invented --flag'),
    body('table', 'One  Two'),
    { kind: 'note', text: 'Invented note.' },
    { kind: 'table', text: 'Three  Four' },
  ])
  expect(wrapper.findAll(`${blocks} > *`).map(item => item.element.tagName)).toEqual(['H2', 'H3', 'P', 'DIV', 'DIV', 'P', 'DIV'])
  expect(wrapper.get('h2').text()).toBe('Invented title')
  expect(wrapper.get('h3').text()).toBe('Invented label:')
  expect(wrapper.findAll(`${blocks} > p`).map(item => item.text())).toEqual(['Invented prose.', 'Invented note.'])
  expect(wrapper.findAll('pre').map(item => item.text())).toEqual(['invented --flag', 'One  Two', 'Three  Four'])
  expect(wrapper.findAll('pre code').map(item => item.text())).toEqual(['invented --flag'])
  expect(wrapper.findAll('.ghost-button')).toHaveLength(1)
  expect(wrapper.get('.fw-frame--literal .ghost-button').text()).toBe('Sao chép đoạn mã')
  expect(wrapper.findAll('.fw-frame--table')).toHaveLength(2)
})

it('never reads a kind from the look of an unmarked line', () => {
  const lines = ['# invented --flag \\', 'Invented label:', 'One    Two    Three', '    $ sudo invented', '| a | b |']
  const wrapper = units([head(), ...lines.map(line => body(undefined, line))])
  const shown = wrapper.findAll(`${blocks} > *`)
  expect(shown.map(item => item.element.tagName)).toEqual(lines.map(() => 'P'))
  expect(shown.map(item => item.element.textContent)).toEqual(lines)
  expect(shown.every(item => item.classes().includes('fw-text-line'))).toBe(true)
  expect(wrapper.find('h2, h3, pre, code, .fw-frame, .ghost-button, nav').exists()).toBe(false)
})

it('never reads a kind from the look of a marked paragraph', () => {
  const wrapper = units([head(), body('text', 'Audit:'), body('text', '# invented --flag')])
  expect(wrapper.findAll(`${blocks} > *`).map(item => item.element.tagName)).toEqual(['P', 'P'])
  expect(wrapper.find('.fw-text-line').exists()).toBe(false)
})

it('copies a literal exactly as served', async () => {
  const text = '# invented --first \\\n    --second  \\\n\n\n\tkey: "<ệ> & \u25CF"  \n  last \\'
  const wrapper = units([head(), body('literal', text)])
  expect(wrapper.get('pre code').element.textContent).toBe(text)
  await wrapper.get('.ghost-button').trigger('click')
  expect(writeText.mock.calls).toEqual([[text]])
})

it.each([
  ['vi', 'Đoạn này còn tiếp. Bấm "Xem tiếp".', 'Sao chép đoạn mã'],
  ['en', 'This block continues. Select "Show more".', 'Copy code'],
] as const)('offers a split literal for copying only when its last part is there in %s', async (language, rest, copy) => {
  const parts = ['invented --first \\\n', '  --second \\\n\n', '  --third']
  const wrapper = await read(parts.map((text, index) => ({ units: [...(index ? [] : [head()]), body('literal', text, { part: index + 1, parts: 3 })], ...(index < 2 ? { next: `next-${index}` } : {}) })), language)
  for (const shown of [1, 2]) {
    expect(wrapper.findAll('pre')).toHaveLength(1)
    expect(wrapper.get('pre').element.textContent).toBe(parts.slice(0, shown).join(''))
    expect(wrapper.find('.ghost-button').exists()).toBe(false)
    expect(wrapper.get('.fw-frame').text()).toContain(rest)
    await more(wrapper)
  }
  expect(wrapper.findAll('pre')).toHaveLength(1)
  expect(wrapper.text()).not.toContain(rest)
  expect(wrapper.get('.ghost-button').text()).toBe(copy)
  await wrapper.get('.ghost-button').trigger('click')
  expect(writeText.mock.calls).toEqual([[parts.join('')]])
})

it('says that a split table continues and never offers to copy it', async () => {
  const wrapper = await read([
    { units: [head(), body('table', 'One  Two\n', { part: 1, parts: 2 })], next: 'next-a' },
    { units: [body('table', 'Three  Four', { part: 2, parts: 2 })] },
  ])
  expect(wrapper.get('.fw-frame').text()).toContain('Đoạn này còn tiếp. Bấm "Xem tiếp".')
  await more(wrapper)
  expect(wrapper.get('pre').element.textContent).toBe('One  Two\nThree  Four')
  expect(wrapper.text()).not.toContain('Đoạn này còn tiếp')
  expect(wrapper.find('.ghost-button').exists()).toBe(false)
})

it('neither copies nor points to a button when the rest of a block cannot be read', async () => {
  const wrapper = await read([{ units: [head(), body('literal', 'invented \\\n', { part: 1, parts: 2 })], error: 'unit_too_large' }])
  expect(wrapper.get('pre').element.textContent).toBe('invented \\\n')
  expect(wrapper.find('button').exists()).toBe(false)
  expect(wrapper.text()).not.toContain('Đoạn này còn tiếp')
})

it('points to "Xem tiếp" only while the button has that name', async () => {
  const wrapper = await read([
    { units: [head(), body('literal', 'invented \\\n', { part: 1, parts: 2 })], next: 'next-a' },
    { call: 'unavailable' },
    { units: [body('literal', '  --rest', { part: 2, parts: 2 })] },
  ])
  await more(wrapper)
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.get('button.btn').text()).toBe('Thử lại')
  expect(wrapper.text()).not.toContain('Đoạn này còn tiếp')
  expect(wrapper.find('.ghost-button').exists()).toBe(false)
  await more(wrapper)
  expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  expect(wrapper.get('pre').element.textContent).toBe('invented \\\n  --rest')
  expect(wrapper.find('.ghost-button').exists()).toBe(true)
})

it('does not offer a literal with a missing middle part for copying', () => {
  const wrapper = units([head(), body('literal', 'a', { part: 1, parts: 3 }), body('literal', 'c', { part: 3, parts: 3 })])
  expect(wrapper.find('.ghost-button').exists()).toBe(false)
})

it.each([
  ['after the head', []],
  ['after a paragraph', [body('text', 'Run:')]],
  ['after a whole literal', [body('literal', 'invented')]],
  ['after a whole split literal', [body('literal', 'in', { part: 1, parts: 2 }), body('literal', 'vented', { part: 2, parts: 2 })]],
  ['after the first part of a longer literal', [body('literal', 'invented', { part: 1, parts: 3 })]],
  ['after the first part of a table', [body('table', 'invented', { part: 1, parts: 2 })]],
] as const)('keeps a part without its first part to itself and never offers it for copying %s', (_where, before) => {
  const wrapper = units([head(), ...before, body('literal', '  --rest', { part: 2, parts: 2 })])
  const texts = wrapper.findAll(`${blocks} > *`).map(item => item.element.querySelector('pre')?.textContent ?? item.element.textContent)
  expect(texts.at(-1)).toBe('  --rest')
  expect(texts.slice(0, -1).join('')).toBe(before.map(unit => unit.text).join(''))
  expect(wrapper.findAll('.fw-frame').at(-1)!.find('.ghost-button').exists()).toBe(false)
})

it('keeps neighbouring blocks of one kind apart', () => {
  const wrapper = units([head(), body('literal', 'one'), body('literal', 'two', { part: 1, parts: 2 }), body('literal', ' more', { part: 2, parts: 2 }), body('literal', 'three')])
  expect(wrapper.findAll('pre').map(item => item.text())).toEqual(['one', 'two more', 'three'])
  expect(wrapper.findAll('.ghost-button')).toHaveLength(3)
})

it('shows a reduced control without a frame, a heading of the text, a copy button or a parts list', () => {
  const wrapper = units([head(true)])
  expect(wrapper.find('h2, h3, pre, .fw-frame, .ghost-button, nav, .fw-text').exists()).toBe(false)
})

it.each([
  ['vi', 'Các phần của mục này'],
  ['en', 'Parts of this item'],
] as const)('lists three labels by their place in %s', (language, name) => {
  const names = ['Mô tả & <b>:', 'Audit:', 'Audit:']
  const wrapper = units([head(), ...names.flatMap(text => [label(text), body('text', 'Invented prose.')])], language)
  const nav = wrapper.get('nav')
  expect(nav.attributes('aria-label')).toBe(name)
  expect(nav.get('details').attributes('open')).toBeUndefined()
  expect(nav.get('summary').text()).toBe(name)
  for (const list of nav.findAll('ul')) {
    expect(list.findAll('a').map(link => link.element.textContent)).toEqual(names)
    expect(list.findAll('a').map(link => link.attributes('href'))).toEqual(['#phan-1', '#phan-2', '#phan-3'])
  }
  expect(wrapper.findAll('h3').map(item => item.attributes('id'))).toEqual(['phan-1', 'phan-2', 'phan-3'])
  expect(wrapper.html().indexOf('<nav')).toBeLessThan(wrapper.html().indexOf('<h3'))
})

it('opens a part through the router and leaves a modified click to the browser', async () => {
  stub()
  const push = vi.fn(async () => {})
  const query = { citation: 'A' }
  const wrapper = mount(FrameworkUnits, { attachTo: document.body, props: { handle, units: [head(), label('One:'), label('Two:'), label('Three:')] }, global: { stubs: { NuxtLink: true }, mocks: { $router: { push }, $route: { query } } } })
  const link = wrapper.get('nav ul').findAll('a')[1]!.element
  const click = (init: MouseEventInit = {}) => { const event = new MouseEvent('click', { bubbles: true, cancelable: true, ...init }); link.dispatchEvent(event); return event.defaultPrevented }
  expect(click({ ctrlKey: true })).toBe(false)
  expect(push).not.toHaveBeenCalled()
  expect(click()).toBe(true)
  await flushPromises()
  expect(push.mock.calls).toEqual([[{ query, hash: '#phan-2' }]])
  expect(document.activeElement?.id).toBe('phan-2')
  wrapper.unmount()
})

it('lists no parts for two labels or for text without marks', () => {
  expect(units([head(), label('One:'), label('Two:')]).find('nav').exists()).toBe(false)
  expect(units([head(), ...['One:', 'Two:', 'Three:'].map(text => body(undefined, text))]).find('nav').exists()).toBe(false)
})

it('adds the labels that arrive with "Xem tiếp" to the parts', async () => {
  const wrapper = await read([
    { units: [head(), label('One:'), label('Two:')], next: 'next-a' },
    { units: [label('Three:'), label('Four:')] },
  ])
  expect(wrapper.find('nav').exists()).toBe(false)
  await more(wrapper)
  expect(wrapper.get('nav ul').findAll('a').map(link => link.text())).toEqual(['One:', 'Two:', 'Three:', 'Four:'])
  expect(wrapper.findAll('h3').map(item => item.attributes('id'))).toEqual(['phan-1', 'phan-2', 'phan-3', 'phan-4'])
})
