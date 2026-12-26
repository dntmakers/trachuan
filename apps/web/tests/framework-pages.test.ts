// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { computed, defineComponent, h, onBeforeUnmount, ref, Suspense } from 'vue'
import { afterEach, expect, it, vi } from 'vitest'
import List from '../app/pages/frameworks/index.vue'
import Search from '../app/pages/frameworks/search.vue'
import Version from '../app/pages/frameworks/[code]/[version]/index.vue'
import Control from '../app/pages/frameworks/[code]/[version]/control.vue'
import FrameworkRead from '../app/components/FrameworkRead.vue'
import FrameworkGaps from '../app/components/FrameworkGaps.vue'
import FrameworkUnits from '../app/components/FrameworkUnits.vue'
import { frameworkMessages } from '../i18n/frameworks'

const alpha = 'fw:fw-alpha:2.1'
const beta = 'fw:fw-beta:1.0'
const counts = { controls: 1, edges_resolved: 0, edges_unresolved: 0 }
function setup(mode: string, page: typeof List, unavailable = false, missing = false, replies: unknown[] = [], language: 'en' | 'vi' = 'en') {
  const readable = mode === 'full'
  const versions = { [alpha]: { ...counts, access: 'licensed', readable }, ...(mode === 'reduced' ? {} : { [beta]: { ...counts, access: 'free', readable: true } }) }
  const framework = { code: 'fw-alpha', version: '2.1', name: 'Synthetic alpha', publisher: 'Synthetic publisher', access: 'licensed', readable }
  const betaFramework = { code: 'fw-beta', version: '1.0', name: 'Synthetic beta', publisher: 'Synthetic publisher', access: 'free', readable: true }
  const control = { handle: `${alpha}#A`, citation: 'A', kind: 'control', access: 'licensed', text_withheld: !readable }
  const fields = readable ? [{ kind: 'title_original', text: 'Synthetic title' }, { kind: 'body', text: 'Synthetic body' }] : []
  const get = vi.fn(async (path: string) => {
    if (missing) return { error: { error: { code: 'not_found' } }, response: { status: 404 } }
    let data: unknown
    if (path === '/api/v1/frameworks') data = { versions, totals: counts, access_unavailable: unavailable }
    else if (path.includes('/versions/')) data = { release: '20990101', items: [{ complete: true, units: [{ kind: 'head', version: framework }] }] }
    else if (path.includes('/controls/')) data = { release: '20990101', items: [{ complete: true, units: [{ kind: 'head', head: control }, ...fields] }] }
    else data = { release: '20990101', gaps: [] }
    return { data, response: { status: 200 } }
  })
  const post = vi.fn(async () => {
    const next = replies.shift()
    if (next instanceof Error) throw next
    return next || ({ response: { status: 200 }, data: { release: '20990101', abstain: false, frameworks: { [alpha]: framework, ...(mode === 'reduced' ? {} : { [beta]: betaFramework }) }, hits: [{ ...control, mappings: 0, lookup: true, ...(readable ? { snippet: 'Synthetic alpha snippet' } : {}) }, ...(mode === 'reduced' ? [] : [{ handle: `${beta}#B`, citation: 'B', kind: 'control', mappings: 0, text_withheld: false, lookup: true, snippet: 'Synthetic beta snippet' }])] } })
  })
  const clear = vi.fn()
  vi.stubGlobal('onBeforeUnmount', onBeforeUnmount)
  const notFound = vi.fn()
  vi.stubGlobal('computed', computed)
  vi.stubGlobal('ref', ref)
  vi.stubGlobal('useState', () => ref(language))
  vi.stubGlobal('definePageMeta', () => {})
  vi.stubGlobal('useRoute', () => ({ params: { code: 'fw-alpha', version: '2.1' }, query: { citation: 'A' } }))
  vi.stubGlobal('useFrameworkPage', () => ({ language: ref(language), notFound, api: { client: { GET: get, POST: post }, session: { csrfToken: 'synthetic' }, captureAction: () => ({ accountId: 1, csrfToken: 'synthetic' }), forAction: () => ({ POST: post }) } }))
  vi.stubGlobal('useAsyncData', async (_key: string, callback: () => Promise<unknown>) => ({ data: ref(await callback()), clear }))
  const root = defineComponent({ render: () => h(Suspense, null, { default: () => h(page) }) })
  const wrapper = mount(root, { global: { components: { FrameworkRead, FrameworkGaps, FrameworkUnits }, stubs: { NuxtLink: { props: ['to'], template: '<a :href="to"><slot /></a>' }, CorpusControl: true } } })
  return { wrapper, get, post, clear, notFound }
}
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals() })

