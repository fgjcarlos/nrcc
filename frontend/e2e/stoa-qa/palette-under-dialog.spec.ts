import { expect, test } from '@playwright/test'
import { login } from '../helpers'

// Review round 1 on PR #1173 (global Ctrl+K). The shared Dialog renders at
// z-[100], above the command palette's z-[70]. Opening the palette with Ctrl+K
// while a dialog is up would register it as the open-order top-most layer, so
// the first Escape would dismiss the palette nobody can see and leave the
// visible dialog needing a second press. The shortcut must not stack the
// palette under a dialog, and one Escape must still close the dialog.

test.describe('command palette does not open under an open dialog', () => {
  test('Ctrl+K leaves the restart dialog as the only modal and one Escape closes it', async ({ page }) => {
    await login(page)

    const trigger = page.getByRole('button', { name: 'Restart', exact: true })
    await trigger.focus()
    await page.keyboard.press('Enter')

    const dialog = page.getByRole('dialog', { name: 'Restart Node-RED?' })
    await expect(dialog).toBeVisible()

    await page.keyboard.press('Control+k')
    const palette = page.getByRole('dialog', { name: /command palette/i })
    await expect(palette).toBeHidden()

    await page.keyboard.press('Escape')
    await expect(dialog).toBeHidden()
    // The Escape closed the visible dialog; it must not have gone to a palette
    // that opened behind it.
    await expect(palette).toBeHidden()
  })
})
