import { readdirSync, readFileSync } from 'node:fs'
import { expect, it } from 'vitest'
import { edges, gaps, themeBreakpoints } from './width-edges'

const sources = readdirSync('app', { recursive: true, encoding: 'utf8' }).filter(name => /\.(css|vue|ts)$/.test(name)).map(name => ({ name, text: readFileSync(`app/${name}`, 'utf8') }))
const breakpoints = themeBreakpoints([readFileSync('node_modules/tailwindcss/theme.css', 'utf8'), ...sources.map(source => source.text)].join('\n'))

it.each([
  ['@media (max-width: 767px) {} @media (min-width: 768px) {}', 1],
  ['@media (max-width: 1023px) {} @media (min-width: 64rem) {}', 1],
  ['@media (width <= 899.98px) {} @media (900px <= width) {}', 1],
  ['matchMedia("(max-width: 499px)"); matchMedia("(width >= 500px)")', 1],
  ['@media (width < 640px) {} @media (width > 640px) {}', 1],
  ['@media (width < 768px) {} @media (width >= 768px) and (width < 1024px) {} @media (min-width: 64rem) {}', 0],
  ['@media (max-width: 1100px) {} @media (max-width: 1199px) {}', 0],
  ['@media (width: 767px) {} @media (min-width: 768px) {}', 1],
  ['@media (max-width: 767px) {} @media (width = 768px) {}', 1],
  ['@media (max-width: calc(48rem - 1px)) {} @media (min-width: 48rem) {}', 1],
  ['@media (width <= calc((100px + 1.75rem) * 6 - 1px)) {} @media (width >= 768px) {}', 1],
  ['<img sizes="(max-width: 767px) 100vw, (min-width: 768px) 360px, 480px">', 1],
  ['matchMedia("not all and (width >= 768px)"); matchMedia("(calc(48rem + 1px) <= width)")', 1],
  ['if (window.innerWidth <= 767) {} @media (min-width: 768px) {}', 1],
  ['if (640 > innerWidth) {} else if (innerWidth > 640) {}', 1],
  ['if (innerWidth < 768) {} else if (innerWidth >= 768) {}', 0],
  ['<p class="max-md:hidden min-[769px]:flex" />', 1],
  ['<p class="max-[767px]:hidden dark:md:flex" />', 1],
  ['<p class="sm:max-md:hidden not-max-md:flex" />', 0],
  ['@variant max-md {} @media (width > 768px) {}', 1],
  ['@media not all and (min-width: 768px) {} @media (min-width: 769px) {}', 1],
  ['@media not all and (min-width: 768px) {} @media (min-width: 768px) {}', 0],
  ['@media (max-width: 767px) {} @media not all and (min-width: 768px) {}', 0],
  ['@media not (width >= 640px) {} @media (width > 640px) {}', 1],
  ['@media (not ((width >= 640px) and (hover))) {} @media screen, (width > 640px) {}', 1],
])('finds the gaps in %s', (text, count) => {
  expect(gaps(edges('sample', text, breakpoints))).toHaveLength(count)
})

it.each([
  '@media (min-width: var(--wide)) {}',
  '@media (width < 60vw) {}',
  '@media (min-device-width: 768px) {}',
  'matchMedia("(width < 48pt)")',
  'matchMedia(`(max-width: ${wide}px)`)',
  'matchMedia("(width < " + wide)',
  '<p class="max-[60vw]:hidden" />',
  'if (innerWidth < limit) {}',
  'if (!(innerWidth < 768)) {}',
  'if (innerWidth < 768 - 1) {}',
])('refuses a width condition it cannot read in %s', (text) => {
  expect(() => edges('sample', text, breakpoints)).toThrow(/^sample: cannot read/)
})

it('reads the widths of the Tailwind theme', () => {
  expect(Object.fromEntries(breakpoints)).toMatchObject({ sm: 640, md: 768, lg: 1024, xl: 1280 })
})

it('leaves no width between two layouts', () => {
  const found = sources.flatMap(({ name, text }) => edges(name, text, breakpoints))
  expect(found.length).toBeGreaterThan(20)
  expect(gaps(found)).toEqual([])
})
