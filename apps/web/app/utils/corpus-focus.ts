export function keepCorpusFocus(): () => void {
  const media = window.matchMedia('(max-width: 767px)')
  const shown = (element: Element) => element.getClientRects().length > 0
  let last: HTMLElement | null = null
  function entered(event: FocusEvent) { last = (event.target as Element).closest<HTMLElement>('.fw-corpus a') }
  function left() { if (last && shown(last)) last = null }
  function moved() {
    const active = document.activeElement
    if (!last || shown(last) || (active !== last && active !== document.body)) return
    const path = last.getAttribute('href')
    const twin = [...document.querySelectorAll<HTMLElement>('.fw-corpus a')].find(link => shown(link) && link.getAttribute('href') === path)
    twin?.focus()
  }
  document.addEventListener('focusin', entered)
  document.addEventListener('focusout', left)
  media.addEventListener('change', moved)
  return () => {
    document.removeEventListener('focusin', entered)
    document.removeEventListener('focusout', left)
    media.removeEventListener('change', moved)
  }
}
