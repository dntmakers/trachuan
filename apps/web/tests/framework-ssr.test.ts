import { execFileSync } from 'node:child_process'
import { expect, it } from 'vitest'

function render(scriptMode: string) {
  const script = `
    import { Server } from 'node:http';
    Server.prototype.listen = function () { return this };
    process.env.NITRO_SHUTDOWN_DISABLED = '1';
    const mode = process.argv[1];
    const calls = [];
    const delays = [];
    const setTimer = globalThis.setTimeout;
    globalThis.setTimeout = (run, delay, ...rest) => { delays.push(delay); return setTimer(run, delay, ...rest) };
    globalThis.fetch = async request => {
      const url = new URL(request.url);
      calls.push({ path: url.pathname, cookie: request.headers.get('cookie') });
      if (url.pathname === '/api/v1/me') return mode === 'signed-out'
        ? new Response(null, { status: 204 })
        : new Response(JSON.stringify({ id: 1, email: 'synthetic@example.invalid', csrf_token: 'synthetic' }), { headers: { 'content-type': 'application/json' } });
      if (url.pathname === '/api/v1/frameworks' && mode === 'law-stalled') return new Promise((resolve, reject) => request.signal.addEventListener('abort', () => { calls.push({ path: 'aborted', cookie: null }); reject(new Error('aborted')) }));
      if (url.pathname === '/api/v1/frameworks' && mode.startsWith('law-')) return new Response('{}', { status: Number(mode.slice(4)), headers: { 'content-type': 'application/json' } });
      if (mode === 'available') {
        const version = { code: 'fw-alpha', version: '2.1', name: 'Synthetic fw-alpha', publisher: 'Synthetic publisher', access: 'licensed', readable: false };
        const data = url.pathname.endsWith('/gaps') ? { release: '20990101', gaps: [{ kind: 'title_missing', version: 'fw:fw-alpha:2.1', detail: 'Synthetic gap' }] } : { release: '20990101', items: [{ complete: true, units: [{ kind: 'head', version }] }] };
        return new Response(JSON.stringify(data), { headers: { 'content-type': 'application/json' } });
      }
      return new Response(JSON.stringify({ error: { code: 'not_found', message: 'missing' } }), { status: 404, headers: { 'content-type': 'application/json' } });
    };
    const { nitroApp: app } = await import('./tests/nitro-app.mjs');
    const paths = mode.startsWith('law-') ? ['/vn/search'] : mode === 'available' ? ['/frameworks/fw-alpha/2.1'] : mode === 'signed-out' ? ['/frameworks/fw-alpha/2.1/control?citation=A+%281%29%2F%23%25', '/frameworks/fw-alpha/2.1/control?citation=A%5C1', '/frameworks/' + 'a'.repeat(512) + '/2.1/control?citation=A'] : ['/frameworks', '/frameworks/search', '/frameworks/fw-alpha/2.1', '/frameworks/fw-alpha/2.1/control?citation=A'];
    const results = [];
    for (const path of paths) {
      const response = await app.localFetch(path, { redirect: 'manual', headers: { cookie: 'synthetic=1' } });
      const body = await response.text();
      results.push({ status: response.status, location: response.headers.get('location'), fixed404: body.includes('Không có trang này.'), name: body.includes('Synthetic fw-alpha'), links: body.split('fw-corpus--').length - 1, store: response.headers.get('cache-control'), mains: body.split('<main').length - 1, payload: Buffer.from(/<meta id="__NUXT_CSP_DATA__"[^>]*? content="([^"]+)"/.exec(body)?.[1] || '', 'base64').toString('utf8') });
    }
    console.log(JSON.stringify({ results, calls, delays }));
  `
  return JSON.parse(execFileSync(process.execPath, ['--input-type=module', '-e', script, scriptMode], { encoding: 'utf8' })) as { results: { status: number, location: string | null, fixed404: boolean, name: boolean, links: number, store: string | null, mains: number, payload: string }[], calls: { path: string, cookie: string | null }[], delays: (number | null)[] }
}

it('preserves a valid encoded citation in the SSR sign-in redirect', () => {
  const [result] = render('signed-out').results
  expect(result?.status).toBe(302)
  const next = new URL(result!.location!, 'http://localhost').searchParams.get('next')
  expect(next).toBe('/frameworks/fw-alpha/2.1/control?citation=A+%281%29%2F%23%25')
  expect(new URL(next!, 'http://localhost').searchParams.get('citation')).toBe('A (1)/#%')
})

it('returns the fixed HTTP 404 for every framework page when the API returns 404', () => {
  const { results } = render('signed-in')
  expect(results).toHaveLength(4)
  for (const result of results) expect(result).toMatchObject({ status: 404, fixed404: true })
})

it('loads a version and its gaps during SSR with the incoming session cookie', () => {
  const { results, calls } = render('available')
  expect(results[0]).toMatchObject({ status: 200, name: true })
  expect(calls.map(call => call.path)).toContain('/api/v1/frameworks/gaps')
  expect(calls.some(call => call.path.startsWith('/api/v1/frameworks/versions/'))).toBe(true)
  expect(calls.every(call => call.cookie === 'synthetic=1')).toBe(true)
})

it('reads the version and its gaps once and hands both to hydration', () => {
  const { results: [result], calls } = render('available')
  const paths = calls.map(call => call.path)
  expect(paths.filter(path => path.startsWith('/api/v1/frameworks/versions/'))).toHaveLength(1)
  expect(paths.filter(path => path === '/api/v1/frameworks/gaps')).toHaveLength(1)
  expect(result!.payload).toContain('Synthetic fw-alpha')
  expect(result!.payload).toContain('Synthetic gap')
  expect(result!.mains).toBe(1)
})

it('uses the version and index fallbacks for unsafe sign-in destinations', () => {
  const { results } = render('signed-out')
  const next = results.map(result => new URL(result.location!, 'http://localhost').searchParams.get('next'))
  expect(next[1]).toBe('/frameworks/fw-alpha/2.1')
  expect(next[2]).toBe('/frameworks')
})

it.each([[200, 2], [404, 0], [401, 0], [503, 0]])('asks for the frameworks once in the law search render and handles %i', (status, links) => {
  const { results: [result], calls } = render(`law-${status}`)
  expect(result).toMatchObject({ status: 200, links, store: 'no-store' })
  expect(calls.filter(call => call.path === '/api/v1/frameworks')).toEqual([{ path: '/api/v1/frameworks', cookie: 'synthetic=1' }])
})

it('holds a law search render for at most 100 ms when the frameworks read stalls', () => {
  const { results: [result], calls, delays } = render('law-stalled')
  expect(result).toMatchObject({ status: 200, links: 0 })
  expect(calls.map(call => call.path)).toContain('aborted')
  expect(delays).toContain(100)
  expect(delays).not.toContain(300)
})
