// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { computed, defineComponent, h, onBeforeUnmount, onUnmounted, ref, Suspense } from 'vue'
import { afterEach, expect, it, vi } from 'vitest'
import FrameworkRead from '../app/components/FrameworkRead.vue'
import FrameworkUnits from '../app/components/FrameworkUnits.vue'
import { frameworkCallError, frameworkItemError } from '../app/utils/framework-read'

const version = 'fw:fw-alpha:2.1'
const control = `${version}#A%20(1)`
const head = { kind: 'head', head: { handle: control, citation: 'A (1)', kind: 'control', title: 'Synthetic title', access: 'free', text_withheld: false } }
const body = (text: string) => ({ kind: 'body', text })
const page = (item: unknown, release = '20990101') => ({ data: { release, items: [item] }, response: { status: 200 } })
const failure = (code: string, status = 503, headers = {}) => ({ error: { error: { code } }, response: { status, headers: new Headers(headers) } })
function setup(replies: unknown[], options: { handle?: string, kind?: 'version' | 'control', stored?: unknown, attachTo?: HTMLElement } = {}) {
  const queries: unknown[] = []
  const keys: string[] = []
  const clear = vi.fn()
  vi.stubGlobal('computed', computed)
  vi.stubGlobal('ref', ref)
  vi.stubGlobal('onBeforeUnmount', onBeforeUnmount)
  vi.stubGlobal('onUnmounted', onUnmounted)
  vi.stubGlobal('useState', () => ref('en'))
  vi.stubGlobal('useAsyncData', async (key: string, callback: () => Promise<unknown>) => { keys.push(key); return { data: ref(options.stored ?? await callback()), clear } })
  vi.stubGlobal('useFrameworkPage', () => ({ language: ref('en'), notFound: vi.fn(), api: { client: { GET: async (_path: string, request: { params: { query: unknown } }) => { queries.push(request.params.query); return replies.shift() } } } }))
  const root = defineComponent({ render: () => h(Suspense, null, { default: () => h(FrameworkRead, { handle: options.handle || control, kind: options.kind || 'control' }) }) })
  return { wrapper: mount(root, { attachTo: options.attachTo, global: { components: { FrameworkUnits }, stubs: { NuxtLink: true } } }), queries, keys, clear }
}
async function more(wrapper: ReturnType<typeof mount>) {
  await wrapper.get('button').trigger('click')
  await flushPromises()
}
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals() })

it('recognizes errors requiring a restart or a fixed 404', () => {
  expect(frameworkItemError('invalid_next')).toBe('restart')
  expect(frameworkItemError('release_expired')).toBe('restart')
  expect(frameworkItemError('not_found')).toBe('not-found')
  expect(frameworkItemError('invalid_handle')).toBe('not-found')
  expect(frameworkItemError('unit_too_large')).toBe('unit_too_large')
  expect(frameworkItemError(undefined)).toBeUndefined()
})

it.each(['text_unavailable', 'invented_future_code'])('treats %s as a fault in the text of the item', (code) => {
  expect(frameworkItemError(code)).toBe('text_unavailable')
})

it.each([
  ['release_expired', 'restart'],
  ['invalid_next', 'restart'],
  ['not_found', 'not-found'],
  ['unavailable', undefined],
  ['rate_limited', undefined],
  ['text_unavailable', undefined],
  ['invented_future_code', undefined],
] as const)('lets a call that failed with %s be tried again unless it restarts or is not found', (code, outcome) => {
  expect(frameworkCallError(code)).toBe(outcome)
})

it.each(['unavailable', 'rate_limited'])('keeps the text when show more returns %s and sends the same continuation again', async (code) => {
  const { wrapper, queries } = setup([page({ units: [head, body('First line')], next: 'next-a' }), failure(code), page({ units: [body('Second line')], complete: true })])
  await flushPromises()
  expect(wrapper.get('button').text()).toBe('Show more')
  await more(wrapper)
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.text()).toContain('First line')
  expect(wrapper.get('button').text()).toBe('Retry')
  await more(wrapper)
  expect(queries).toEqual([{}, { next: 'next-a', release: '20990101' }, { next: 'next-a', release: '20990101' }])
  expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  expect(wrapper.text()).toContain('First line')
  expect(wrapper.text()).toContain('Second line')
  expect(wrapper.find('button').exists()).toBe(false)
})

it.each(['unavailable', 'rate_limited'])('offers to repeat a first read that returned %s', async (code) => {
  const { wrapper, queries } = setup([failure(code), failure(code), page({ units: [head, body('First line')], next: 'next-a' })])
  await flushPromises()
  expect(wrapper.findAll('button').map(button => button.text())).toEqual(['Retry'])
  await more(wrapper)
  expect(wrapper.get('button').text()).toBe('Retry')
  await more(wrapper)
  expect(queries).toEqual([{}, {}, {}])
  expect(wrapper.text()).toContain('First line')
  expect(wrapper.text()).not.toContain('The data was updated')
  expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  expect(wrapper.get('button').text()).toBe('Show more')
})

