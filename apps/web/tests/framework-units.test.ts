// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import FrameworkUnits from '../app/components/FrameworkUnits.vue'

it('shows one fixed line for a reduced control without publisher text', () => {
  vi.stubGlobal('useState', () => ({ value: 'en' }))
  const wrapper = mount(FrameworkUnits, { props: { handle: 'fw:fw-alpha:2.1', units: [{ kind: 'head', head: { handle: 'fw:fw-alpha:2.1#A', citation: 'A', kind: 'control', access: 'licensed', text_withheld: true } }] }, global: { stubs: { NuxtLink: true } } })
  expect(wrapper.text()).toContain("The publisher's text needs access to read. This account does not have it.")
  expect(wrapper.text()).not.toContain('Synthetic publisher text')
  vi.unstubAllGlobals()
})

it('shows a missing title without substituting the publisher title', () => {
  vi.stubGlobal('useState', () => ({ value: 'en' }))
  const wrapper = mount(FrameworkUnits, { props: { handle: 'fw:fw-alpha:2.1', units: [
    { kind: 'head', head: { handle: 'fw:fw-alpha:2.1#A', citation: 'A', kind: 'control', access: 'licensed', text_withheld: false } },
    { kind: 'title_original', text: 'Synthetic publisher title' },
  ] }, global: { stubs: { NuxtLink: true } } })
  expect(wrapper.get('h1').text()).toBe('A · control')
  expect(wrapper.text()).toContain('Synthetic publisher title')
  vi.unstubAllGlobals()
})

it('renders edges with no returned evidence without an evidence placeholder', () => {
  vi.stubGlobal('useState', () => ({ value: 'en' }))
  const edge = { kind: 'cross_version' as const, from: { handle: 'fw:fw-beta:1.0#A', citation: 'A', version: 'fw:fw-beta:1.0' }, to: { citation: 'B', version: '2.1', code: 'fw-alpha' }, relation: 'related' as const, source: 'Synthetic source', resolved: false }
  const wrapper = mount(FrameworkUnits, { props: { handle: 'fw:fw-beta:1.0', units: [{ kind: 'mapping', edge }] }, global: { stubs: { NuxtLink: true } } })
  const withheld = mount(FrameworkUnits, { props: { handle: 'fw:fw-beta:1.0', units: [{ kind: 'mapping', edge: structuredClone(edge) }] }, global: { stubs: { NuxtLink: true } } })
  expect(withheld.html()).toBe(wrapper.html())
  expect(wrapper.text()).toContain('Synthetic source')
  expect(wrapper.text().toLowerCase()).not.toContain('evidence')
  vi.unstubAllGlobals()
})

it.each([
  { handle: 'fw:fw-alpha:2.1#A', citation: 'A', kind: 'control', access: 'licensed' as const, text_withheld: true, title: 'Synthetic title' },
  { handle: 'fw:fw-beta:1.0#B', citation: 'B', kind: 'control', access: 'free' as const, text_withheld: false, status: 'active' },
])('places the control heading and clean metadata in the identity band', (head) => {
  vi.stubGlobal('useState', () => ({ value: 'en' }))
  const wrapper = mount(FrameworkUnits, { props: { handle: head.handle, units: [{ kind: 'head', head }] }, global: { stubs: { NuxtLink: true } } })
  expect(wrapper.get('header.reader-identity h1').text()).toBe(head.title || `${head.citation} · ${head.kind}`)
  const meta = wrapper.get('header.reader-identity .fw-meta').text().trim()
  expect(meta).not.toMatch(/^[·\s]|[·\s]$/)
  expect(meta).not.toContain('· ·')
  vi.unstubAllGlobals()
})

it('places a version name in the identity band with clean metadata', () => {
  vi.stubGlobal('useState', () => ({ value: 'en' }))
  const version = { code: 'fw-alpha', version: '2.1', name: 'Synthetic name', publisher: 'Synthetic publisher', access: 'licensed' as const, readable: false }
  const wrapper = mount(FrameworkUnits, { props: { handle: 'fw:fw-alpha:2.1', units: [{ kind: 'head', version }] }, global: { stubs: { NuxtLink: true } } })
  expect(wrapper.get('header.reader-identity h1').text()).toBe('Synthetic name')
  expect(wrapper.get('header.reader-identity .fw-meta').text().trim()).not.toMatch(/^[·\s]|[·\s]$/)
  vi.unstubAllGlobals()
})

