import { computed, onMounted, shallowRef, watch } from 'vue'
import { useElementSize } from '@vueuse/core'

export function useHeaderClearance() {
  const header = shallowRef<HTMLElement | null>(null)
  onMounted(() => { header.value = document.querySelector<HTMLElement>('.site-header') })
  const { height } = useElementSize(header, undefined, { box: 'border-box' })
  watch(height, () => {
    const target = document.getElementById(window.location.hash.slice(1))
    if (!target?.closest('.fw-text')) return
    const top = target.getBoundingClientRect().top
    if (top >= 0 && top < parseFloat(getComputedStyle(target).scrollMarginTop)) target.scrollIntoView()
  }, { flush: 'post', once: true })
  return computed(() => height.value ? { '--site-header-height': `${height.value}px` } : undefined)
}