for (const mode of ['reduced', 'mixed', 'full']) {
  it(`shows ${mode} data on the list, version, control and search pages`, async () => {
    for (const page of [List, Version, Control, Search]) {
      const { wrapper } = setup(mode, page)
      await flushPromises()
      if (page === List) expect(wrapper.text()).toContain('fw-alpha 2.1')
      if (page === Version) expect(wrapper.text()).toContain('Synthetic alpha')
      if (page === Control) {
        expect(wrapper.text()).toContain(mode === 'full' ? 'Synthetic body' : "The publisher's text needs access to read.")
        if (mode !== 'full') expect(wrapper.html()).not.toContain('Synthetic body')
      }
      if (page === Search) {
        await wrapper.get('input').setValue('Synthetic query')
        await wrapper.get('form').trigger('submit')
        await flushPromises()
        expect(wrapper.text()).toContain('Citation match')
        expect(wrapper.text().includes('Synthetic alpha snippet')).toBe(mode === 'full')
        expect(wrapper.text().includes('Synthetic beta snippet')).toBe(mode !== 'reduced')
      }
      wrapper.unmount()
    }
  })
}
it('shows the access unavailable notice from status', async () => {
  const { wrapper } = setup('mixed', List, true)
  await flushPromises()
  expect(wrapper.text()).toContain('Access could not be checked right now; this shows the free part.')
})

it('clears status data when leaving the list and search pages', async () => {
  for (const page of [List, Search]) {
    const { wrapper, clear } = setup('mixed', page)
    await flushPromises()
    wrapper.unmount()
    expect(clear).toHaveBeenCalledOnce()
  }
})

it('uses the fixed 404 for API 404 responses on each page', async () => {
  for (const page of [List, Search, Version, Control]) {
    const { wrapper, notFound } = setup('mixed', page, false, true)
    await flushPromises()
    expect(notFound).toHaveBeenCalled()
    wrapper.unmount()
  }
})

it('continues a search and restarts its submitted query when the cursor expires', async () => {
  const hit = { handle: `${alpha}#A`, citation: 'A', kind: 'control', mappings: 0, text_withheld: true, lookup: true }
  const makeResult = (citation: string, cursor?: string) => ({ response: { status: 200 }, data: { release: '20990101', abstain: false, hits: [{ ...hit, citation }], next_cursor: cursor } })
  const replies = [makeResult('first', 'cursor-a'), { response: { status: 409 }, error: { error: { code: 'cursor_expired' } } }, makeResult('fresh')]
  const { wrapper, post } = setup('mixed', Search, false, false, replies)
  await flushPromises()
  await wrapper.get('input').setValue('original query')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  await wrapper.get('input').setValue('different query')
  await wrapper.get('button[type="button"]').trigger('click')
  await flushPromises()
  expect(wrapper.text()).toContain('The list was reloaded from the top.')
  expect(wrapper.text()).not.toContain('The results changed. Please search again.')
  expect(wrapper.text()).toContain('fresh')
  expect(wrapper.text()).not.toContain('first')
  expect(post).toHaveBeenCalledTimes(3)
  expect(post.mock.calls[2]?.[1]).toMatchObject({ body: { query: 'original query' } })
})

