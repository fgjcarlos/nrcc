import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { SectionNav } from './SectionNav'

const pending = vi.hoisted(() => ({ value: { loading: false, nodeRed: true, latestVersion: '3.1.0', libraries: 3, total: 4 } }))
vi.mock('@/features/updates/hooks/usePendingUpdates', () => ({ usePendingUpdates: () => pending.value }))
vi.mock('@/features/auth/hooks/useAuth', () => ({ useAuth: () => ({ user: { role: 'admin' } }) }))

const renderNav = () =>
  render(
    <MemoryRouter initialEntries={['/node-red/libraries']}>
      <SectionNav />
    </MemoryRouter>,
  )

describe('SectionNav update badges', () => {
  it('shows the library count and 1 for Node-RED, with text for screen readers', () => {
    pending.value = { loading: false, nodeRed: true, latestVersion: '3.1.0', libraries: 3, total: 4 }
    renderNav()
    expect(screen.getByRole('link', { name: /Libraries.*3 updates available/ })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Updates.*1 update available/ })).toBeInTheDocument()
  })

  it('shows no badge when nothing is pending', () => {
    pending.value = { loading: false, nodeRed: false, latestVersion: '', libraries: 0, total: 0 }
    renderNav()
    expect(screen.getByRole('link', { name: 'Libraries' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Updates' })).toBeInTheDocument()
  })
})
