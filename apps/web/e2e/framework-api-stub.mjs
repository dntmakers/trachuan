import { frameworkTextFixture } from './framework-text-stub.mjs'

const alpha = 'fw:fw-alpha:2.1'
const beta = 'fw:fw-beta:1.0'
const base = { release: '20990101', access_set_version: 'synthetic', retrieval_recipe_status: 'measured' }
const encoded = 'A%20(1)%2F%23%25'
const earlier = 'fw:fw-alpha:2.0'
const counts = { controls: 1, edges_resolved: 0, edges_unresolved: 0 }
const version = (code, number, readable) => ({ code, version: number, name: `Synthetic ${code}`, publisher: 'Synthetic publisher', access: code === 'fw-alpha' ? 'licensed' : 'free', readable, ...(code === 'fw-alpha' ? { lineage: { supersedes: earlier } } : {}) })
const versionStatus = (readable, access) => ({ ...counts, readable, access, ...(access === 'licensed' ? { lineage: { supersedes: earlier } } : {}), ...(readable ? { sources: [{ name: 'Synthetic source', text_source: 'synthetic', text_complete: true }] } : {}) })
const error = code => ({ error: { code, message: code } })
export function frameworkFixture(request, response) {
  const url = new URL(request.url, 'http://fixture.invalid')
  if (!url.pathname.startsWith('/api/v1/frameworks')) return false
  const cookies = request.headers.cookie || ''
  if (!cookies.includes('framework-fixture=')) return false
  const mode = /framework-fixture=([^;]+)/.exec(cookies)?.[1] || 'mixed'
  const send = (status, value) => { response.writeHead(status, { 'content-type': 'application/json', 'cache-control': 'no-store' }); response.end(JSON.stringify(value)); return true }
  if (mode === 'off') return send(404, error('not_found'))
  if (url.pathname === '/api/v1/frameworks' && mode === 'broken') return send(503, error('unavailable'))
  if (mode === 'down' && /\/(versions|controls)\//.test(url.pathname)) return send(503, error('unavailable'))
  const alphaReadable = mode === 'full'
  const betaReadable = true
  const versions = { [alpha]: versionStatus(alphaReadable, 'licensed'), [beta]: versionStatus(betaReadable, 'free') }
  const frameworks = { [alpha]: version('fw-alpha', '2.1', alphaReadable), [beta]: version('fw-beta', '1.0', betaReadable) }
  if (mode === 'reduced') { delete versions[beta]; delete frameworks[beta] }
  if (url.pathname === '/api/v1/frameworks' && mode === 'held') { setTimeout(() => send(200, { ...base, versions }), 3000); return true }
  if (url.pathname === '/api/v1/frameworks' && request.method === 'GET') return send(200, { ...base, versions, totals: { controls: mode === 'reduced' ? 1 : 2, edges_resolved: 0, edges_unresolved: 0 }, ...(mode === 'unavailable' ? { access_unavailable: true } : {}) })
  if (url.pathname === '/api/v1/frameworks/gaps') return send(200, { ...base, gaps: url.searchParams.getAll('versions').includes(alpha) ? [{ kind: 'title_missing', version: alpha, detail: 'Synthetic gap' }] : [] })
  if (url.pathname.startsWith('/api/v1/frameworks/versions/')) {
    const handle = decodeURIComponent(url.pathname.slice('/api/v1/frameworks/versions/'.length))
    const entry = frameworks[handle]
    if (!entry) return send(200, { ...base, items: [{ error: 'not_found', complete: false }] })
    return send(200, { ...base, items: [{ handle, complete: true, units: [{ kind: 'head', version: entry }, { kind: 'outline', outline: { citation: 'A (1)/#%', kind: 'control', title: 'Synthetic title' } }] }] })
  }
  if (url.pathname.startsWith('/api/v1/frameworks/controls/')) {
    const handle = decodeURIComponent(url.pathname.slice('/api/v1/frameworks/controls/'.length))
    const prefix = handle.split('#')[0]
    const laidOut = frameworkTextFixture(handle, frameworks[prefix], url.searchParams.get('next'))
    if (laidOut) return send(200, { ...base, items: [laidOut] })
    const entry = frameworks[prefix]
    if (!entry) return send(200, { ...base, items: [{ error: 'not_found', complete: false }] })
    if (url.searchParams.get('next')) return send(200, { ...base, items: [{ handle, complete: true, units: [{ kind: 'outline', outline: { citation: 'A (1)/#%.2', kind: 'control', title: 'Synthetic later child' } }] }] })
    const head = { handle, citation: 'A (1)/#%', kind: 'control', title: 'Synthetic title', path: ['A', 'A (1)'], access: entry.access, text_withheld: !entry.readable, lineage: { supersedes: `${earlier}#${encoded}` } }
    const from = { handle, citation: 'A (1)/#%', version: alpha, title: 'Synthetic title' }
    const edges = [
      { kind: 'cross_version', from, to: { handle: `${beta}#B`, citation: 'B', version: beta, title: 'Synthetic mapped title' }, relation: 'related', source: 'Synthetic mapping', resolved: true },
      { kind: 'cross_version', from, to: { code: 'fw-delta', citation: 'C', version: '3' }, relation: 'intersects', source: 'Synthetic mapping', resolved: false },
      { kind: 'control_law', from, to: { country: 'vn', key: 'vn:vbpl:invented-1', anchor: 'dieu-5/khoan-2', release: '20990101' }, relation: 'related', source: 'Synthetic mapping', resolved: true },
    ].map(edge => ({ kind: 'mapping', edge }))
    const text = entry.readable ? [{ kind: 'title_original', text: 'Synthetic publisher title' }, { kind: 'body', text: 'Synthetic publisher body' }] : []
    return send(200, { ...base, items: [{ handle, complete: false, next: 'synthetic-next', units: [{ kind: 'head', head }, ...text, ...edges, { kind: 'outline', outline: { citation: 'A (1)/#%.1', kind: 'control', title: 'Synthetic child' } }] }] })
  }
  if (url.pathname === '/api/v1/frameworks/search' && request.method === 'POST') {
    const hit = (handle, entry) => ({ handle: `${handle}#A`, citation: 'A', kind: 'control', title: 'Synthetic title', mappings: 0, text_withheld: !entry.readable, lookup: true, ...(entry.readable ? { snippet: 'Synthetic snippet' } : {}) })
    let raw = ''
    request.on('data', (chunk) => { raw += chunk })
    request.on('end', () => {
      const { query, cursor } = JSON.parse(raw)
      if (query === 'nothing') return send(200, { ...base, abstain: true, reason: 'no_hits' })
      send(200, { ...base, abstain: query === 'weak', ...(query === 'weak' ? { reason: 'low_confidence' } : {}), ...(cursor ? {} : { next_cursor: 'synthetic-cursor' }), frameworks, hits: Object.entries(frameworks).map(([handle, entry]) => hit(handle, entry)) })
    })
    return true
  }
  return send(404, error('not_found'))
}