it('appends a search page using the original cursor, release and filter', async () => {
  const hit = (citation: string) => ({ handle: `${alpha}#${citation}`, citation, kind: 'control', mappings: 0, text_withheld: true, lookup: true })
  const replies = [
    { response: { status: 200 }, data: { release: '20990101', abstain: false, hits: [hit('first')], next_cursor: 'cursor-a' } },
    { response: { status: 200 }, data: { release: '20990101', abstain: false, hits: [hit('second')] } },
  ]
  const { wrapper, post } = setup('mixed', Search, false, false, replies)
  await flushPromises()
  await wrapper.get('input').setValue('synthetic query')
  await wrapper.get('select').setValue('fw-alpha')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  await wrapper.get('button[type="button"]').trigger('click')
  await flushPromises()
  expect(wrapper.text()).toContain('first')
  expect(wrapper.text()).toContain('second')
  expect(post.mock.calls[1]?.[1]).toMatchObject({ body: { cursor: 'cursor-a', release: '20990101', frameworks: ['fw-alpha'], query: 'synthetic query' } })
})

it('shows a search error when the request throws', async () => {
  const { wrapper } = setup('mixed', Search, false, false, [new Error('offline')])
  await flushPromises()
  await wrapper.get('input').setValue('synthetic query')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(wrapper.get('[role="alert"]').text()).toBe('Please try again later.')
  expect(wrapper.get('button[type="submit"]').attributes('disabled')).toBeUndefined()
})

const searchHit = { handle: `${alpha}#A`, citation: 'A', kind: 'control', mappings: 0, text_withheld: true, lookup: true }
const searchResult = (citation: string, cursor?: string) => ({ response: { status: 200 }, data: { release: '20990101', abstain: false, hits: [{ ...searchHit, citation }], next_cursor: cursor } })
const expired = { response: { status: 409 }, error: { error: { code: 'cursor_expired' } } }
const reloaded = 'The list was reloaded from the top.'
async function searchToExpiry(replies: unknown[]) {
  const { wrapper, post } = setup('mixed', Search, false, false, replies)
  await flushPromises()
  await wrapper.get('input').setValue('query')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  await wrapper.get('button[type="button"]').trigger('click')
  await flushPromises()
  return { wrapper, post }
}

it('uses the exact Vietnamese restart text', () => {
  expect(frameworkMessages('vi').restarted).toBe('Danh sách đã được tải lại từ đầu.')
})

it('shows no restart notice when the search restart fails', async () => {
  const { wrapper } = await searchToExpiry([searchResult('first', 'cursor-a'), expired, { response: { status: 503 }, error: { error: { code: 'unavailable' } } }])
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.text()).not.toContain(reloaded)
})

it('clears the restart notice after a later search page loads', async () => {
  const { wrapper } = await searchToExpiry([searchResult('first', 'cursor-a'), expired, searchResult('fresh', 'cursor-b'), searchResult('later')])
  expect(wrapper.text()).toContain(reloaded)
  await wrapper.get('button[type="button"]').trigger('click')
  await flushPromises()
  expect(wrapper.text()).toContain('later')
  expect(wrapper.text()).not.toContain(reloaded)
})

it('clears the restart notice on a new search submit', async () => {
  const { wrapper } = await searchToExpiry([searchResult('first', 'cursor-a'), expired, searchResult('fresh'), searchResult('newer')])
  expect(wrapper.text()).toContain(reloaded)
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(wrapper.text()).toContain('newer')
  expect(wrapper.text()).not.toContain(reloaded)
})

const failed = { response: { status: 503 }, error: { error: { code: 'unavailable' } } }

it('clears the restart notice when a new submit fails', async () => {
  const { wrapper } = await searchToExpiry([searchResult('first', 'cursor-a'), expired, searchResult('fresh'), failed])
  expect(wrapper.text()).toContain(reloaded)
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.text()).not.toContain(reloaded)
})

