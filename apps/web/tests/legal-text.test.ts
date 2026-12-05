// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { h } from 'vue'
import { expect, it } from 'vitest'
import LegalText from '../app/components/LegalText.vue'
import { legalCopy } from '../i18n/legal'
import { legalUpdated } from '../i18n/legal-date'

it('discloses Cloudflare processing for the admin page', () => {
  const viProvider = legalCopy('vi').privacy.find(([heading]) => heading === 'Nhà cung cấp dịch vụ')?.[1]
  const enProvider = legalCopy('en').privacy.find(([heading]) => heading === 'Service providers')?.[1]
  expect(viProvider).toContain('Cloudflare cung cấp DNS')
  expect(viProvider).toContain('Lưu lượng trang công khai không đi qua Cloudflare.')
  expect(viProvider).toContain('Chỉ trang quản trị dành cho người vận hành đi qua Cloudflare.')
  expect(viProvider).toContain('Cloudflare xử lý thông tin đăng nhập của người vận hành và danh sách tài khoản được phép đọc các bộ pháp điển có bản quyền.')
  expect(enProvider).toContain('Cloudflare provides DNS')
  expect(enProvider).toContain('Public site traffic does not pass through Cloudflare.')
  expect(enProvider).toContain("Only the operator's admin page goes through Cloudflare.")
  expect(enProvider).toContain("Cloudflare processes the operator's sign-in and the list of accounts allowed to read licensed frameworks.")
})

it('uses the approved privacy update date', () => {
  expect(legalUpdated).toBe('2026-12-05')
  expect(legalCopy('vi').updated).toBe('Cập nhật lần cuối: 5/12/2026')
  expect(legalCopy('en').updated).toBe('Last updated: 5 Dec 2026')
})

it('links the support address without changing the legal text', () => {
  for (const language of ['vi', 'en'] as const) {
    const copy = legalCopy(language)
    for (const [, text] of [...copy.privacy, ...copy.terms]) {
      const wrapper = mount({ render: () => h('p', [h(LegalText, { text })]) })
      expect(wrapper.element.textContent).toBe(text)
      const links = wrapper.findAll('a')
      expect(links).toHaveLength(text.split('support@trachuan.vn').length - 1)
      for (const link of links) expect(link.attributes('href')).toBe('mailto:support@trachuan.vn')
    }
  }
})
