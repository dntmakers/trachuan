import { expect, test, type Page } from './test'
import { leastRadius, measure } from './measure'

async function replaceAfterQuery(page: Page, times: number) {
  await page.setContent('<button style="height: 44px">Fixture</button>')
  await page.evaluate(times => {
    const query = Document.prototype.querySelectorAll
    let left = times
    Document.prototype.querySelectorAll = function (this: Document, selector: string) {
      const found = query.call(this, selector)
      if (left > 0 && found.length) {
        left--
        queueMicrotask(() => found[0]!.replaceWith(found[0]!.cloneNode(true)))
      }
      return found
    } as typeof query
  }, times)
}

test('an element replaced during a read is read again', async ({ page }) => {
  await replaceAfterQuery(page, 2)
  expect((await measure(page.locator('button'))).map(item => item.height)).toEqual([44])
})

test('a set that keeps being replaced fails with the reason', async ({ page }) => {
  await replaceAfterQuery(page, Number.MAX_SAFE_INTEGER)
  await expect(measure(page.locator('button'))).rejects.toThrow('were replaced during')
})

test('only a chip with several lines of text may have corners smaller than a pill', async ({ page }) => {
  await page.setContent(['chip', 'reader-relation-chip', 'btn'].flatMap(name => ['Fixture', 'Fixture<br>text'].map(text => `<button class="${name}" style="height: 60px; border-radius: 22px">${text}</button>`)).join(''))
  expect((await measure(page.locator('button'))).map(leastRadius)).toEqual([30, 22, 30, 22, 30, 30])
})