it('drops the restart notice when a second restart fails', async () => {
  const { wrapper } = await searchToExpiry([searchResult('first', 'cursor-a'), expired, searchResult('fresh', 'cursor-b'), expired, failed])
  expect(wrapper.text()).toContain(reloaded)
  await wrapper.get('button[type="button"]').trigger('click')
  await flushPromises()
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.text()).not.toContain(reloaded)
})

const releaseGone = { response: { status: 409 }, error: { error: { code: 'release_expired' } } }

it('restarts a search from the top when the release expired on show more', async () => {
  const { wrapper, post } = await searchToExpiry([searchResult('first', 'cursor-a'), releaseGone, searchResult('fresh')])
  expect(wrapper.text()).toContain(reloaded)
  expect(wrapper.text()).toContain('fresh')
  expect(wrapper.text()).not.toContain('first')
  expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  const body = (post.mock.calls[2] as unknown[])[1] as { body: Record<string, unknown> }
  expect(body.body).toMatchObject({ query: 'query' })
  expect(body.body).not.toHaveProperty('cursor')
  expect(body.body).not.toHaveProperty('release')
})

it('shows no restart notice when the restart after release expiry fails', async () => {
  const { wrapper, post } = await searchToExpiry([searchResult('first', 'cursor-a'), releaseGone, failed])
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.text()).not.toContain(reloaded)
  expect(post).toHaveBeenCalledTimes(3)
})

it('shows the error for a first-page search release expiry without retrying', async () => {
  const { wrapper, post } = setup('mixed', Search, false, false, [releaseGone])
  await flushPromises()
  await wrapper.get('input').setValue('query')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(wrapper.get('[role="alert"]').text()).toBe('The release has expired.')
  expect(wrapper.text()).not.toContain(reloaded)
  expect(post).toHaveBeenCalledTimes(1)
})

it('keeps the search rows and button after a failed restart on release expiry, then recovers', async () => {
  const { wrapper, post } = await searchToExpiry([searchResult('first', 'cursor-a'), releaseGone, failed, releaseGone, searchResult('fresh')])
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.text()).not.toContain(reloaded)
  expect(wrapper.text()).toContain('first')
  expect(wrapper.find('button[type="button"]').exists()).toBe(true)
  await wrapper.get('button[type="button"]').trigger('click')
  await flushPromises()
  expect(wrapper.text()).toContain(reloaded)
  expect(wrapper.text()).toContain('fresh')
  expect(wrapper.text()).not.toContain('first')
  expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  expect(post).toHaveBeenCalledTimes(5)
})

it('keeps the search rows but drops show more when the restart returns invalid_request', async () => {
  const { wrapper, post } = await searchToExpiry([searchResult('first', 'cursor-a'), releaseGone, { response: { status: 400 }, error: { error: { code: 'invalid_request' } } }])
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.text()).not.toContain(reloaded)
  expect(wrapper.text()).toContain('first')
  expect(wrapper.find('button[type="button"]').exists()).toBe(false)
  expect(post).toHaveBeenCalledTimes(3)
})

it('clears the search rows before a failed restart on cursor expiry', async () => {
  const { wrapper } = await searchToExpiry([searchResult('first', 'cursor-a'), expired, failed])
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.text()).not.toContain('first')
})

it.each([
  ['en', 'no_hits', [], ['Nothing found.']],
  ['vi', 'no_hits', undefined, ['Không tìm thấy mục nào.']],
  ['en', 'low_confidence', [searchHit], ['Weak evidence', 'Results are shown, but the match is weak. Check carefully before citing.', 'A']],
  ['vi', 'low_confidence', [searchHit], ['Bằng chứng yếu', 'Kết quả vẫn hiện, nhưng độ khớp thấp. Kiểm tra kỹ trước khi dẫn chiếu.', 'A']],
] as const)('words an abstention without a message in %s for %s', async (language, reason, hits, words) => {
  const { wrapper } = setup('mixed', Search, false, false, [{ response: { status: 200 }, data: { release: '20990101', abstain: true, reason, message: '', hits } }], language)
  await flushPromises()
  await wrapper.get('input').setValue('query')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  for (const text of words) expect(wrapper.text()).toContain(text)
  expect(wrapper.findAll('p').every(paragraph => paragraph.text() !== '')).toBe(true)
})

