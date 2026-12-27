export type Edge = { place: string, side: 'upper' | 'lower', at: number, closed: boolean }
type Bound = Omit<Edge, 'place'>

const flip = ({ side, at, closed }: Bound): Bound => ({ side: side === 'upper' ? 'lower' : 'upper', at, closed: !closed })
const below = (at: number, closed: boolean): Bound => ({ side: 'upper', at, closed })
const above = (at: number, closed: boolean): Bound => ({ side: 'lower', at, closed })
const mirrored: Record<string, string> = { '<': '>', '<=': '>=', '>': '<', '>=': '<=' }

function compared(sign: string, at: number): Bound[] {
  if (sign.startsWith('=')) return [below(at, true), above(at, true)]
  return [sign.startsWith('<') ? below(at, sign === '<=') : above(at, sign === '>=')]
}

function pixels(length: string) {
  const sum = length.replace(/(\d*\.?\d+)(px|rem|em)\b/g, (_, value, unit) => String(Number(value) * (unit === 'px' ? 1 : 16))).replaceAll('calc', '')
  if (!/^[\d\s.()+*/-]+$/.test(sum)) throw new Error(`cannot read the length ${length}`)
  return Number(new Function(`return ${sum}`)())
}

function feature(text: string): Bound[] {
  if (!/\bwidth\b/.test(text)) return []
  const named = /^\s*(?:(min|max)-)?width\s*:(.+)$/.exec(text)
  if (named) return compared({ min: '>=', max: '<=' }[named[1]!] ?? '=', pixels(named[2]!))
  const range = /^(?:([^<>=]+)([<>]=?|=))?\s*width\s*(?:([<>]=?|=)([^<>=]+))?$/.exec(text)
  if (!range || !(range[2] || range[3])) throw new Error(`cannot read the condition ${text}`)
  return [
    ...range[2] ? compared(mirrored[range[2]] ?? '=', pixels(range[1]!)) : [],
    ...range[3] ? compared(range[3], pixels(range[4]!)) : [],
  ]
}

function condition(text: string): Bound[] {
  const found: Bound[] = []
  let [depth, from, open, wholeNegated] = [0, 0, 0, false]
  for (let at = 0; at < text.length; at++) {
    if (text[at] === ',' && depth === 0) [from, wholeNegated] = [at + 1, false]
    if (text[at] === '(' && depth++ === 0) open = at
    if (text[at] !== ')' || depth === 0 || --depth > 0) continue
    const lead = text.slice(from, open)
    if (/\bnot\s+[a-z]/.test(lead)) wholeNegated = true
    const inner = text.slice(open + 1, at)
    const bounds = /^\s*(?:\(|not\b)/.test(inner) ? condition(inner) : feature(inner)
    found.push(.../\bnot\s*$/.test(lead) !== wholeNegated ? bounds.map(flip) : bounds)
    from = at + 1
  }
  if (depth > 0) throw new Error(`cannot read the condition ${text}`)
  return found
}

function scripted(text: string): Bound[] {
  const found: Bound[] = []
  const number = String.raw`(\d[\d_]*(?:\.\d+)?)`
  const read = (value: string) => Number(value.replaceAll('_', ''))
  const rest = text
    .replace(new RegExp(String.raw`(?<![\w.]|[-+*/]\s*)${number}\s*([<>]=?|===?)\s*(?:window\.)?innerWidth\b(?!\s*[-+*/])`, 'g'), (_, value, sign) => {
      found.push(...compared(mirrored[sign] ?? '=', read(value)))
      return ''
    })
    .replace(new RegExp(String.raw`(?<![-+*/!]\s*|!\s*\(\s*)\b(?:window\.)?innerWidth\s*([<>]=?|===?)\s*${number}(?![\w.]|\s*[-+*/])`, 'g'), (_, sign, value) => {
      found.push(...compared(sign, read(value)))
      return ''
    })
  const unread = /.*\binnerWidth\b.*/.exec(rest)
  if (unread) throw new Error(`cannot read the comparison ${unread[0].trim()}`)
  return found
}

export function themeBreakpoints(theme: string) {
  return new Map(Array.from(theme.matchAll(/--breakpoint-([\w-]+)\s*:\s*([^;}]+)/g), ([, name, value]) => [name!, pixels(value!)]))
}

