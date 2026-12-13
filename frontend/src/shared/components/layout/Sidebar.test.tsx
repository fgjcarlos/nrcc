import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { Sidebar } from './Sidebar'

const pending = vi.hoisted(() => ({ value: { loading: false, nodeRed: true, latestVersion: '3.1.0', libraries: 2, total: 3 } }))
vi.mock('@/features/updates/hooks/usePendingUpdates', () => ({ usePendingUpdates: () => pending.value }))
vi.mock('@/features/auth/hooks/useAuth', () => ({
  useAuth: () => ({ user: { id: 'u', username: 'op', role: 'admin', createdAt: '2024-01-01T00:00:00Z' }, logout: vi.fn() }),
}))

const renderSidebar = (collapsed = false) =>
  render(
    <MemoryRouter>
      <Sidebar collapsed={collapsed} />
    </MemoryRouter>,
  )

describe('Sidebar update badge', () => {
  it('shows the total on the Node-RED item only', () => {
    pending.value = { loading: false, nodeRed: true, latestVersion: '3.1.0', libraries: 2, total: 3 }
    renderSidebar()
    expect(screen.getByRole('link', { name: /Node-RED.*3 updates available/ })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Overview' })).toBeInTheDocument()
  })

  it('keeps the count in the accessible name when the rail is collapsed', () => {
    pending.value = { loading: false, nodeRed: true, latestVersion: '3.1.0', libraries: 2, total: 3 }
    renderSidebar(true)
    expect(screen.getByRole('link', { name: 'Node-RED, 3 updates available' })).toBeInTheDocument()
  })

  it('shows no badge when nothing is pending', () => {
    pending.value = { loading: false, nodeRed: false, latestVersion: '', libraries: 0, total: 0 }
    renderSidebar()
    expect(screen.getByRole('link', { name: 'Node-RED' })).toBeInTheDocument()
  })
})
