import { test as base, type BrowserContext } from '@playwright/test'
import { clientAddress } from './client-address'

export * from '@playwright/test'

export const test = base.extend<{ allowNavigation429: boolean, admissionGuard: undefined }>({
  extraHTTPHeaders: [async ({ extraHTTPHeaders }, use, testInfo) => {
    await use({ ...extraHTTPHeaders, 'X-Forwarded-For': clientAddress(testInfo) })
  }, { option: true }],
  allowNavigation429: [false, { option: true }],
  admissionGuard: [async ({ browser, allowNavigation429 }, use) => {
    const refused: string[] = []
    const reason = () => `The site refused a page load with 429: ${refused.join(', ')}. Retry-After 60 means this test shares a client address (X-Forwarded-For); Retry-After 1 means too many uncached renders ran at once (docs/design/web.md, Admission).`
    const watch = (context: BrowserContext) => {
      context.on('response', response => {
        if (allowNavigation429 || response.status() !== 429 || !response.request().isNavigationRequest()) return
        refused.push(`${response.url()} (Retry-After ${response.headers()['retry-after']})`)
        void context.close({ reason: reason() })
      })
    }
    const create = browser.newContext.bind(browser)
    browser.newContext = async options => {
      const context = await create(options)
      watch(context)
      return context
    }
    try {
      await use()
    } finally {
      delete (browser as { newContext?: unknown }).newContext
    }
    if (refused.length) throw new Error(reason())
  }, { auto: true }],
})
