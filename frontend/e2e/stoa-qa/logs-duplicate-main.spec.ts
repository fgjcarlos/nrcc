import { expect, test } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'
import { installApiMocks, login } from '../helpers'

/**
 * Runtime logs renders a second `<main>` inside the shell's `main#main-content`,
 * so the document exposes two nested main landmarks. A screen-reader user
 * walking landmarks hears "main" twice and the page's own main is not a
 * top-level landmark.
 */
test.use({ viewport: { width: 1440, height: 900 } })

test('Runtime logs exposes a single top-level main landmark', async ({ page }) => {
  await login(page)
  await page.getByRole('navigation', { name: 'Main navigation' }).getByRole('link', { name: 'Node-RED' }).click()
  await page.getByRole('navigation', { name: 'Section navigation' }).getByRole('link', { name: 'Runtime logs' }).click()
  await expect(page.getByRole('heading', { name: 'Runtime logs', level: 1 })).toBeVisible()

  expect(await page.locator('main').count()).toBe(1)

  const { violations } = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
    .analyze()
  const landmark = violations.filter((v) => v.id.startsWith('landmark-')).map((v) => ({
    id: v.id,
    targets: v.nodes.map((n) => n.target),
  }))
  expect(landmark).toEqual([])
})
