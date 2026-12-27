export function focusPlace(place: Element | null | undefined, options?: FocusOptions) {
  if (!(place instanceof HTMLElement)) return
  place.tabIndex = -1
  place.focus(options)
}
