import { onMounted, shallowRef, type Ref } from 'vue'
import { useEventListener, useResizeObserver } from '@vueuse/core'

export function useHeaderClearance(root: Ref<HTMLElement | undefined>) {
  const header = shallowRef<HTMLElement | null>(null)
  let reading = false
  onMounted(() => { header.value = document.querySelector<HTMLElement>('.site-header') })
  useEventListener(['wheel', 'touchmove', 'pointerdown', 'keydown'], () => { reading = true }, { passive: true })
  useResizeObserver(header, () => {
    if (!root.value || !header.value) return
    const target = document.getElementById(window.location.hash.slice(1))
    const clearance = () => target ? parseFloat(getComputedStyle(target).scrollMarginTop) : 0
    const before = clearance()
    root.value.style.setProperty('--site-header-height', `${header.value.getBoundingClientRect().height}px`)
    if (reading || !target || !root.value.contains(target)) return
    const top = target.getBoundingClientRect().top
    if (top >= 0 && top <= Math.max(before, clearance()) + 1) target.scrollIntoView()
  })
}
