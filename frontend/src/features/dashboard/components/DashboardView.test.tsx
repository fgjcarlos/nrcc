import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { DashboardView } from './DashboardView'
import * as dashboardHooks from '../hooks'
import { useAuth } from '@/features/auth/hooks/useAuth'
import type { DashboardData } from '../types'

vi.mock('../hooks', () => ({
  useDashboardData: vi.fn(),
  useDashboardActions: vi.fn(),
}))
vi.mock('@/features/auth/hooks/useAuth', () => ({ useAuth: vi.fn() }))
const libraryUpdates = vi.hoisted(() => ({ list: [] as { name: string; installed: string; latest: string; updateAvailable: boolean }[] }))
vi.mock('@/features/libraries/services', () => ({
  libraryService: { getUpdates: vi.fn(() => Promise.resolve(libraryUpdates.list)) },
}))
vi.mock('@/features/backups/services/resticBackupService', () => ({
  resticBackupService: { getStatus: vi.fn().mockResolvedValue({ enabled: true, snapshotCount: 9, repositorySizeBytes: 0 }) },
}))

const hoursAgo = (h: number) => new Date(Date.now() - h * 3_600_000).toISOString()

const healthy = (): DashboardData => ({
  system: {
    resourceScope: 'host',
    cpu: { usage: 14, cores: 4, available: true },
    memory: { total: 8_589_934_592, used: 2_147_483_648, free: 6_442_450_944, usagePercent: 25, available: true },
    disk: { total: 107_374_182_400, used: 91_268_055_040, free: 16_106_127_360, usagePercent: 85, available: true },
    uptime: 3600,
    platform: 'linux',
    hostname: 'nrcc-host',
    nodeRedVersion: '5.0.6',
  },
  config: { adminAuth: true, httpNodeAuth: true, httpStaticAuth: true, requireHttps: true, uiPort: 1880 },
  host: { ready: true, nodeRed: { detected: true, running: true, version: '5.0.6' } } as DashboardData['host'],
  runtime: { status: 'running', uptime: 3 * 86_400 + 4 * 3600, restartCount: 2 },
  backups: {
    scheduler: { enabled: true, scheduled: true, schedule: 'daily', customSchedule: '', activeSpec: '0 2 * * *', nextRunAt: '', lastRunAt: '', lastSuccessAt: '' },
    storage: { totalBackups: 12, totalSize: 1_048_576, manualCount: 4, autoCount: 8, preRestoreCount: 0 },
    latestBackup: { id: 'b1', name: 'nightly', type: 'auto', createdAt: hoursAgo(3), triggeredBy: 'scheduler', fileCount: 3, totalSize: 10 },
    recentEvents: [{ id: 'e1', type: 'auto-create', status: 'success', occurredAt: hoursAgo(3), backupName: 'nightly' }],
  },
  metrics: [
    { timestamp: 'a', available: true, cpuPercent: 10, memoryPercent: 24, diskPercent: 85 },
    { timestamp: 'b', available: true, cpuPercent: 14, memoryPercent: 25, diskPercent: 85 },
  ],
  restarts: [{ timestamp: hoursAgo(1), exitCode: 137, attempt: 1, maxAttempts: 5 }],
  backupList: [],
  dockerSuccess: true,
  dockerLoading: false,
  dockerError: false,
})

const actions = { setPendingConfirm: vi.fn(), handleOpenNodeRed: vi.fn() }

