// @vitest-environment happy-dom
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { keepCorpusFocus } from '../app/utils/corpus-focus'

let shown: 'phone' | 'desktop'
let cross: () => void
let stop: () => void
const query = vi.fn()
const link = (id: string) => document.querySelector<HTMLElement>(`#${id} a`)!

beforeEach(() => {
  document.body.innerHTML = '<nav class="fw-corpus" id="phone"><a href="/frameworks/search">1</a></nav><nav class="fw-corpus" id="desktop"><a href="/frameworks/search">2</a></nav>'
  shown = 'desktop'
  for (const id of ['phone', 'desktop']) link(id).getClientRects = () => (shown === id ? [{}] : []) as unknown as DOMRectList
  query.mockImplementation(() => ({ addEventListener: (_type: string, moved: () => void) => { cross = moved }, removeEventListener: vi.fn() }))
  vi.stubGlobal('matchMedia', query)
  stop = keepCorpusFocus()
})
afterEach(() => { stop(); vi.unstubAllGlobals() })

it('watches the boundary without a gap', () => {
  expect(query).toHaveBeenCalledWith('(width < 768px)')
})

it('keeps the link when only the window loses focus', () => {
  link('desktop').focus()
  link('desktop').dispatchEvent(new FocusEvent('focusout', { bubbles: true }))
  expect(document.activeElement).toBe(link('desktop'))
  shown = 'phone'
  cross()
  expect(document.activeElement).toBe(link('phone'))
})

it('forgets the link when the reader leaves it', () => {
  link('desktop').focus()
  link('desktop').blur()
  shown = 'phone'
  cross()
  expect(document.activeElement).toBe(document.body)
})

it('ignores focus on something that is not an element', () => {
  const failed = vi.fn()
  window.addEventListener('error', failed)
  expect(() => document.dispatchEvent(new FocusEvent('focusin'))).not.toThrow()
  expect(failed).not.toHaveBeenCalled()
  window.removeEventListener('error', failed)
})