it('says when a refused read may be tried again', async () => {
  const { wrapper } = setup([failure('rate_limited', 429, { 'Retry-After': '7' }), failure('unavailable')])
  await flushPromises()
  expect(wrapper.get('[role="alert"]').text()).toMatch(/\. Try again in 7 seconds\.$/)
  await more(wrapper)
  expect(wrapper.get('[role="alert"]').text()).not.toContain('Try again in')
})

it.each([
  ['the call', failure('release_expired', 409)],
  ['the item', page({ error: 'release_expired' })],
])('keeps the text until a repeated reload succeeds when %s says the release expired', async (_where, expired) => {
  const { wrapper, queries } = setup([page({ units: [head, body('Old line')], next: 'next-a' }), expired, failure('unavailable'), page({ units: [head, body('New line')], complete: true }, '20990102')])
  await flushPromises()
  await more(wrapper)
  expect(wrapper.text()).toContain('Old line')
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.get('button').text()).toBe('Retry')
  expect(wrapper.text()).not.toContain('The data was updated')
  await more(wrapper)
  expect(wrapper.text()).toContain('New line')
  expect(wrapper.text()).not.toContain('Old line')
  expect(wrapper.text()).toContain('The data was updated; the page starts again from the top.')
  expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  expect(queries).toEqual([{}, { next: 'next-a', release: '20990101' }, {}, {}])
})

it.each([
  ['the call', failure('invalid_next', 409)],
  ['the item', page({ error: 'invalid_next' })],
])('clears the text before the reload and repeats only the reload when %s refuses the continuation', async (_where, refused) => {
  const { wrapper, queries } = setup([page({ units: [head, body('Old line')], next: 'next-a' }), refused, failure('unavailable'), page({ units: [head, body('New line')], complete: true })])
  await flushPromises()
  await more(wrapper)
  expect(wrapper.text()).not.toContain('Old line')
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.findAll('h1')).toHaveLength(1)
  expect(wrapper.get('h1').text()).toBe('A (1)')
  expect(wrapper.get('button').text()).toBe('Retry')
  await more(wrapper)
  expect(queries).toEqual([{}, { next: 'next-a', release: '20990101' }, {}, {}])
  expect(wrapper.text()).toContain('New line')
  expect(wrapper.text()).toContain('The data was updated; the page starts again from the top.')
})

it('ignores the button while it loads without taking its focus', async () => {
  let finish: (value: unknown) => void = () => {}
  const { wrapper, queries } = setup([page({ units: [head], next: 'next-a' }), new Promise((resolve) => { finish = resolve })])
  await flushPromises()
  await more(wrapper)
  const button = wrapper.get('button')
  expect(button.attributes('disabled')).toBeUndefined()
  expect(button.attributes('aria-disabled')).toBe('true')
  await more(wrapper)
  expect(queries).toHaveLength(2)
  finish(page({ units: [body('Second line')], next: 'next-b' }))
  await flushPromises()
  expect(wrapper.get('button').attributes('aria-disabled')).toBe('false')
})

const part = (text: string, number: number, parts: number) => ({ ...body(text), format: 'literal', part: number, parts })
const start = () => page({ units: [structuredClone(head), body('First line'), part('one\n', 1, 2)], next: 'next-a' })
it.each([
  ['the button while more is left', [start(), page({ units: [part('two', 2, 2)], next: 'next-b' })], 1, 'Show more'],
  ['the block that the last part completes', [start(), page({ units: [part('two', 2, 2), body('Last line')] })], 1, 'one\ntwo'],
  ['the first added item', [page({ units: [head, body('First line')], next: 'next-a' }), page({ units: [body('Second line'), body('Last line')] })], 1, 'Second line'],
  ['the button after a first failure', [start(), failure('unavailable')], 1, 'Retry'],
  ['the message when the retry fails too', [start(), failure('unavailable'), failure('unavailable')], 2, 'alert'],
  ['the first added item after a retry', [page({ units: [head, body('First line')], next: 'next-a' }), failure('unavailable'), page({ units: [body('Second line')], next: 'next-b' })], 2, 'Second line'],
  ['the heading after a first read succeeds', [failure('unavailable'), start()], 1, 'A (1) Synthetic title'],
  ['the heading after a reload', [start(), failure('release_expired', 409), start()], 1, 'A (1) Synthetic title'],
  ['the message when the text is cleared', [start(), failure('invalid_next', 409), failure('unavailable')], 1, 'alert'],
  ['the message when the text ends', [start(), page({ error: 'text_unavailable' })], 1, 'alert'],
])('puts focus on %s', async (_name, replies, presses, expected) => {
  const { wrapper } = setup(replies, { attachTo: document.body })
  await flushPromises()
  for (let press = 0; press < presses; press++) {
    wrapper.get('button.btn').element.focus()
    await wrapper.get('button.btn').trigger('click')
    await flushPromises()
  }
  const active = document.activeElement!
  expect(active.getAttribute('role') ?? (active.querySelector('pre') ?? active).textContent).toBe(expected)
  wrapper.unmount()
})

