export function createFrameworkProbe(request: (signal: AbortSignal) => Promise<boolean>, limit: number) {
  let pending: Promise<boolean | null> | null = null
  let generation = 0
  function ask(): Promise<boolean> {
    const controller = new AbortController()
    let timer: ReturnType<typeof setTimeout> | undefined
    const answer = request(controller.signal)
    const late = new Promise<boolean>((resolve) => { timer = setTimeout(() => { resolve(false); controller.abort() }, limit) })
    return Promise.race([answer, late]).catch(() => false).finally(() => clearTimeout(timer))
  }
  function probe(): Promise<boolean | null> {
    if (pending) return pending
    const current = generation
    try {
      pending = ask().then(value => current === generation ? value : null).finally(() => {
        if (current === generation) pending = null
      })
      return pending
    } catch { return Promise.resolve(false) }
  }
  function invalidate() { generation++; pending = null }
  return { probe, invalidate }
}
