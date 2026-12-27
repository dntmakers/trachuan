import { afterEach, expect, it, vi } from 'vitest'
import { createFrameworkProbe } from '../app/utils/framework-probe'

afterEach(() => vi.useRealTimers())

it('checks again after availability changes', async () => {
  const request = vi.fn().mockResolvedValueOnce(true).mockResolvedValueOnce(false)
  const { probe } = createFrameworkProbe(request, 300)
  expect(await probe()).toBe(true)
  expect(await probe()).toBe(false)
  expect(request).toHaveBeenCalledTimes(2)
})

it('checks again after a failure', async () => {
  const request = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(true)
  const { probe } = createFrameworkProbe(request, 300)
  expect(await probe()).toBe(false)
  expect(await probe()).toBe(true)
  expect(request).toHaveBeenCalledTimes(2)
})

it('discards an old in-flight answer and probes the new account', async () => {
  let finish!: (available: boolean) => void
  const request = vi.fn().mockImplementationOnce(() => new Promise<boolean>(resolve => { finish = resolve })).mockResolvedValueOnce(false)
  const { probe, invalidate } = createFrameworkProbe(request, 300)
  const old = probe()
  invalidate()
  const current = probe()
  expect(request).toHaveBeenCalledTimes(2)
  expect(await current).toBe(false)
  finish(true)
  expect(await old).toBeNull()
})

it('keeps the new request in flight when the old request finishes', async () => {
  let finishOld!: (available: boolean) => void
  let finishNew!: (available: boolean) => void
  const request = vi.fn()
    .mockImplementationOnce(() => new Promise<boolean>(resolve => { finishOld = resolve }))
    .mockImplementationOnce(() => new Promise<boolean>(resolve => { finishNew = resolve }))
  const { probe, invalidate } = createFrameworkProbe(request, 300)
  const old = probe()
  invalidate()
  const current = probe()
  finishOld(true)
  expect(await old).toBeNull()
  const concurrent = probe()
  expect(request).toHaveBeenCalledTimes(2)
  finishNew(true)
  expect(await Promise.all([current, concurrent])).toEqual([true, true])
})

it('shares an in-flight request', async () => {
  let finish!: (available: boolean) => void
  const request = vi.fn(() => new Promise<boolean>(resolve => { finish = resolve }))
  const { probe } = createFrameworkProbe(request, 300)
  const first = probe()
  const second = probe()
  expect(request).toHaveBeenCalledOnce()
  finish(true)
  expect(await Promise.all([first, second])).toEqual([true, true])
})

it.each([300, 100])('gives up after %i ms, stops the request and drops its late answer', async (limit) => {
  vi.useFakeTimers()
  let finish!: (available: boolean) => void
  let signal!: AbortSignal
  const { probe } = createFrameworkProbe((given) => { signal = given; return new Promise<boolean>((resolve) => { finish = resolve }) }, limit)
  const settled = vi.fn()
  void probe().then(settled)
  await vi.advanceTimersByTimeAsync(limit - 1)
  expect(settled).not.toHaveBeenCalled()
  await vi.advanceTimersByTimeAsync(1)
  expect(settled).toHaveBeenCalledWith(false)
  expect(signal.aborted).toBe(true)
  finish(true)
  await vi.advanceTimersByTimeAsync(0)
  expect(settled).toHaveBeenCalledOnce()
})

it('leaves no timer after an answer in time', async () => {
  vi.useFakeTimers()
  const { probe } = createFrameworkProbe(async () => true, 300)
  expect(await probe()).toBe(true)
  expect(vi.getTimerCount()).toBe(0)
})
