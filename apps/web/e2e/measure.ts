import { expect, type Locator } from '@playwright/test'

const reads = 10

function readOnce(set: Locator) {
  return set.evaluateAll(elements => elements.map(element => {
    const style = getComputedStyle(element)
    const box = element.getBoundingClientRect()
    const range = document.createRange()
    range.selectNodeContents(element)
    const textWidth = range.getBoundingClientRect().width
    const textRects = range.getClientRects().length
    const tops = new Set<number>()
    const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT)
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      if (!node.textContent?.trim()) continue
      range.selectNodeContents(node)
      for (const rect of range.getClientRects()) tops.add(Math.round(rect.top))
    }
    const classes = Array.from(element.classList, name => `.${name}`).join('')
    return {
      connected: element.isConnected,
      element: `${element.tagName.toLowerCase()}${classes} "${element.textContent!.trim().replace(/\s+/g, ' ').slice(0, 40)}"`,
      tag: element.tagName,
      chip: element.matches('.chip, .reader-relation-chip'),
      ghost: element.matches('.ghost-button'),
      inResultCard: element.closest('.result-card') !== null,
      width: box.width,
      height: box.height,
      radius: parseFloat(style.borderTopLeftRadius),
      decoration: style.textDecorationLine,
      background: style.backgroundColor,
      borderTopWidth: style.borderTopWidth,
      fontSize: style.fontSize,
      whiteSpace: style.whiteSpace,
      fits: element.scrollWidth <= element.clientWidth,
      textWidth,
      textRects,
      textLines: tops.size,
    }
  }))
}

export function leastRadius({ chip, height, textLines }: { chip: boolean, height: number, textLines: number }) {
  return (chip && textLines > 1 ? Math.min(height, 44) : height) / 2
}

export async function measure(set: Locator) {
  for (let read = 0; read < reads; read++) {
    const items = await readOnce(set)
    if (items.every(item => item.connected)) return items
  }
  throw new Error(`Elements of ${set} were replaced during each of ${reads} reads`)
}

export async function measureSome(set: Locator, context: string) {
  const items = await measure(set)
  expect(items.length, `${context}: no element matches ${set}`).toBeGreaterThan(0)
  return items
}
