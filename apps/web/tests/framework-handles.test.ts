import { describe, expect, it } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { controlHandle, controlPath, frameworkNext, lawProvisionPath, versionPath } from '../app/utils/framework-handles'
import { safeNext } from '../app/api/next'

describe('framework identities', () => {
  it.each(['A 1', 'A (1)', 'A/1', 'A#1', 'A%1', '.', '..'])('round trips citation %s', (citation) => {
    const path = controlPath('fw:fw-alpha:2.1#ignored', citation)
    expect(new URL(path!, 'https://example.test').searchParams.get('citation')).toBe(citation)
    expect(safeNext(path!)).toBe(path)
    expect(controlHandle('fw-alpha', '2.1', citation)).toBe(`fw:fw-alpha:2.1#${Array.from(citation, char => /[A-Za-z0-9.()_~-]/.test(char) ? char : `%${char.charCodeAt(0).toString(16).toUpperCase().padStart(2, '0')}`).join('')}`)
  })
  it('falls back through the version to frameworks', () => {
    const path = controlPath('fw:fw-alpha:2.1', 'A\\1')!
    expect(frameworkNext(path)).toBe(versionPath('fw:fw-alpha:2.1'))
    expect(frameworkNext(`/frameworks/${'a'.repeat(512)}/2.1/control?citation=A`)).toBe('/frameworks')
  })
})

it('keeps a citation after Nuxt normalizes the incoming query', () => {
  const path = '/frameworks/fw-alpha/2.1/control?citation=A+(1)/%23%25'
  expect(frameworkNext(path)).toBe('/frameworks/fw-alpha/2.1/control?citation=A+%281%29%2F%23%25')
})

it.each(['A?1', 'A%3F1'])('keeps a question mark in citation %s', (citation) => {
  const input = `/frameworks/fw-alpha/2.1/control?citation=${citation}`
  const expected = '/frameworks/fw-alpha/2.1/control?citation=A%3F1'
  expect(frameworkNext(input)).toBe(expected)
  expect(safeNext(input)).toBe(expected)
  expect(new URL(frameworkNext(input), 'https://example.test').searchParams.get('citation')).toBe('A?1')
})

describe('lawProvisionPath', () => {
  it.each([
    ['dieu-5', '/vn/documents/vn:vbpl:invented-1?release=20990101#dieu-5'],
    ['dieu-10/khoan-1', '/vn/documents/vn:vbpl:invented-1?release=20990101#dieu-10/khoan-1'],
    ['dieu-5/diem-đ', '/vn/documents/vn:vbpl:invented-1?release=20990101#dieu-5/diem-%C4%91'],
  ])('accepts canonical law anchor %s', (anchor, want) => {
    expect(lawProvisionPath('vn', 'vn:vbpl:invented-1', anchor, '20990101')).toBe(want)
  })

  it.each([
    ['hash', 'dieu-5#extra'],
    ['query', 'dieu-5?x=1'],
    ['percent', 'dieu-5%20'],
    ['backslash', 'dieu-5\\x'],
    ['dot-dot segment', 'dieu-5/..'],
    ['dot-dot in value', 'dieu-5..6'],
    ['ascii uppercase', 'Dieu-5'],
    ['unicode uppercase', 'dieu-5/diem-Đ'],
    ['empty', ''],
    ['lone surrogate', 'dieu-\uD800'],
    ['ambiguous suffix', 'dieu-5~2'],
  ])('refuses malformed anchor (%s) without throwing', (_name, anchor) => {
    expect(() => lawProvisionPath('vn', 'vn:vbpl:invented-1', anchor, '20990101')).not.toThrow()
    expect(lawProvisionPath('vn', 'vn:vbpl:invented-1', anchor, '20990101')).toBeUndefined()
  })

  it('delivers a decoded non-ASCII anchor and release query through vue-router', async () => {
    const path = lawProvisionPath('vn', 'vn:vbpl:invented-1', 'dieu-5/khoan-2/diem-đ', '20990101')
    expect(path).toBe('/vn/documents/vn:vbpl:invented-1?release=20990101#dieu-5/khoan-2/diem-%C4%91')
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/:pathMatch(.*)*', component: { template: '<div />' } }],
    })
    await router.push(path!)
    expect(router.currentRoute.value.hash.slice(1)).toBe('dieu-5/khoan-2/diem-đ')
    expect(router.currentRoute.value.query.release).toBe('20990101')
  })
})