it('uses closed and open locks for access and a locked notice for withheld text', () => {
  vi.stubGlobal('useState', () => ({ value: 'en' }))
  const head = { handle: 'fw:fw-alpha:2.1#A', citation: 'A', kind: 'control', access: 'licensed' as const, text_withheld: true }
  const wrapper = mount(FrameworkUnits, { props: { handle: head.handle, units: [{ kind: 'head', head }] }, global: { stubs: { NuxtLink: true } } })
  expect(wrapper.get('.fw-access svg').classes()).toContain('lucide-lock')
  expect(wrapper.get('.notice.fw-withheld svg').classes()).toContain('lucide-lock')
  const free = { ...head, access: 'free' as const, text_withheld: false }
  const freePage = mount(FrameworkUnits, { props: { handle: head.handle, units: [{ kind: 'head', head: free }] }, global: { stubs: { NuxtLink: true } } })
  expect(freePage.get('.fw-access svg').classes()).toContain('lucide-lock-open')
  expect(freePage.find('.fw-withheld').exists()).toBe(false)
  vi.unstubAllGlobals()
})

it('renders law ends with reader links, unresolved control ends, and new relation labels in both languages', () => {
  const from = { handle: 'fw:fw-alpha:2.1#A-1', citation: 'A-1', version: 'fw:fw-alpha:2.1', title: 'Synthetic control' }
  for (const [language, wantLawLabel, wantMoved, wantIncorporated] of [
    ['en', 'Legal provision', 'moved to', 'incorporated into'],
    ['vi', 'Quy định pháp luật', 'chuyển sang', 'gộp vào'],
  ] as const) {
    vi.stubGlobal('useState', () => ({ value: language }))
    const units = [
      { kind: 'mapping', edge: { kind: 'control_law' as const, from, to: { country: 'vn', key: 'vn:vbpl:invented-1', anchor: 'dieu-5', release: '20990101' }, relation: 'related' as const, source: 'reviewed-knowledge', resolved: true, evidence: 'Synthetic law quote.' } },
      { kind: 'mapping', edge: { kind: 'control_law' as const, from, to: { country: 'us', key: 'us:doc:invented-2', anchor: 'sec-1', release: '20990101' }, relation: 'related' as const, source: 'reviewed-knowledge', resolved: true } },
      { kind: 'mapping', edge: { kind: 'cross_version' as const, from, to: { code: 'fw-delta', citation: 'X-1', version: '1' }, relation: 'intersects' as const, source: 'Synthetic unresolved', resolved: false } },
      { kind: 'mapping', edge: { kind: 'within_version' as const, from, to: { handle: 'fw:fw-alpha:2.1#A-2', citation: 'A-2', version: 'fw:fw-alpha:2.1' }, relation: 'moved-to' as const, source: 'Synthetic withdrawal', resolved: true } },
      { kind: 'mapping', edge: { kind: 'within_version' as const, from, to: { handle: 'fw:fw-alpha:2.1#A-3', citation: 'A-3', version: 'fw:fw-alpha:2.1' }, relation: 'incorporated-into' as const, source: 'Synthetic merge', resolved: true } },
    ]
    const wrapper = mount(FrameworkUnits, { props: { handle: from.handle, units }, global: { stubs: { NuxtLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } } })
    const text = wrapper.text()
    expect(text).toContain(wantLawLabel)
    expect(text).toContain('vn:vbpl:invented-1#dieu-5')
    expect(text).toContain('us:doc:invented-2#sec-1')
    expect(text).toContain('fw-delta X-1')
    expect(text).toContain(wantMoved)
    expect(text).toContain(wantIncorporated)
    const links = wrapper.findAll('a').map(link => link.attributes('href'))
    expect(links).toContain('/vn/documents/vn:vbpl:invented-1?release=20990101#dieu-5')
    expect(links.some(href => href?.includes('us:doc:invented-2'))).toBe(false)
    expect(links.some(href => href?.includes('X-1'))).toBe(false)
    vi.unstubAllGlobals()
  }
})

it('renders a law end with a refused anchor as plain text without a link or error', () => {
  vi.stubGlobal('useState', () => ({ value: 'en' }))
  const from = { handle: 'fw:fw-alpha:2.1#A-1', citation: 'A-1', version: 'fw:fw-alpha:2.1' }
  const units = [
    { kind: 'mapping', edge: { kind: 'control_law' as const, from, to: { country: 'vn', key: 'vn:vbpl:invented-1', anchor: 'dieu-\uD800#bad', release: '20990101' }, relation: 'related' as const, source: 'reviewed-knowledge', resolved: true } },
  ]
  const wrapper = mount(FrameworkUnits, { props: { handle: from.handle, units }, global: { stubs: { NuxtLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } } })
  expect(wrapper.text()).toContain('Legal provision')
  expect(wrapper.text()).toContain('vn:vbpl:invented-1#dieu-\uD800#bad')
  const links = wrapper.findAll('a').map(link => link.attributes('href'))
  expect(links.some(href => href?.includes('/vn/documents/'))).toBe(false)
  vi.unstubAllGlobals()
})
