import { expect, test } from '@playwright/test'
import { login } from '../helpers'

// The command palette is a combobox over a scrollable listbox. Keyboard
// selection must keep the active option inside the listbox: with 15 commands
// on a 390x844 phone the list is ~448px tall and the last options overflow.

test.describe('command palette keyboard selection stays visible', () => {
  test.use({ viewport: { width: 390, height: 844 } })

  test('arrowing to the last command scrolls it into the listbox', async ({ page }) => {
    await login(page)
    await page.getByRole('button', { name: /command palette/i }).click()
    const listbox = page.getByRole('listbox')
    await expect(listbox).toBeVisible()

    const options = page.getByRole('option')
    const count = await options.count()
    expect(count).toBeGreaterThan(10)

    for (let i = 1; i < count; i++) await page.keyboard.press('ArrowDown')

    const active = page.locator('[role="option"][aria-selected="true"]')
    const listBox = await listbox.boundingBox()
    const activeBox = await active.boundingBox()
    expect(listBox).not.toBeNull()
    expect(activeBox).not.toBeNull()

    // The active option must be fully inside the listbox viewport.
    expect(activeBox!.y).toBeGreaterThanOrEqual(listBox!.y)
    expect(activeBox!.y + activeBox!.height).toBeLessThanOrEqual(listBox!.y + listBox!.height)
  })
})
