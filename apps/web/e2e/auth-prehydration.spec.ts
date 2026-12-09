import { expect, test } from './test'

test.use({ javaScriptEnabled: false })
const pages = [
  { path: '/login?next=%2Fvn%2Fchanges', inputs: 2 },
  { path: '/login/factor', inputs: 1 },
  { path: '/signup', inputs: 1 },
  { path: '/reset', inputs: 1 },
]
for (const { path, inputs } of pages) {
  test(`${path} is disabled before hydration`, async ({ page }) => {
    await page.goto(path)
    await expect(page.locator('form fieldset')).toHaveAttribute('disabled', '')
    const fields = page.locator('form input')
    expect(await fields.count()).toBe(inputs)
    for (let index = 0; index < inputs; index++) await expect(fields.nth(index)).toBeDisabled()
    await expect(page.locator('form button.btn-primary')).toBeDisabled()
  })
}
