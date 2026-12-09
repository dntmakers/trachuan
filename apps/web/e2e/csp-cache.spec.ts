import { expect, test } from './test'


test('cached and fresh pages hydrate and navigate without CSP violations', async ({ page }) => {
  const violations: string[] = []
  page.on('console', message => {
    if (message.text().includes('Content Security Policy')) violations.push(message.text())
  })
  for (let i = 0; i < 2; i++) {
    const response = await page.goto('/')
    expect(response?.headers()['content-security-policy']).toContain("script-src 'self'")
    await page.getByRole('button', { name: 'English' }).click()
    await expect(page.getByRole('button', { name: 'Tiếng Việt' })).toBeVisible()
    await page.getByRole('banner').getByRole('link', { name: 'Connect' }).click()
    await expect(page).toHaveURL(/\/connect$/)
    await page.context().clearCookies()
  }
  expect(violations).toEqual([])
})