function renderDashboard(data: DashboardData, role: 'admin' | 'viewer' = 'admin') {
  vi.mocked(dashboardHooks.useDashboardData).mockReturnValue(data)
  vi.mocked(useAuth).mockReturnValue({ user: { role } } as ReturnType<typeof useAuth>)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <DashboardView />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('DashboardView (direction A board)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(dashboardHooks.useDashboardActions).mockReturnValue({
      pendingConfirm: false,
      isRestarting: false,
      isStartStopping: false,
      setPendingConfirm: actions.setPendingConfirm,
      handleRestartConfirm: vi.fn(),
      handleStartNodeRed: vi.fn(),
      handleStopNodeRed: vi.fn(),
      handleOpenNodeRed: actions.handleOpenNodeRed,
    })
  })

  it('heads the page with the runtime state, version and uptime', () => {
    renderDashboard(healthy())
    expect(screen.getByRole('heading', { level: 1, name: 'Overview' })).toBeInTheDocument()
    expect(screen.getByRole('status', { name: 'Node-RED status: Running' })).toBeInTheDocument()
    expect(screen.getByTestId('overview-runtime-meta')).toHaveTextContent('Node-RED 5.0.6 · up 3d 4h')
  })

  it('shows each resource as a figure with its trend and worded level', () => {
    renderDashboard(healthy())
    const cpu = screen.getByTestId('stat-cpu')
    expect(cpu).toHaveTextContent('14%')
    expect(cpu).toHaveTextContent('4 cores · host')
    expect(within(cpu).getByTestId('sparkline')).toBeInTheDocument()
    const disk = screen.getByTestId('stat-disk')
    expect(disk).toHaveTextContent('85%')
    expect(disk).toHaveTextContent('High')
    expect(screen.getByTestId('stat-restarts')).toHaveTextContent('1Last 24 h · 2 in total')
  })

  it('says nothing needs attention on a healthy instance', () => {
    renderDashboard(healthy())
    expect(screen.getByTestId('overview-attention')).toHaveTextContent('Nothing needs you right now.')
  })

  it('nudges an admin about package updates, last', async () => {
    libraryUpdates.list = [
      { name: 'a', installed: '1.0.0', latest: '1.1.0', updateAvailable: true },
      { name: 'b', installed: '2.0.0', latest: '3.0.0', updateAvailable: true },
      { name: 'c', installed: '1.0.0', latest: '1.0.0', updateAvailable: false },
    ]
    renderDashboard(healthy())
    const item = await screen.findByTestId('attention-libraryUpdates')
    expect(item).toHaveTextContent('2 packages can be updated')
    expect(within(item).getByRole('link', { name: 'Review updates' })).toHaveAttribute('href', '/node-red/libraries')
    libraryUpdates.list = []
  })

  it('lists risks with why they matter and the page that fixes them', () => {
    const data = healthy()
    data.config = { ...data.config, adminAuth: false }
    data.backups = { ...data.backups!, latestBackup: undefined }
    renderDashboard(data)
    const attention = screen.getByTestId('overview-attention')
    expect(within(attention).getByText('The editor has no password')).toBeInTheDocument()
    expect(within(attention).getByRole('link', { name: 'Protect the editor' })).toHaveAttribute('href', '/configuration/security')
    expect(within(attention).getByRole('link', { name: 'Create a backup' })).toHaveAttribute('href', '/backups')
    expect(screen.getByTestId('overview-restore-point')).toHaveTextContent('Nothing to restore yet.')
  })

  it('states what can be restored and the off-host copy for admins', async () => {
    renderDashboard(healthy())
    expect(screen.getByTestId('overview-restore-point')).toHaveTextContent('You can restore to the state from 3 hours ago.')
    expect(within(screen.getByTestId('overview-backup-strip')).getAllByRole('listitem')).toHaveLength(14)
    expect(await screen.findByText('9 snapshots')).toBeInTheDocument()
  })

  it('reads the four security surfaces from the backend keys', () => {
    const data = healthy()
    data.config = { ...data.config, requireHttps: false }
    renderDashboard(data)
    expect(screen.getByTestId('security-adminAuth')).toHaveTextContent('On')
    expect(screen.getByTestId('security-requireHttps')).toHaveTextContent('Off')
    expect(within(screen.getByTestId('overview-security')).getByText('Partial')).toBeInTheDocument()
  })

  it('merges backups and restarts in recent activity, newest first', () => {
    renderDashboard(healthy())
    const items = screen.getAllByTestId('activity-item')
    expect(items[0]).toHaveTextContent('Node-RED restarted · exit 137')
    expect(items[1]).toHaveTextContent('Automatic backup · nightly')
  })

  it('never invents values before the data arrives', () => {
    renderDashboard({ dockerSuccess: false, dockerLoading: true, dockerError: false })
    expect(screen.getByRole('status', { name: 'Node-RED status: Not reported' })).toBeInTheDocument()
    expect(screen.getByTestId('stat-cpu')).toHaveTextContent('—')
    expect(screen.getByTestId('stat-cpu')).toHaveTextContent('Not reported')
    expect(screen.getByTestId('overview-restore-point')).toHaveTextContent('Backups are not reported.')
    expect(screen.getByTestId('security-adminAuth')).toHaveTextContent('Not reported')
  })

  it('keeps Restart for admins behind its confirmation', async () => {
    renderDashboard(healthy())
    await userEvent.click(screen.getByTestId('overview-restart'))
    expect(actions.setPendingConfirm).toHaveBeenCalledWith(true)
    await userEvent.click(screen.getByRole('button', { name: /Open editor/ }))
    expect(actions.handleOpenNodeRed).toHaveBeenCalled()
  })

  it('hides Restart and the off-host copy from viewers', () => {
    renderDashboard(healthy(), 'viewer')
    expect(screen.queryByTestId('overview-restart')).not.toBeInTheDocument()
    expect(screen.queryByText('Off-host copy')).not.toBeInTheDocument()
  })
})
