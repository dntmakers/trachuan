import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h, ref, Suspense, type Component } from 'vue'
import { vi } from 'vitest'

export async function mountPage(page: Component, options: Parameters<typeof mount>[1] = {}) {
  vi.stubGlobal('useAsyncData', async (_key: string, read: () => Promise<unknown>) => ({ data: ref(await read()), clear: () => {} }))
  const wrapper = mount(defineComponent({ render: () => h(Suspense, null, { default: () => h(page) }) }), options)
  await vi.waitFor(() => { if (!wrapper.element.nodeName.startsWith('#')) return; throw new Error('The page is still waiting') })
  await flushPromises()
  return wrapper
}
