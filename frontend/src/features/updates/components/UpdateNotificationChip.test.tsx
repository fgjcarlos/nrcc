import { describe, it, expect, beforeEach, vi } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { libraryService } from '@/features/libraries/services'
import { BrowserRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { UpdateNotificationChip } from '@/features/updates/components/UpdateNotificationChip'
import * as useUpdateStatusHook from '@/features/updates/hooks'
import * as useUpdateFlowStateHook from '@/features/updates/hooks'
import React from 'react'

// Mock dependencies
const navigateSpy = vi.hoisted(() => vi.fn())
const authState = vi.hoisted(() => ({
  user: { id: 'admin', username: 'admin', role: 'admin' as 'admin' | 'viewer', createdAt: '2024-01-01T00:00:00Z' },
}))
vi.mock('@/hooks/useUpdateStatus')
vi.mock('@/features/libraries/services', () => ({
  libraryService: { getUpdates: vi.fn() },
}))
vi.mock('@/features/updates/hooks')
vi.mock('@/features/auth/hooks/useAuth', () => ({
  useAuth: () => ({ user: authState.user }),
}))
vi.mock('react-router-dom', async () => {
  const actual = await vi.importActual('react-router-dom')
  return {
    ...actual,
    useNavigate: () => navigateSpy,
  }
})

const createWrapper = () => {
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
      },
    },
  })
  return ({ children }: { children: React.ReactNode }) =>
    React.createElement(
      BrowserRouter,
      {},
      React.createElement(QueryClientProvider, { client: queryClient }, children)
    )
}

