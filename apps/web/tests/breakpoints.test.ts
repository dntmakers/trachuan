import { readdirSync, readFileSync } from 'node:fs'
import { expect, it } from 'vitest'

type Edge = { place: string, side: 'upper' | 'lower', at: number, closed: boolean }

function edges(place: string, text: string): Edge[] {
  const number = String.raw`(\d*\.?\d+)(px|rem|em)`
  const px = (value: string, unit: string) => Number(value) * (unit === 'px' ? 1 : 16)
  const found: Edge[] = []
  for (const [, side, value, unit] of text.matchAll(new RegExp(String.raw`\(\s*(min|max)-width\s*:\s*${number}\s*\)`, 'g'))) found.push({ place, side: side === 'max' ? 'upper' : 'lower', at: px(value!, unit!), closed: true })
  for (const [, sign, value, unit] of text.matchAll(new RegExp(String.raw`\bwidth\s*([<>]=?)\s*${number}`, 'g'))) found.push({ place, side: sign![0] === '<' ? 'upper' : 'lower', at: px(value!, unit!), closed: sign!.length === 2 })
  for (const [, value, unit, sign] of text.matchAll(new RegExp(String.raw`${number}\s*([<>]=?)\s*width\b`, 'g'))) found.push({ place, side: sign![0] === '>' ? 'upper' : 'lower', at: px(value!, unit!), closed: sign!.length === 2 })
  return found
}

function gaps(found: Edge[]) {
  const lower = found.filter(edge => edge.side === 'lower')
  return found.filter(edge => edge.side === 'upper').flatMap(upper => lower
    .filter(edge => edge.at === upper.at ? !edge.closed && !upper.closed : edge.at > upper.at && edge.at - upper.at <= 1)
    .map(edge => `${upper.place} ends at ${upper.at}px, ${edge.place} starts at ${edge.at}px`))
}

it.each([
  ['@media (max-width: 767px) {} @media (min-width: 768px) {}', 1],
  ['@media (max-width: 1023px) {} @media (min-width: 64rem) {}', 1],
  ['@media (width <= 899.98px) {} @media (900px <= width) {}', 1],
  ['matchMedia("(max-width: 499px)"); matchMedia("(width >= 500px)")', 1],
  ['@media (width < 640px) {} @media (width > 640px) {}', 1],
  ['@media (width < 768px) {} @media (width >= 768px) and (width < 1024px) {} @media (min-width: 64rem) {}', 0],
  ['@media (max-width: 1100px) {} @media (max-width: 1199px) {}', 0],
])('finds the gaps in %s', (text, count) => {
  expect(gaps(edges('sample', text))).toHaveLength(count)
})

it('leaves no width between two layouts', () => {
  const files = readdirSync('app', { recursive: true, encoding: 'utf8' }).filter(name => /\.(css|vue|ts)$/.test(name))
  const found = files.flatMap(name => edges(name, readFileSync(`app/${name}`, 'utf8')))
  expect(found.length).toBeGreaterThan(20)
  expect(gaps(found)).toEqual([])
})