it('shows no abstention words for an ordinary result', async () => {
  const { wrapper } = setup('mixed', Search, false, false, [searchResult('first')])
  await flushPromises()
  await wrapper.get('input').setValue('query')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(wrapper.text()).not.toContain('Weak evidence')
  expect(wrapper.text()).not.toContain('Nothing found.')
})

it('shows no score and puts the title of a hit inside its link', async () => {
  const hit = { ...searchHit, lookup: undefined, score: 0.03278688524590164, title: 'Synthetic title', mappings: 2 }
  const { wrapper } = setup('mixed', Search, false, false, [{ response: { status: 200 }, data: { release: '20990101', abstain: false, hits: [hit] } }])
  await flushPromises()
  await wrapper.get('input').setValue('query')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(wrapper.text()).not.toContain('0.03')
  expect(wrapper.get('article a').text()).toBe('A Synthetic title')
  expect(wrapper.get('article .fw-meta').text()).toBe('control · 2 Mappings')
})

it('leaves the main landmark to the layout', async () => {
  for (const page of [List, Search, Version, Control]) {
    const { wrapper } = setup('mixed', page)
    await flushPromises()
    expect(wrapper.find('main').exists()).toBe(false)
    expect(wrapper.findAll('h1')).toHaveLength(1)
    wrapper.unmount()
  }
})

it.each([['en', 'Supersedes:'], ['vi', 'Thay thế:']] as const)('labels the lineage of a listed version in %s', async (language, label) => {
  const { wrapper, get } = setup('mixed', List, false, false, [], language)
  await flushPromises()
  expect(wrapper.text()).not.toContain(label)
  wrapper.unmount()
  const listed = { data: { totals: counts, versions: { [alpha]: { ...counts, access: 'free', readable: true, lineage: { supersedes: 'fw:fw-alpha:2.0' } } } }, response: { status: 200 } }
  get.mockResolvedValueOnce(listed)
  const root = defineComponent({ render: () => h(Suspense, null, { default: () => h(List) }) })
  const page = mount(root, { global: { stubs: { NuxtLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } } })
  await flushPromises()
  expect(page.text()).toContain(`${label} fw-alpha 2.0`)
  expect(page.findAll('.fw-row a').map(link => link.attributes('href'))).toEqual(['/frameworks/fw-alpha/2.1', '/frameworks/fw-alpha/2.0'])
})

async function submitQuery(wrapper: ReturnType<typeof setup>['wrapper'], query: string) {
  await wrapper.get('input').setValue(query)
  await wrapper.get('form').trigger('submit')
  await flushPromises()
}
const answer = (data: object) => ({ response: { status: 200 }, data: { release: '20990101', ...data } })

it('drops an empty result when the next search fails', async () => {
  const { wrapper } = setup('mixed', Search, false, false, [answer({ abstain: true, reason: 'no_hits' }), failed])
  await flushPromises()
  await submitQuery(wrapper, 'nothing')
  expect(wrapper.text()).toContain('Nothing found.')
  await submitQuery(wrapper, 'other')
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.text()).not.toContain('Nothing found.')
})

it('drops a weak result and its hits while the next search runs', async () => {
  let finish: (value: unknown) => void = () => {}
  const { wrapper } = setup('mixed', Search, false, false, [answer({ abstain: true, reason: 'low_confidence', hits: [searchHit], next_cursor: 'cursor-a' }), new Promise((resolve) => { finish = resolve })])
  await flushPromises()
  await submitQuery(wrapper, 'weak')
  expect(wrapper.text()).toContain('Weak evidence')
  await submitQuery(wrapper, 'slow')
  expect(wrapper.text()).not.toContain('Weak evidence')
  expect(wrapper.find('article').exists()).toBe(false)
  expect(wrapper.find('button[type="button"]').exists()).toBe(false)
  finish(searchResult('fresh'))
  await flushPromises()
  expect(wrapper.get('article').text()).toContain('fresh')
})

