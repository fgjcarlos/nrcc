import type { Page } from '@playwright/test'
import { envelope } from '../helpers'

export async function installResticMocks(page: Page) {
  const saved: Record<string, unknown>[] = []
  const actions: string[] = []
  await page.route(/\/api\/backups\/restic\/(config|status|retention|initialize|test)|\/api\/backups\/provider\/snapshots/, async (route) => {
    const path = new URL(route.request().url()).pathname.replace('/api', '')
    const method = route.request().method()
    const json = (data: unknown) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(envelope(data as Record<string, unknown>)) })
    if (method === 'GET' && path === '/backups/restic/config') return json({ enabled: true, repositoryType: 'sftp', repository: 'sftp:backup@example.test:/repo', accessKeyConfigured: false, secretKeyConfigured: false, accountIdConfigured: false, applicationKeyConfigured: false, passwordConfigured: true, usernameConfigured: true, backendPasswordConfigured: true, sshPrivateKeyConfigured: true, sshKnownHostsConfigured: true })
    if (method === 'GET' && path === '/backups/restic/status') return json({ enabled: true, snapshotCount: 0, repositorySizeBytes: 0, keepDaily: 0, keepWeekly: 0, keepMonthly: 0 })
    if (method === 'GET' && path === '/backups/provider/snapshots') return json({ provider: 'restic', snapshots: [] })
    if (method === 'PUT' && path === '/backups/restic/config') {
      saved.push(route.request().postDataJSON() as Record<string, unknown>)
      return json({ enabled: true, repositoryType: 'sftp', repository: 'sftp:backup@example.test:/repo', accessKeyConfigured: false, secretKeyConfigured: false, accountIdConfigured: false, applicationKeyConfigured: false, passwordConfigured: true, usernameConfigured: true, backendPasswordConfigured: true, sshPrivateKeyConfigured: true, sshKnownHostsConfigured: true })
    }
    if (method === 'POST' && path.endsWith('/initialize')) { actions.push('initialize'); return json({ success: true, provider: 'restic' }) }
    if (method === 'POST' && path.endsWith('/test')) { actions.push('test'); return json({ success: true, provider: 'restic' }) }
    return route.continue()
  })
  return { saved, actions }
}
