// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import FrameworkUnits from '../app/components/FrameworkUnits.vue'
import { controlHandle } from '../app/utils/framework-handles'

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

it('renders edges with no returned evidence identically whether absent or withheld, unlike edges with evidence', () => {
  vi.stubGlobal('useState', () => ({ value: 'en' }))
  const baseEdge = { kind: 'cross_version' as const, from: { handle: 'fw:fw-beta:1.0#A', citation: 'A', version: 'fw:fw-beta:1.0' }, to: { citation: 'B', version: '2.1', code: 'fw-alpha' }, relation: 'related' as const, source: 'Synthetic source', resolved: false }
  const withEvidenceEdge = { ...baseEdge, evidence: 'Synthetic evidence.' }
  const withheldEdge = JSON.parse(JSON.stringify({ ...withEvidenceEdge, evidence: undefined })) as typeof baseEdge
  const absent = mount(FrameworkUnits, { props: { handle: baseEdge.from.handle, units: [{ kind: 'mapping', edge: baseEdge }] }, global: { stubs: { NuxtLink: true } } })
  const withheld = mount(FrameworkUnits, { props: { handle: baseEdge.from.handle, units: [{ kind: 'mapping', edge: withheldEdge }] }, global: { stubs: { NuxtLink: true } } })
  const withEvidence = mount(FrameworkUnits, { props: { handle: baseEdge.from.handle, units: [{ kind: 'mapping', edge: withEvidenceEdge }] }, global: { stubs: { NuxtLink: true } } })
  expect(withheld.html()).toBe(absent.html())
  expect(withEvidence.html()).not.toBe(absent.html())
  expect(withEvidence.get('.fw-source').text()).toBe('Synthetic evidence.')
  expect(absent.find('.fw-source').exists()).toBe(false)
  expect(absent.text()).toContain('A · this control')
  expect(absent.text()).toContain('Synthetic source')
  expect(absent.text().toLowerCase()).not.toContain('evidence')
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

it('joins split mapping evidence delivered across two units into one row', () => {
  vi.stubGlobal('useState', () => ({ value: 'en' }))
  const baseEdge = {
    kind: 'cross_version' as const,
    from: { handle: 'fw:fw-alpha:2.1#A-1', citation: 'A-1', version: 'fw:fw-alpha:2.1' },
    to: { handle: 'fw:fw-beta:1.0#B-1', citation: 'B-1', version: 'fw:fw-beta:1.0' },
    relation: 'related' as const,
    source: 'Synthetic split source',
    resolved: true,
  }
  const units = [
    { kind: 'mapping' as const, part: 1, parts: 2, edge: { ...baseEdge, evidence: 'First part of ' } },
    { kind: 'mapping' as const, part: 2, parts: 2, edge: { ...baseEdge, evidence: 'joined evidence.' } },
  ]
  const wrapper = mount(FrameworkUnits, { props: { handle: 'fw:fw-alpha:2.1#A-1', units }, global: { stubs: { NuxtLink: true } } })
  expect(wrapper.findAll('.fw-row')).toHaveLength(1)
  expect(wrapper.get('.fw-source').text()).toBe('First part of joined evidence.')
  vi.unstubAllGlobals()
})

it.each([
  ['en', 'this control', 'moved to'],
  ['vi', 'mục kiểm soát này', 'chuyển sang'],
] as const)('marks the current control end as plain text and keeps from, relation, to order in %s', (language, marker, relationLabel) => {
  vi.stubGlobal('useState', () => ({ value: language }))
  const from = { handle: 'fw:fw-alpha:2.1#A-1', citation: 'A-1', version: 'fw:fw-alpha:2.1', title: 'Old control' }
  const to = { handle: 'fw:fw-alpha:2.1#A-2', citation: 'A-2', version: 'fw:fw-alpha:2.1', title: 'New control' }
  const edge = { kind: 'within_version' as const, from, to, relation: 'moved-to' as const, source: 'Synthetic withdrawal', resolved: true }
  const stubs = { NuxtLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } }

  const incoming = mount(FrameworkUnits, { props: { handle: to.handle, units: [{ kind: 'mapping', edge }] }, global: { stubs } })
  const incomingLinks = incoming.findAll('a')
  expect(incomingLinks).toHaveLength(1)
  expect(incomingLinks[0]!.text()).toBe('A-1')
  expect(incomingLinks[0]!.attributes('href')).toBe('/frameworks/fw-alpha/2.1/control?citation=A-1')
  const incomingText = incoming.get('.fw-row').text()
  expect(incomingText).toContain(`A-2 · ${marker}`)
  expect(incomingText.split(marker)).toHaveLength(2)
  expect(incomingLinks[0]!.element.closest('p')?.textContent).not.toContain(marker)
  expect(incomingText.indexOf('A-1')).toBeLessThan(incomingText.indexOf(relationLabel))
  expect(incomingText.indexOf(relationLabel)).toBeLessThan(incomingText.indexOf('A-2'))

  const outgoing = mount(FrameworkUnits, { props: { handle: from.handle, units: [{ kind: 'mapping', edge }] }, global: { stubs } })
  const outgoingLinks = outgoing.findAll('a')
  expect(outgoingLinks).toHaveLength(1)
  expect(outgoingLinks[0]!.text()).toBe('A-2')
  expect(outgoingLinks[0]!.attributes('href')).toBe('/frameworks/fw-alpha/2.1/control?citation=A-2')
  const outgoingText = outgoing.get('.fw-row').text()
  expect(outgoingText).toContain(`A-1 · ${marker}`)
  expect(outgoingText.split(marker)).toHaveLength(2)
  expect(outgoingLinks[0]!.element.closest('p')?.textContent).not.toContain(marker)
  expect(outgoingText.indexOf('A-1')).toBeLessThan(outgoingText.indexOf(relationLabel))
  expect(outgoingText.indexOf(relationLabel)).toBeLessThan(outgoingText.indexOf('A-2'))

  const lawEdge = {
    kind: 'control_law' as const,
    from,
    to: { country: 'vn', key: 'vn:vbpl:invented-1', anchor: 'dieu-5/khoan-2/diem-đ', release: '20990101' },
    relation: 'related' as const,
    source: 'reviewed-knowledge',
    resolved: true,
    evidence: 'Synthetic law quote.',
  }
  const controlLaw = mount(FrameworkUnits, { props: { handle: from.handle, units: [{ kind: 'mapping', edge: lawEdge }] }, global: { stubs } })
  const lawLinks = controlLaw.findAll('a')
  expect(lawLinks).toHaveLength(1)
  expect(lawLinks[0]!.text()).toBe('vn:vbpl:invented-1#dieu-5/khoan-2/diem-đ')
  expect(lawLinks[0]!.attributes('href')).toBe('/vn/documents/vn:vbpl:invented-1?release=20990101#dieu-5/khoan-2/diem-%C4%91')
  const lawText = controlLaw.get('.fw-row').text()
  expect(lawText).toContain(`A-1 · ${marker}`)
  expect(lawText.split(marker)).toHaveLength(2)
  expect(lawLinks[0]!.element.closest('p')?.textContent).not.toContain(marker)
  const toIndex = lawText.indexOf('vn:vbpl:invented-1#dieu-5/khoan-2/diem-đ')
  const sourceIndex = lawText.indexOf('reviewed-knowledge')
  const evidenceIndex = lawText.indexOf('Synthetic law quote.')
  expect(toIndex).toBeGreaterThan(-1)
  expect(toIndex).toBeLessThan(sourceIndex)
  expect(sourceIndex).toBeLessThan(evidenceIndex)
  vi.unstubAllGlobals()
})

it('matches a percent-encoded control handle built with controlHandle', () => {
  vi.stubGlobal('useState', () => ({ value: 'en' }))
  const pageHandle = controlHandle('fw-alpha', '2.1', 'A (1)')!
  expect(pageHandle).toBe('fw:fw-alpha:2.1#A%20(1)')
  const from = { handle: pageHandle, citation: 'A (1)', version: 'fw:fw-alpha:2.1' }
  const to = { handle: 'fw:fw-beta:1.0#B-1', citation: 'B-1', version: 'fw:fw-beta:1.0' }
  const edge = { kind: 'cross_version' as const, from, to, relation: 'related' as const, source: 'Synthetic encoded', resolved: true }
  const wrapper = mount(FrameworkUnits, { props: { handle: pageHandle, units: [{ kind: 'mapping', edge }] }, global: { stubs: { NuxtLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } } })
  const links = wrapper.findAll('a')
  expect(links).toHaveLength(1)
  expect(links[0]!.text()).toBe('B-1')
  expect(links[0]!.attributes('href')).toBe('/frameworks/fw-beta/1.0/control?citation=B-1')
  const rowText = wrapper.get('.fw-row').text()
  expect(rowText).toContain('A (1) · this control')
  expect(rowText.split('this control')).toHaveLength(2)
  expect(links[0]!.element.closest('p')?.textContent).not.toContain('this control')
  vi.unstubAllGlobals()
})
