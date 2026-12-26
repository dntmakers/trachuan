// @vitest-environment happy-dom
import { flushPromises } from '@vue/test-utils'
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'
import { createApi } from '../app/api/client'
import CorpusControl from '../app/components/CorpusControl.vue'
import Search from '../app/pages/vn/search.vue'
import { clearPageData, mountPage } from './mount-page'

const json = (value: unknown, status = 200) => new Response(JSON.stringify(value), { status, headers: { 'content-type': 'application/json' } })
const wait = (time: number) => new Promise(resolve => setTimeout(resolve, time))

async function setup(probe: (signal: AbortSignal) => Promise<Response>) {
  const session = { account: { id: 1, email: 'test@example.invalid', created_at: '2099-01-01T00:00:00Z' }, csrfToken: 'token', status: 'signed-in' as const }
  const probes: AbortSignal[] = []
  const unauthorized = vi.fn()
  const fetcher: typeof fetch = async (input) => {
    const request = input as Request
    const path = new URL(request.url).pathname
    if (path === '/api/v1/frameworks') { probes.push(request.signal); return probe(request.signal) }
    if (path === '/api/v1/search') return json({ error: { code: 'account_changed' } }, 409)
    return json({ nodes: [], doc_types: [], issuers: [] })
  }
  vi.stubGlobal('definePageMeta', () => {})
  vi.stubGlobal('useState', () => ref('en'))
  vi.stubGlobal('computed', computed)
  vi.stubGlobal('ref', ref)
  vi.stubGlobal('nextTick', nextTick)
  vi.stubGlobal('onMounted', onMounted)
  vi.stubGlobal('onBeforeUnmount', onBeforeUnmount)
  vi.stubGlobal('useRoute', () => ({ query: {}, hash: '', path: '/vn/search', fullPath: '/vn/search', meta: { signedIn: true } }))
  vi.stubGlobal('useRouter', () => ({ replace: vi.fn() }))
  vi.stubGlobal('useApi', (options: { route?: { meta: Record<string, unknown> } } = {}) => createApi({ origin: 'http://localhost', session, fetch: fetcher, onUnauthorized: options.route && !options.route.meta.signedIn ? undefined : unauthorized }))
  setActivePinia(createPinia())
  const wrapper = await mountPage(Search, { global: { components: { CorpusControl }, stubs: { NuxtLink: { props: ['to'], template: '<a :href="to"><slot /></a>' }, NuxtLayout: { template: '<div><slot name="header" /><slot /></div>' }, SearchNodePicker: true, SearchResults: true } } })
  return { wrapper, probes, unauthorized }
}
afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks() })

it('shows the collection links in the first render and asks once', async () => {
  const { wrapper, probes } = await setup(async () => json({}))
  expect(wrapper.findAll('nav.fw-corpus')).toHaveLength(2)
  expect(wrapper.find('form nav.fw-corpus--band').exists()).toBe(true)
  await flushPromises()
  expect(probes).toHaveLength(1)
})

it.each([
  ['a 404', async () => json({ error: { code: 'not_found' } }, 404)],
  ['a 401', async () => json({ error: { code: 'unauthenticated' } }, 401)],
  ['a 503', async () => json({ error: { code: 'unavailable' } }, 503)],
  ['a network failure', async () => { throw new Error('offline') }],
])('shows the law search without the links after %s', async (_name, probe) => {
  const { wrapper, unauthorized } = await setup(probe)
  expect(wrapper.find('#search-query').exists()).toBe(true)
  expect(wrapper.find('nav.fw-corpus').exists()).toBe(false)
  expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  expect(unauthorized).not.toHaveBeenCalled()
})

it('stops waiting for a slow answer and never adds the links later', async () => {
  let answer: (value: Response) => void = () => {}
  const started = performance.now()
  const timers = vi.spyOn(globalThis, 'setTimeout')
  const { wrapper, probes } = await setup(() => new Promise((resolve) => { answer = resolve }))
  expect(performance.now() - started).toBeLessThan(900)
  const delays = timers.mock.calls.map(([, delay]) => delay)
  expect(delays).toContain(300)
  expect(delays).not.toContain(100)
  expect(wrapper.find('#search-query').exists()).toBe(true)
  expect(probes[0]!.aborted).toBe(true)
  answer(json({}))
  await wait(20)
  await flushPromises()
  expect(wrapper.find('nav.fw-corpus').exists()).toBe(false)
})

it('hides the links after an account change and asks again', async () => {
  let answer: (value: Response) => void = () => {}
  let asked = 0
  const { wrapper, probes } = await setup(() => ++asked === 1 ? Promise.resolve(json({})) : new Promise((resolve) => { answer = resolve }))
  clearPageData.mockClear()
  await wrapper.get('textarea').setValue('query')
  await wrapper.get('form').trigger('submit')
  await vi.waitFor(() => expect(probes).toHaveLength(2))
  await flushPromises()
  expect(clearPageData).toHaveBeenCalledOnce()
  expect(wrapper.find('nav.fw-corpus').exists()).toBe(false)
  answer(json({}))
  await vi.waitFor(() => expect(wrapper.find('nav.fw-corpus').exists()).toBe(true))
})