function variants(text: string, breakpoints: Map<string, number>): Bound[] {
  const name = String.raw`(not-)?(?:(min|max)-)?(?:(${[...breakpoints.keys()].join('|')})|(?<=m(?:in|ax)-)\[([^\]\s]+)\])`
  return [
    ...text.matchAll(new RegExp(String.raw`(?<=^|[\s"'\x60:])${name}:(?=[\w[(!*@-])`, 'g')),
    ...text.matchAll(new RegExp(String.raw`@variant\s+${name}(?=[\s{])`, 'g')),
  ].map(([, not, side, key, length]) => {
    const at = key ? breakpoints.get(key)! : pixels(length!.replaceAll('_', ' '))
    const bound = side === 'max' ? below(at, false) : above(at, true)
    return not ? flip(bound) : bound
  })
}

const unreadable = [
  /\b(?:documentElement|scrollingElement|document\.body|visualViewport|screen)\b[?!]?\.(?:getBoundingClientRect\(\)\.)?(?:(?:client|offset|avail)W|w)idth\b/,
  /\bouterWidth\b/,
  /\{[^{}]*(?:W|\bw)idth\b[^{}]*\}\s*=\s*(?:window\.)?(?:document\.(?:documentElement|scrollingElement|body)|visualViewport|screen|window)\b/,
  /(?<!\{\s*height\b[^{},]*\}\s*=\s*)\buseWindowSize\s*\(/,
  /\buseBreakpoints\s*\(/,
  /(?<=^|[\s"'`:])(?:not-)?@(?:[\w-]+|(?:m(?:in|ax)-)?\[[^\]\s]+\])(?:\/[\w-]+)?:(?=[\w[(!*@-])(?![\w.:-]*=)/m,
  /@variant\s+(?:not-)?@/,
]

export function edges(place: string, text: string, breakpoints: Map<string, number>): Edge[] {
  const queries: string[] = []
  const rest = text.replace(/@(?:media|container)\b([^{;"'`]*)/gi, (_, query) => {
    queries.push(query.replace(/\/\*[\s\S]*?\*\//g, ' ').replaceAll('_', ' '))
    return ''
  })
  queries.push(...rest.split(/["'`\n]/).filter(part => /\(\s*(?:m(?:in|ax)-width\s*:|width\s*(?:[:=]|[<>]=?)\s*(?:[\d.]|calc|var|\$|$)|[^()]*(?:px|em|\))\s*(?:=|[<>]=?)\s*width\b|calc\([^<>=]*(?:=|[<>]=?)\s*width\b)/i.test(part)))
  try {
    const unread = unreadable.map(form => form.exec(text)).find(Boolean)
    if (unread) throw new Error(`cannot read the width in ${unread[0]}`)
    return [...queries.flatMap(query => condition(query.toLowerCase())), ...scripted(text), ...variants(text, breakpoints)].map(bound => ({ place, ...bound }))
  } catch (cause) {
    throw new Error(`${place}: ${(cause as Error).message}`, { cause })
  }
}

export function gaps(found: Edge[]) {
  const lower = found.filter(edge => edge.side === 'lower')
  return found.filter(edge => edge.side === 'upper').flatMap(upper => lower
    .filter(edge => edge.at === upper.at ? !edge.closed && !upper.closed : edge.at > upper.at && edge.at - upper.at <= 1)
    .map(edge => `${upper.place} ends at ${upper.at}px, ${edge.place} starts at ${edge.at}px`))
}
