import { onMounted, shallowRef, type Ref } from 'vue'
import { useResizeObserver } from '@vueuse/core'

export function useHeaderClearance(root: Ref<HTMLElement | undefined>) {
  const header = shallowRef<HTMLElement | null>(null)
  let placed = false
  onMounted(() => { header.value = document.querySelector<HTMLElement>('.site-header') })
  useResizeObserver(header, () => {
    if (!root.value || !header.value) return
    root.value.style.setProperty('--site-header-height', `${header.value.getBoundingClientRect().height}px`)
    if (placed) return
    placed = true
    const target = document.getElementById(window.location.hash.slice(1))
    if (!target || !root.value.contains(target)) return
    const top = target.getBoundingClientRect().top
    if (top >= 0 && top < parseFloat(getComputedStyle(target).scrollMarginTop)) target.scrollIntoView()
  })
}
