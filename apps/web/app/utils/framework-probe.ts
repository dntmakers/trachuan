export function createFrameworkProbe(request: () => Promise<boolean>) {
  let pending: Promise<boolean | null> | null = null
  let generation = 0
  function probe(): Promise<boolean | null> {
    if (pending) return pending
    const current = generation
    try {
      pending = request().catch(() => false).then(value => current === generation ? value : null).finally(() => {
        if (current === generation) pending = null
      })
      return pending
    } catch { return Promise.resolve(false) }
  }
  function invalidate() { generation++; pending = null }
  return { probe, invalidate }
}