describe('UpdateNotificationChip component', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    localStorage.clear()
    authState.user = { id: 'admin', username: 'admin', role: 'admin', createdAt: '2024-01-01T00:00:00Z' }
    vi.mocked(libraryService.getUpdates).mockResolvedValue([])
    // Default mock for flow state: Idle (no active update)
    vi.spyOn(useUpdateFlowStateHook, 'useUpdateFlowState').mockReturnValue({
      data: { state: 'Idle' },
      isLoading: false,
      isError: false,
      isSuccess: true,
      status: 'success',
    } as any)
  })

  it('should render null when no update is available', () => {
    vi.spyOn(useUpdateStatusHook, 'useUpdateStatus').mockReturnValue({
      data: {
        currentVersion: '3.0.0',
        latestVersion: '3.0.0',
        updateAvailable: false,
        checkedAt: new Date().toISOString(),
      },
      isLoading: false,
      isError: false,
      isSuccess: true,
      status: 'success',
    } as any)

    const { container } = render(<UpdateNotificationChip />, {
      wrapper: createWrapper(),
    })

    expect(container.firstChild).toBeNull()
  })

  it('should render chip when update is available', async () => {
    vi.spyOn(useUpdateStatusHook, 'useUpdateStatus').mockReturnValue({
      data: {
        currentVersion: '3.0.0',
        latestVersion: '3.1.0',
        updateAvailable: true,
        checkedAt: new Date().toISOString(),
      },
      isLoading: false,
      isError: false,
      isSuccess: true,
      status: 'success',
    } as any)

    render(<UpdateNotificationChip />, {
      wrapper: createWrapper(),
    })

    expect(await screen.findByText('1 update')).toBeInTheDocument()
  })

  it('should return null when loading', () => {
    vi.spyOn(useUpdateStatusHook, 'useUpdateStatus').mockReturnValue({
      data: undefined,
      isLoading: true,
      isError: false,
      isSuccess: false,
      status: 'pending',
    } as any)

    const { container } = render(<UpdateNotificationChip />, {
      wrapper: createWrapper(),
    })

    expect(container.firstChild).toBeNull()
  })

  it('should hide chip when dismissed', () => {
    const status = {
      currentVersion: '3.0.0',
      latestVersion: '3.1.0',
      updateAvailable: true,
      checkedAt: new Date().toISOString(),
    }

    vi.spyOn(useUpdateStatusHook, 'useUpdateStatus').mockReturnValue({
      data: status,
      isLoading: false,
      isError: false,
      isSuccess: true,
      status: 'success',
    } as any)

    // Set dismissed version
    localStorage.setItem('cc-update-dismissed-version', '3.1.0')

    const { container } = render(<UpdateNotificationChip />, {
      wrapper: createWrapper(),
    })

    expect(container.firstChild).toBeNull()
  })

  it('should show again when version changes after dismissal', async () => {
    vi.spyOn(useUpdateStatusHook, 'useUpdateStatus').mockReturnValue({
      data: {
        currentVersion: '3.0.0',
        latestVersion: '3.2.0', // Different version
        updateAvailable: true,
        checkedAt: new Date().toISOString(),
      },
      isLoading: false,
      isError: false,
      isSuccess: true,
      status: 'success',
    } as any)

    // Dismissed version is different
    localStorage.setItem('cc-update-dismissed-version', '3.1.0')

    render(<UpdateNotificationChip />, {
      wrapper: createWrapper(),
    })

    // Wait for useEffect to set dismissed state
    expect(await screen.findByText('1 update')).toBeInTheDocument()
  })

  it('hides actionable update notifications from viewers', () => {
    authState.user = { id: 'viewer', username: 'viewer', role: 'viewer', createdAt: '2024-01-01T00:00:00Z' }
    vi.spyOn(useUpdateStatusHook, 'useUpdateStatus').mockReturnValue({
      data: {
        currentVersion: '3.0.0',
        latestVersion: '3.1.0',
        updateAvailable: true,
        checkedAt: new Date().toISOString(),
      },
      isLoading: false,
      isError: false,
      isSuccess: true,
      status: 'success',
    } as any)

    const { container } = render(<UpdateNotificationChip />, { wrapper: createWrapper() })

    expect(container.firstChild).toBeNull()
    expect(navigateSpy).not.toHaveBeenCalled()
  })

  it('lists Node-RED in a menu that links to the updates page', async () => {
    vi.spyOn(useUpdateStatusHook, 'useUpdateStatus').mockReturnValue({
      data: {
        currentVersion: '3.0.0',
        latestVersion: '3.1.0',
        updateAvailable: true,
        checkedAt: new Date().toISOString(),
      },
      isLoading: false,
      isError: false,
      isSuccess: true,
      status: 'success',
    } as any)

    render(<UpdateNotificationChip />, { wrapper: createWrapper() })

    await userEvent.click(await screen.findByRole('button', { name: '1 update available, open list' }))

    expect(screen.getByRole('menuitem', { name: 'Node-RED 3.1.0' })).toHaveAttribute('href', '/node-red/updates')
  })

  it('should have proper accessibility attributes', async () => {
    vi.spyOn(useUpdateStatusHook, 'useUpdateStatus').mockReturnValue({
      data: {
        currentVersion: '3.0.0',
        latestVersion: '3.1.0',
        updateAvailable: true,
        checkedAt: new Date().toISOString(),
      },
      isLoading: false,
      isError: false,
      isSuccess: true,
      status: 'success',
    } as any)

    render(<UpdateNotificationChip />, {
      wrapper: createWrapper(),
    })

    const mainButton = await screen.findByLabelText('1 update available, open list')
    const dismissButton = screen.getByLabelText('Dismiss update notification')

    expect(mainButton).toHaveAttribute('aria-haspopup', 'menu')
    expect(mainButton).toHaveAttribute('aria-expanded', 'false')
    expect(dismissButton).toBeInTheDocument()
  })

  it('should show spinner when update is active (BackingUp state)', () => {
    vi.spyOn(useUpdateStatusHook, 'useUpdateStatus').mockReturnValue({
      data: {
        currentVersion: '3.0.0',
        latestVersion: '3.1.0',
        updateAvailable: true,
        checkedAt: new Date().toISOString(),
      },
      isLoading: false,
      isError: false,
      isSuccess: true,
      status: 'success',
    } as any)

    vi.spyOn(useUpdateFlowStateHook, 'useUpdateFlowState').mockReturnValue({
      data: { state: 'BackingUp', phase: 'backup' },
      isLoading: false,
      isError: false,
      isSuccess: true,
      status: 'success',
    } as any)

    render(<UpdateNotificationChip />, {
      wrapper: createWrapper(),
    })

    expect(screen.getByText('Backing up Node-RED configuration...')).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveAttribute('aria-live', 'polite')
  })

  it('should show updating text when in Applying state', () => {
    vi.spyOn(useUpdateStatusHook, 'useUpdateStatus').mockReturnValue({
      data: {
        currentVersion: '3.0.0',
        latestVersion: '3.1.0',
        updateAvailable: true,
        checkedAt: new Date().toISOString(),
      },
      isLoading: false,
      isError: false,
      isSuccess: true,
      status: 'success',
    } as any)

    vi.spyOn(useUpdateFlowStateHook, 'useUpdateFlowState').mockReturnValue({
      data: { state: 'Applying', phase: 'apply' },
      isLoading: false,
      isError: false,
      isSuccess: true,
      status: 'success',
    } as any)

    render(<UpdateNotificationChip />, {
      wrapper: createWrapper(),
    })

    expect(screen.getByText('Updating...')).toBeInTheDocument()
  })

  it('should show checkmark when update is completed', () => {
    vi.spyOn(useUpdateStatusHook, 'useUpdateStatus').mockReturnValue({
      data: {
        currentVersion: '3.1.0', // Version updated
        latestVersion: '3.1.0',
        updateAvailable: false,
        checkedAt: new Date().toISOString(),
      },
      isLoading: false,
      isError: false,
      isSuccess: true,
      status: 'success',
    } as any)

    vi.spyOn(useUpdateFlowStateHook, 'useUpdateFlowState').mockReturnValue({
      data: { state: 'Completed' },
      isLoading: false,
      isError: false,
      isSuccess: true,
      status: 'success',
    } as any)

    render(<UpdateNotificationChip />, {
      wrapper: createWrapper(),
    })

    expect(screen.getByText('Up to date')).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveAttribute('aria-label', 'Update completed successfully!')
  })

  describe('Node-RED and libraries together', () => {
    const modbus = { name: 'node-red-contrib-modbus', installed: '5.40.0', latest: '5.43.0', updateAvailable: true }
    const mqtt = { name: 'node-red-contrib-mqtt', installed: '1.0.0', latest: '1.1.0', updateAvailable: true }
    const current = { name: 'node-red-node-email', installed: '3.0.0', latest: '3.0.0', updateAvailable: false }

    const mockNodeRed = (updateAvailable: boolean) =>
      vi.spyOn(useUpdateStatusHook, 'useUpdateStatus').mockReturnValue({
        data: { currentVersion: '3.0.0', latestVersion: updateAvailable ? '3.1.0' : '3.0.0', updateAvailable, checkedAt: '2024-01-01T00:00:00Z' },
        isLoading: false,
      } as any)

    it('shows the combined count and lists only the sources with updates', async () => {
      mockNodeRed(true)
      vi.mocked(libraryService.getUpdates).mockResolvedValue([modbus, mqtt, current])
      render(<UpdateNotificationChip />, { wrapper: createWrapper() })

      const trigger = await screen.findByRole('button', { name: '3 updates available, open list' })
      expect(screen.getByText('3 updates')).toBeInTheDocument()
      await userEvent.click(trigger)

      expect(trigger).toHaveAttribute('aria-expanded', 'true')
      const menu = screen.getByRole('menu')
      expect(within(menu).getByRole('menuitem', { name: 'Node-RED 3.1.0' })).toHaveAttribute('href', '/node-red/updates')
      expect(within(menu).getByRole('menuitem', { name: '2 libraries' })).toHaveAttribute('href', '/node-red/libraries')
    })

    it('omits Node-RED from the menu when only libraries have updates', async () => {
      mockNodeRed(false)
      vi.mocked(libraryService.getUpdates).mockResolvedValue([modbus, current])
      render(<UpdateNotificationChip />, { wrapper: createWrapper() })

      await userEvent.click(await screen.findByRole('button', { name: '1 update available, open list' }))

      expect(screen.getAllByRole('menuitem')).toHaveLength(1)
      expect(screen.getByRole('menuitem', { name: '1 library' })).toHaveAttribute('href', '/node-red/libraries')
    })

    it('closes on Escape and returns focus to the trigger', async () => {
      mockNodeRed(true)
      render(<UpdateNotificationChip />, { wrapper: createWrapper() })

      const trigger = await screen.findByRole('button', { name: '1 update available, open list' })
      await userEvent.click(trigger)
      expect(screen.getByRole('menu')).toBeInTheDocument()
      await userEvent.keyboard('{Escape}')

      expect(screen.queryByRole('menu')).not.toBeInTheDocument()
      expect(trigger).toHaveFocus()
    })

    it('stays dismissed until the set of updates changes', async () => {
      mockNodeRed(true)
      vi.mocked(libraryService.getUpdates).mockResolvedValue([modbus])
      const first = render(<UpdateNotificationChip />, { wrapper: createWrapper() })

      await userEvent.click(await screen.findByLabelText('Dismiss update notification'))
      expect(screen.queryByText('2 updates')).not.toBeInTheDocument()
      first.unmount()

      // Same set: still dismissed.
      const same = render(<UpdateNotificationChip />, { wrapper: createWrapper() })
      await waitFor(() => expect(libraryService.getUpdates).toHaveBeenCalledTimes(2))
      expect(same.container).toBeEmptyDOMElement()
      same.unmount()

      // A new library update changes the signature: the chip returns.
      vi.mocked(libraryService.getUpdates).mockResolvedValue([modbus, mqtt])
      render(<UpdateNotificationChip />, { wrapper: createWrapper() })
      expect(await screen.findByText('3 updates')).toBeInTheDocument()
    })

    it('shows nothing and never asks for library updates to a viewer', async () => {
      authState.user = { id: 'viewer', username: 'viewer', role: 'viewer', createdAt: '2024-01-01T00:00:00Z' }
      mockNodeRed(true)
      const { container } = render(<UpdateNotificationChip />, { wrapper: createWrapper() })

      await new Promise((r) => setTimeout(r, 20))
      expect(container).toBeEmptyDOMElement()
      expect(libraryService.getUpdates).not.toHaveBeenCalled()
    })
  })
})
