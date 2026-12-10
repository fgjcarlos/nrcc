import { expect, test } from '@playwright/test'
import { login } from '../helpers'

// The nav drawer is a modal (role="dialog", aria-modal="true"). A modal must
// lock the page behind it: swiping on the scrim must not scroll /overview,
// otherwise closing the drawer leaves the user somewhere else on the page.

test.describe('mobile nav drawer scroll lock', () => {
  test.use({ viewport: { width: 390, height: 844 } })

  test('the page behind the open drawer does not scroll', async ({ page }) => {
    await login(page)
    await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()

    // The "Signed in." toast spans the whole phone width and covers the menu
    // button, so Playwright retries the click through its exit animation, which
    // nudges the document by a few pixels. Wait for it to clear: that nudge is
    // the toast's, not the drawer's, and this test is about the drawer.
    await expect(page.locator('[data-sonner-toast]')).toHaveCount(0)

    expect(await page.evaluate(() => window.scrollY)).toBe(0)

    await page.getByRole('button', { name: /open main navigation/i }).click()
    await expect(page.getByRole('dialog', { name: /main navigation/i })).toBeVisible()

    // One thumb swipe on the scrim, to the right of the 256px panel.
    await page.mouse.move(360, 600)
    await page.mouse.wheel(0, 600)
    // The browser applies a wheel gesture on the next animation frame, so the
    // scroll it causes is only readable after one frame. Without this the
    // assertion samples the pre-scroll position and can pass on the bug.
    await page.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => resolve())))
    expect(await page.evaluate(() => window.scrollY)).toBe(0)
  })
})
