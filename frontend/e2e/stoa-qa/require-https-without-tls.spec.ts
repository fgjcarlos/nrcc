import { expect, test } from '@playwright/test'
import { hostStatus } from '../../src/test/msw/fixtures'
import { envelope, login } from '../helpers'

// nrcc#38 / Stoa#80: requireHttps without a TLS listener is invalid and is shown as a field error.
test('requireHttps without a TLS key and certificate is reported invalid', async ({ page }) => {
  await login(page)
  const editableStatus = {
    ...hostStatus,
    nodeRed: { ...hostStatus.nodeRed, version: '5.0.6' },
    nodeRedBinary: { ...hostStatus.nodeRedBinary, version: '5.0.6' },
    configuration: {
      ...hostStatus.configuration,
      runtimeVersion: '5.0.6',
      adapter: 'nodered-5',
      catalogVersion: '5.0.6',
      mode: 'editable',
      editable: true,
    },
  }
  await page.route(/\/api\/bootstrap\/status/, (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(envelope(editableStatus)),
    }),
  )
  await page.route('**/api/config', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(
        envelope({ uiPort: 1880, uiHost: '127.0.0.1', projectsEnabled: true, requireHttps: true }),
      ),
    }),
  )
  await page.goto('/configuration')
  await page.reload()
  await page.getByRole('tab', { name: 'TLS & Secrets' }).click()
  await expect(page.getByText('Needs a TLS key and certificate')).toBeVisible()
})
