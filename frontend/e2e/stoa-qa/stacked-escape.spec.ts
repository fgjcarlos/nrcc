import { expect, test } from '@playwright/test'
import { login } from '../helpers'

// Two stacked modals: the mobile nav drawer (z-50) and the command palette
// (z-70). Escape must dismiss only the top layer; today both close at once,
// so a user who cancels the palette loses the drawer they were in.

test.describe('stacked modals dismiss one layer at a time', () => {
  test.use({ viewport: { width: 390, height: 844 } })

  test('Escape on the command palette leaves the drawer open', async ({ page }) => {
    await login(page)
    await page.getByRole('button', { name: /open main navigation/i }).click()
    const drawer = page.getByRole('dialog', { name: /main navigation/i })
    await expect(drawer).toBeVisible()

    await page.keyboard.press('Control+k')
    const palette = page.getByRole('dialog', { name: /command palette/i })
    await expect(palette).toBeVisible()

    await page.keyboard.press('Escape')
    await expect(palette).toBeHidden()
    await expect(drawer).toBeVisible()

    // The drawer is top-most again: the layer below re-claims Escape, so a
    // stale token cleanup cannot leave it un-dismissable.
    await page.keyboard.press('Escape')
    await expect(drawer).toBeHidden()
  })
})
