import { expect, test } from '@playwright/test'
import { envelope, installApiMocks, login } from './helpers'
import { hostStatus } from '../src/test/msw/fixtures'
import { installResticMocks } from './fixtures/restic'

test.describe('NRCC smoke E2E flows with fixture API', () => {
  test('setup flow creates the first administrator without host side effects', async ({ page }) => {
    await installApiMocks(page, 'setup-required')
    await page.goto('/setup')
    await page.getByLabel('Username').fill('admin')
    await page.getByLabel('Setup token').fill('0'.repeat(64))
    await page.getByLabel('Password', { exact: true }).fill('password123')
    await page.getByLabel('Confirm Password').fill('password123')
    await page.getByRole('button', { name: 'Create account and continue' }).click()
    // Issue #763: setup lands on the canonical /overview surface.
    await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()
  })

  test('login flow opens the dashboard with representative status responses', async ({ page }) => {
    await login(page)
    // Slice D replaces the SystemHealthCard heading with the three
    // operational tiles (Security posture, Node-RED health, Backup
    // health). Asserting the new tile headlines keeps the spirit of
    // "representative status responses on /overview".
    await expect(page.getByText('Security posture')).toBeVisible()
    await expect(page.getByText('Node-RED health')).toBeVisible()
    await expect(page.getByText('Backup health')).toBeVisible()
    // Issue #676 promoted the Runtime card (with Restart/Open actions) out of
    // the metric row; QuickActionsCard was removed in favor of those buttons.
    // Slice D moved the same Restart/Open actions into NodeRedHealthTile.
    await expect(page.getByRole('button', { name: 'Restart' })).toBeVisible()
    // T8: the editor action names what it opens.
    await expect(page.getByRole('button', { name: 'Open Node-RED editor', exact: true })).toBeVisible()
  })

  test('restart flow drives the real Restart button and shows the success toast', async ({ page }) => {
    await login(page)
    await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()
    await page.getByRole('button', { name: 'Restart' }).click()
    await expect(page.getByRole('heading', { name: 'Restart Node-RED?' })).toBeVisible()
    await page.getByRole('button', { name: 'Yes, restart' }).click()
    await expect(page.getByText('Node-RED restarted')).toBeVisible()
  })

  test('backup creation uses fixture responses', async ({ page }) => {
    await login(page)
    await installResticMocks(page)
    // T6: the sidebar label equals the page heading ("Backups"). Overview
    // also links to /backups ("Open Backups") — scope to the sidebar so
    // Playwright's strict-mode locators resolve to one element.
    await page.getByTestId('app-sidebar').getByRole('link', { name: 'Backups', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'Backups', exact: true })).toBeVisible()
    await page.getByRole('button', { name: /Create backup now/ }).first().click()
    await expect(page.getByRole('button', { name: 'Manual smoke backup' })).toBeVisible()
  })

  test('restore dry path requires confirmation and triggers a real restore', async ({ page }) => {
    await login(page)
    await installResticMocks(page)
    await page.goto('/backups')
    await expect(page.getByRole('button', { name: 'Manual smoke backup' })).toBeVisible()
    await page.locator('button[title="Restore"]').first().click()
    const dialog = page.getByRole('dialog', { name: 'Restore backup' })
    await expect(dialog).toBeVisible()
    // Enter in the token field submits the dialog form once the word matches.
    const confirmation = dialog.getByLabel('Type "restore" to confirm')
    await confirmation.fill('restore')
    await confirmation.press('Enter')
    await expect(page.getByText('Restore dry path completed in test mode')).toBeVisible()
  })

  test('critical navigation pages render with fixture API data', async ({ page }) => {
    await login(page)
    await installResticMocks(page)
    // Reach each route directly. Doing page.goto / url avoids race conditions
    // where the previous view is still tearing down when the next link click
    // fires (Backups in particular was catching the next nav mid-render).
    // Issue #763 focused navigation on configuration operations: /flows and
    // /files were removed (they redirect to /overview) and /updates and
    // /libraries moved under /maintenance/*. Exercise the canonical routes.
    const pages: Array<{ url: string; heading: string }> = [
      { url: '/overview', heading: 'Overview' },
      { url: '/bootstrap', heading: 'Host & environment' },
      { url: '/configuration', heading: 'Configuration' },
      { url: '/backups', heading: 'Backups' },
      { url: '/environment', heading: 'Environment variables' },
      { url: '/maintenance/updates', heading: 'Updates' },
      { url: '/maintenance/libraries', heading: 'Libraries' },
    ]

    for (const { url, heading } of pages) {
      await page.goto(url)
      await expect(page.getByRole('heading', { name: heading, exact: true })).toBeVisible()
    }

    // /profile is reached from the UserMenu, not the sidebar.
    await page.goto('/overview')
    await page.getByRole('button', { name: /open user menu/i }).click()
    await page.getByRole('menuitem', { name: 'Profile' }).click()
    await expect(page.getByRole('heading', { name: 'Profile' })).toBeVisible()
  })

  test('admin registers a local JavaScript library with fixture API mocks', async ({ page }) => {
    await login(page)
    let registered: { alias: string; entryPoint: string; size: number; updatedAt: string } | null = null
    let uploadBody = ''
    let initialListStatus: number | undefined
    page.on('response', (response) => {
      if (response.request().method() === 'GET' && new URL(response.url()).pathname === '/api/libraries/local' && initialListStatus === undefined) {
        initialListStatus = response.status()
      }
    })
    await page.route('**/api/libraries/local**', async (route) => {
      const request = route.request()
      if (request.method() === 'GET' && registered) {
        await route.fulfill({ contentType: 'application/json', body: JSON.stringify(envelope([registered])) })
      } else if (request.method() === 'PUT') {
        uploadBody = request.postData() ?? ''
        registered = { alias: 'smokeHelper', entryPoint: 'index.js', size: 23, updatedAt: '2026-01-01T00:00:00.000Z' }
        await route.fulfill({ contentType: 'application/json', body: JSON.stringify(envelope(registered)) })
      } else {
        await route.fallback()
      }
    })
    await page.goto('/maintenance/libraries')
    await page.getByLabel('Alias', { exact: true }).fill('smokeHelper')
    await page.getByLabel('Upload JavaScript file').setInputFiles({
      name: 'index.js',
      mimeType: 'text/javascript',
      buffer: Buffer.from('module.exports = true;'),
    })
    await page.getByRole('button', { name: 'Register local library' }).click()
    await expect(page.getByRole('cell', { name: 'smokeHelper', exact: true })).toBeVisible()
    expect(initialListStatus).toBe(200)
    expect(uploadBody).toContain('name="kind"\r\n\r\nsingle')
    expect(uploadBody).toContain('name="file"; filename="index.js"')
    expect(uploadBody).toContain('module.exports = true;')
  })

  test('admin configures SFTP credentials and initializes/tests with browser API mocks', async ({ page }) => {
    await login(page)
    const restic = await installResticMocks(page)
    await page.goto('/backups')
    await expect(page.getByRole('heading', { name: 'Off-host (Restic)' })).toBeVisible()
    const username = page.getByLabel('Backend username')
    await expect(username).toHaveValue('')
    await expect(page.getByLabel('Backend password')).toHaveValue('')
    await expect(page.getByLabel('SFTP private key')).toHaveValue('')
    await expect(page.getByLabel('SFTP known hosts')).toHaveValue('')
    await username.fill('backup-user')
    await page.getByLabel('SFTP private key').fill('new-private-key')
    await page.getByRole('button', { name: 'Save repository' }).click()
    await expect.poll(() => restic.saved.length).toBe(1)
    expect(restic.saved[0]).toMatchObject({ username: 'backup-user', sshPrivateKey: 'new-private-key' })
    expect(restic.saved[0]).not.toHaveProperty('backendPassword')
    expect(restic.saved[0]).not.toHaveProperty('sshKnownHosts')
    await page.getByRole('button', { name: 'Initialize repository' }).click()
    await page.getByRole('button', { name: 'Test connection' }).click()
    await expect.poll(() => restic.actions).toEqual(['initialize', 'test'])
  })

  // Issue #762: editable runtime surfaces credentialSecret rotation,
  // requireHttps and the TLS https block (PR #776).
  test('configuration surfaces the Security tab with credentialSecret, requireHttps and https inputs', async ({ page }) => {
    await login(page)
    // installApiMocks ignores its `status` parameter, so we layer a
    // direct route handler. The catalog additions from PR #776 require
    // an editable adapter before the Security tab renders.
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
      route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ success: true, data: editableStatus, timestamp: new Date(0).toISOString() }) }),
    )
    await page.goto('/configuration')
    // Reload so react-query refetches bootstrap/status with the override
    // (the dashboard-time cache otherwise wins).
    await page.reload()

    // Issue #766 slice A — 'Security' tab was renamed to 'TLS & Secrets'
    // because 'Security' now refers to the dedicated top-level section.
    await page.getByRole('tab', { name: 'TLS & Secrets' }).click()
    await expect(page.getByText('Credential Encryption')).toBeVisible()
    await expect(page.getByLabel('Credential Secret')).toBeVisible()
    await expect(page.getByText('HTTPS Redirect')).toBeVisible()
    // ToggleField's label is not htmlFor-linked — match by visible text.
    await expect(page.getByText('Require HTTPS')).toBeVisible()
    await expect(page.getByText('TLS (HTTPS Listener)')).toBeVisible()
    await expect(page.getByLabel('Private Key Path')).toBeVisible()
    await expect(page.getByLabel('Certificate Path')).toBeVisible()
    await expect(page.getByLabel('CA Bundle Path')).toBeVisible()
    await expect(page.getByLabel('HTTPS Port')).toBeVisible()
    await expect(page.getByLabel('Private Key Passphrase')).toBeVisible()
  })

  test('Security Center exposes the canonical authentication surface in read-only mode', async ({ page }) => {
    await login(page)
    // Issue #766 slice E — SecurityView now renders 4 independent
    // boundary cards (Nrcc access + Node-RED admin auth + Node HTTP
    // auth + Static auth). Assert one of the boundaries surfaces the
    // read-only state instead of the old combined "Security Center"
    // heading.
    await page.goto('/security')
    await expect(page.getByRole('heading', { name: 'Node-RED admin auth' })).toBeVisible()
    // Surfaces render collapsed; open admin auth first. Read-only mode
    // keeps the Save button mounted but disabled so the operator still
    // sees the action affordance.
    await page.getByTestId('boundary-admin-auth').locator('summary').click()
    await expect(page.getByRole('button', { name: 'Save admin auth' })).toBeDisabled()
  })

  test('environment page opens with read-only requests and shows drift and pending banners', async ({ page }) => {
    await login(page)
    await page.route(/\/api\/env\/effective$/, (route) =>
      route.fulfill({
        contentType: 'application/json',
        body: JSON.stringify(envelope({
          variables: [{
            key: 'API_URL', value: 'https://x', type: 'string', encrypted: false, source: 'dotenv', managed: true,
            shadows: [{ source: 'nrcc', value: 'https://y', encrypted: false }],
          }],
          unmanaged: ['FOO', 'BAR'],
          pendingRestart: true,
          runtime: 'running',
        })),
      }),
    )
    const writes: string[] = []
    page.on('request', (request) => {
      if (request.url().includes('/api/env') && request.method() !== 'GET') writes.push(`${request.method()} ${request.url()}`)
    })

    await page.goto('/environment')

    const row = page.getByRole('row', { name: /API_URL/ })
    await expect(row).toContainText('NRCC: https://y')
    await expect(page.getByTestId('env-drift-banner')).toContainText('2 variables in Node-RED are not managed by NRCC')
    await expect(page.getByTestId('env-pending-banner')).toContainText('Pending restart')
    expect(writes).toEqual([])
  })
})
