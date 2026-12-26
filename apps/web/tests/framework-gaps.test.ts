// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { computed, defineComponent, h, onBeforeUnmount, ref, Suspense } from 'vue'
import { afterEach, expect, it, vi } from 'vitest'
import FrameworkGaps from '../app/components/FrameworkGaps.vue'

const handle = 'fw:fw-alpha:2.1'
const gap = { kind: 'title_missing', version: handle, detail: 'Synthetic gap' }
const page = (gaps: unknown[] | undefined, next?: string) => ({ data: { release: '20990101', gaps, next_cursor: next }, response: { status: 200 } })
const failure = (code: string) => ({ error: { error: { code } }, response: { status: 409 } })
function setup(replies: unknown[], stored?: unknown) {
  const get = vi.fn(async () => replies.shift())
  const keys: string[] = []
  const clear = vi.fn()
  vi.stubGlobal('computed', computed)
  vi.stubGlobal('ref', ref)
  vi.stubGlobal('onBeforeUnmount', onBeforeUnmount)
  vi.stubGlobal('useAsyncData', async (key: string, callback: () => Promise<unknown>) => { keys.push(key); return { data: ref(stored ?? await callback()), clear } })
  vi.stubGlobal('useFrameworkPage', () => ({ language: ref('en'), notFound: vi.fn(), api: { client: { GET: get } } }))
  const root = defineComponent({ render: () => h(Suspense, null, { default: () => h(FrameworkGaps, { handle }) }) })
  return { wrapper: mount(root), get, keys, clear }
}
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals() })

it.each([[[]], [undefined]])('renders nothing for %j without an error', async (gaps) => {
  const { wrapper } = setup([page(gaps)])
  await flushPromises()
  expect(wrapper.find('section').exists()).toBe(false)
  expect(wrapper.text()).toBe('')
})

it('shows the section with its heading for a gap or an error', async () => {
  for (const reply of [page([gap]), failure('unavailable')]) {
    const { wrapper } = setup([reply])
    await flushPromises()
    expect(wrapper.get('section h2').text()).toBe('Data limits')
  }
})

it('keeps the section with its notice when a reload finds no gap left', async () => {
  const { wrapper } = setup([page([gap], 'cursor-a'), failure('cursor_expired'), page([])])
  await flushPromises()
  const region = wrapper.get('[role="status"]')
  await wrapper.get('button').trigger('click')
  await flushPromises()
  expect(wrapper.get('section h2').text()).toBe('Data limits')
  expect(wrapper.findAll('[role="status"]')).toHaveLength(1)
  expect(wrapper.get('[role="status"]').element).toBe(region.element)
  expect(region.text()).toBe('The list was reloaded from the top.')
})

it('reuses the server read without a request and drops it with the page', async () => {
  const { wrapper, get, keys, clear } = setup([], { status: 200, data: { release: '20990101', gaps: [gap] } })
  await flushPromises()
  expect(wrapper.text()).toContain('Synthetic gap')
  expect(get).not.toHaveBeenCalled()
  expect(keys).toHaveLength(1)
  expect(keys[0]).toContain(handle)
  wrapper.unmount()
  expect(clear).toHaveBeenCalledOnce()
})

it('drops the access notice with the rows when the reload after an expired cursor fails', async () => {
  const first = page([gap], 'cursor-a')
  const { wrapper } = setup([{ ...first, data: { ...first.data, access_unavailable: true } }, failure('cursor_expired'), failure('unavailable')])
  await flushPromises()
  expect(wrapper.text()).toContain('Access could not be checked right now')
  await wrapper.get('button').trigger('click')
  await flushPromises()
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.text()).not.toContain('Synthetic gap')
  expect(wrapper.text()).not.toContain('Access could not be checked right now')
})

it('drops the restart notice when the next page of gaps fails', async () => {
  const { wrapper } = setup([page([gap], 'cursor-a'), failure('cursor_expired'), page([gap], 'cursor-b'), failure('unavailable')])
  await flushPromises()
  await wrapper.get('button').trigger('click')
  await flushPromises()
  expect(wrapper.text()).toContain('The list was reloaded from the top.')
  await wrapper.get('button').trigger('click')
  await flushPromises()
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.text()).toContain('Synthetic gap')
  expect(wrapper.text()).not.toContain('The list was reloaded from the top.')
})

it('keeps the section and says it is loading while an expired list reloads', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  let finish: (value: unknown) => void = () => {}
  const { wrapper } = setup([page([gap], 'cursor-a'), failure('cursor_expired'), new Promise((resolve) => { finish = resolve })])
  await flushPromises()
  const region = wrapper.get('[role="status"]')
  expect(region.text()).toBe('')
  await wrapper.get('button').trigger('click')
  await flushPromises()
  await vi.advanceTimersByTimeAsync(250)
  expect(wrapper.get('section h2').text()).toBe('Data limits')
  expect(wrapper.text()).not.toContain('Synthetic gap')
  expect(region.text()).toBe('Loading…')
  finish(page([gap]))
  await flushPromises()
  expect(wrapper.text()).toContain('Synthetic gap')
  expect(region.text()).toBe('The list was reloaded from the top.')
})
