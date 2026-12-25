// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import CorpusControl from '../app/components/CorpusControl.vue'

afterEach(() => vi.unstubAllGlobals())

it.each([
  ['vi', 'law', 'Kho tra cứu', ['Văn bản pháp luật', 'Khung kiểm soát']],
  ['en', 'frameworks', 'Collection', ['Legal documents', 'Control frameworks']],
] as const)('links both corpora without a query in %s', (language, current, name, labels) => {
  vi.stubGlobal('useState', () => ({ value: language }))
  const wrapper = mount(CorpusControl, { props: { current }, global: { stubs: { NuxtLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } } })
  expect(wrapper.find('select').exists()).toBe(false)
  expect(wrapper.get('nav').attributes('aria-label')).toBe(name)
  const links = wrapper.findAll('nav a')
  expect(links.map(link => link.text())).toEqual(labels)
  expect(links.map(link => link.attributes('href'))).toEqual(['/vn/search', '/frameworks/search'])
  expect(links.map(link => link.attributes('aria-current'))).toEqual(current === 'law' ? ['page', undefined] : [undefined, 'page'])
})