it('shows the access notice of the newest answer only', async () => {
  const notice = frameworkMessages('en').accessUnavailable
  const { wrapper } = setup('mixed', Search, true, false, [searchResult('first'), answer({ abstain: false, access_unavailable: true, hits: [searchHit] }), failed])
  await flushPromises()
  expect(wrapper.text()).toContain(notice)
  await submitQuery(wrapper, 'one')
  expect(wrapper.text()).not.toContain(notice)
  await submitQuery(wrapper, 'two')
  expect(wrapper.text()).toContain(notice)
  await submitQuery(wrapper, 'three')
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.text()).not.toContain(notice)
})

it('drops the restart notice when the next search page fails', async () => {
  const { wrapper } = await searchToExpiry([searchResult('first', 'cursor-a'), expired, searchResult('fresh', 'cursor-b'), failed])
  expect(wrapper.text()).toContain(reloaded)
  await wrapper.get('button[type="button"]').trigger('click')
  await flushPromises()
  expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  expect(wrapper.text()).toContain('fresh')
  expect(wrapper.text()).not.toContain(reloaded)
})

function held() {
  let finish: (value: unknown) => void = () => {}
  const reply = new Promise((resolve) => { finish = resolve })
  return { reply, finish: (value: unknown) => finish(value) }
}
async function wait(time: number) {
  await vi.advanceTimersByTimeAsync(time)
  await flushPromises()
}

it.each([
  ['a result', searchResult('fresh'), 'fresh'],
  ['an empty result', answer({ abstain: true, reason: 'no_hits' }), 'Không tìm thấy mục nào.'],
  ['a weak result', answer({ abstain: true, reason: 'low_confidence', hits: [searchHit] }), 'Bằng chứng yếu'],
  ['an error', failed, 'Bạn thử lại sau.'],
] as const)('says that a slow search is loading until %s', async (_name, outcome, words) => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  const slow = held()
  const { wrapper } = setup('mixed', Search, false, false, [slow.reply], 'vi')
  await flushPromises()
  const regions = wrapper.findAll('[role="status"]')
  expect(regions).toHaveLength(1)
  expect(regions[0]!.text()).toBe('')
  await submitQuery(wrapper, 'slow')
  await wait(150)
  expect(regions[0]!.text()).toBe('')
  await wait(100)
  expect(regions[0]!.text()).toBe('Đang tải…')
  expect(regions[0]!.get('.search-loading .search-spinner').attributes('aria-hidden')).toBe('true')
  slow.finish(outcome)
  await flushPromises()
  expect(wrapper.findAll('[role="status"]')).toHaveLength(1)
  expect(wrapper.get('[role="status"]').element).toBe(regions[0]!.element)
  expect(regions[0]!.text()).toBe('')
  expect(wrapper.text()).toContain(words)
})

it('keeps the hits and says by the button that more are loading', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  const slow = held()
  const { wrapper } = setup('mixed', Search, false, false, [searchResult('first', 'cursor-a'), slow.reply])
  await flushPromises()
  await submitQuery(wrapper, 'query')
  await wrapper.get('button[type="button"]').trigger('click')
  await wait(250)
  expect(wrapper.get('article').text()).toContain('first')
  expect(wrapper.get('button[type="button"]').attributes('disabled')).toBeDefined()
  expect(wrapper.get('[role="status"]').text()).toBe('Loading…')
  expect(wrapper.get('[role="status"] > div').classes()).toContain('visually-hidden')
  expect(wrapper.get('.fw-more [aria-hidden="true"].search-loading').text()).toBe('Loading…')
  slow.finish(searchResult('second'))
  await flushPromises()
  expect(wrapper.findAll('article')).toHaveLength(2)
  expect(wrapper.find('.search-loading').exists()).toBe(false)
  expect(wrapper.get('[role="status"]').text()).toBe('')
})