it('leaves focus where the reader moved it while more was loading', async () => {
  let finish: (value: unknown) => void = () => {}
  const { wrapper } = setup([page({ units: [head], next: 'next-a' }), new Promise((resolve) => { finish = resolve })], { attachTo: document.body })
  await flushPromises()
  wrapper.get('button').element.focus()
  await more(wrapper)
  const elsewhere = document.body.appendChild(document.createElement('button'))
  elsewhere.focus()
  finish(page({ units: [body('Second line')] }))
  await flushPromises()
  expect(wrapper.text()).toContain('Second line')
  expect(document.activeElement).toBe(elsewhere)
  elsewhere.remove()
  wrapper.unmount()
})

it.each(['unit_too_large', 'invalid_item'])('keeps the text and ends the page when show more returns %s', async (code) => {
  const { wrapper } = setup([page({ units: [head, body('First line')], next: 'next-a' }), page({ error: code, complete: false })])
  await flushPromises()
  await more(wrapper)
  expect(wrapper.text()).toContain('First line')
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.find('button').exists()).toBe(false)
})

it.each([
  [control, 'control', 'A (1)'],
  [version, 'version', 'fw-alpha 2.1'],
] as const)('names the page %s after a failed first read', async (handle, kind, name) => {
  const { wrapper } = setup([failure('unavailable')], { handle, kind })
  await flushPromises()
  expect(wrapper.findAll('h1')).toHaveLength(1)
  expect(wrapper.get('h1').text()).toBe(name)
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
})

it('shows one heading once the read succeeds', async () => {
  const { wrapper } = setup([page({ units: [head], complete: true })])
  await flushPromises()
  expect(wrapper.findAll('h1')).toHaveLength(1)
  expect(wrapper.get('h1').text()).toBe('A (1) Synthetic title')
})

it('reuses the server read without a request and drops it with the page', async () => {
  const first = setup([page({ units: [head, body('First line')], next: 'next-a' })])
  await flushPromises()
  expect(first.keys).toHaveLength(1)
  expect(first.keys[0]).toContain(control)
  first.wrapper.unmount()
  expect(first.clear).toHaveBeenCalledOnce()

  const stored = { status: 200, data: { release: '20990101', items: [{ units: [head, body('Server line')], next: 'next-a' }] } }
  const { wrapper, queries } = setup([page({ units: [body('Second line')], complete: true })], { stored })
  await flushPromises()
  expect(wrapper.text()).toContain('Server line')
  expect(queries).toEqual([])
  await more(wrapper)
  expect(queries).toEqual([{ next: 'next-a', release: '20990101' }])
  expect(wrapper.text()).toContain('Second line')
})

it('drops the access notice with the text when the reload after invalid_next fails', async () => {
  const first = page({ units: [head, body('First line')], next: 'next-a' })
  const { wrapper } = setup([{ ...first, data: { ...first.data, access_unavailable: true } }, page({ error: 'invalid_next' }), failure('unavailable')])
  await flushPromises()
  expect(wrapper.text()).toContain('Access could not be checked right now')
  await more(wrapper)
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.text()).not.toContain('First line')
  expect(wrapper.text()).not.toContain('Access could not be checked right now')
})

it('drops the reload notice when the next continuation fails', async () => {
  const { wrapper } = setup([page({ units: [head], next: 'next-a' }), page({ error: 'invalid_next' }), page({ units: [head, body('Fresh line')], next: 'next-b' }), failure('unavailable')])
  await flushPromises()
  await more(wrapper)
  expect(wrapper.text()).toContain('the page starts again from the top')
  await more(wrapper)
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.text()).toContain('Fresh line')
  expect(wrapper.text()).not.toContain('the page starts again from the top')
})

it.each([['a continuation', false], ['a reload after invalid_next', true]])('says that %s is loading', async (_name, reload) => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  let finish: (value: unknown) => void = () => {}
  const slow = new Promise((resolve) => { finish = resolve })
  const { wrapper } = setup([page({ units: [head, body('First line')], next: 'next-a' }), ...(reload ? [page({ error: 'invalid_next' })] : []), slow])
  await flushPromises()
  const region = wrapper.get('[role="status"]')
  expect(region.text()).toBe('')
  await more(wrapper)
  await vi.advanceTimersByTimeAsync(250)
  expect(region.text()).toBe('Loading…')
  expect(wrapper.text().includes('First line')).toBe(!reload)
  expect(wrapper.find('button').exists()).toBe(!reload)
  finish(page({ units: reload ? [head, body('Fresh line')] : [body('Fresh line')], complete: true }))
  await flushPromises()
  expect(wrapper.findAll('[role="status"]')).toHaveLength(1)
  expect(wrapper.get('[role="status"]').element).toBe(region.element)
  expect(region.text()).toBe(reload ? 'The data was updated; the page starts again from the top.' : '')
  expect(wrapper.text()).toContain('Fresh line')
})
