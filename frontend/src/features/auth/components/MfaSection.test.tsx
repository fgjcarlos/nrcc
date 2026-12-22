import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { toast } from 'sonner'
import { MfaSection } from './MfaSection'
import { authService } from '../services/authService'

vi.mock('../services/authService', () => ({
  authService: { getMfaStatus: vi.fn(), startMfa: vi.fn(), confirmMfa: vi.fn(), disableMfa: vi.fn() },
}))
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const mock = vi.mocked(authService)
const off = { enabled: false, recoveryCodesRemaining: 0 }
const on = { enabled: true, recoveryCodesRemaining: 10 }
const fail = (status: number, code: string) => ({ response: { status, data: { error: { code } } } })

function renderSection() {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MfaSection username="operator" />
    </QueryClientProvider>,
  )
  return userEvent.setup()
}

describe('MfaSection', () => {
  beforeEach(() => vi.resetAllMocks())

  it('turns MFA on and shows the recovery codes until they are acknowledged', async () => {
    mock.getMfaStatus.mockResolvedValueOnce(off).mockResolvedValue(on)
    mock.startMfa.mockResolvedValue({ secret: 'JBSWY3DP', otpauthUrl: 'otpauth://totp/NRCC:user:operator?secret=JBSWY3DP' })
    mock.confirmMfa.mockRejectedValueOnce(fail(400, 'INVALID_CODE')).mockResolvedValueOnce(['aaaa-bbbb-cccc', 'dddd-eeee-ffff'])
    const user = renderSection()

    await waitFor(() => expect(screen.getByRole('button', { name: 'Turn on' })).toBeEnabled())
    await user.click(screen.getByRole('button', { name: 'Turn on' }))
    const sheet = await screen.findByRole('dialog', { name: 'Turn on two-step verification' })
    expect(within(sheet).getByTitle('QR code for the authenticator app')).toBeInTheDocument()
    expect(within(sheet).getByText('JBSWY3DP')).toBeInTheDocument()

    const code = within(sheet).getByLabelText('6-digit code from the app')
    await user.type(code, '000000{Enter}')
    expect(await within(sheet).findByText(/That code is not valid/)).toBeInTheDocument()
    await user.clear(code)
    await user.type(code, '123456{Enter}')

    const codes = await screen.findByRole('dialog', { name: 'Save your recovery codes' })
    expect(within(codes).getByText('dddd-eeee-ffff')).toBeInTheDocument()
    await user.keyboard('{Escape}')
    expect(codes).toBeInTheDocument()
    await user.click(within(codes).getByRole('button', { name: 'I have saved the codes' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(await screen.findByText(/10 recovery codes left/)).toBeInTheDocument()
  })

  it('explains that the server has no encryption key', async () => {
    mock.getMfaStatus.mockResolvedValue(off)
    mock.startMfa.mockRejectedValue(fail(503, 'MFA_ENCRYPTION_KEY_REQUIRED'))
    const user = renderSection()

    await waitFor(() => expect(screen.getByRole('button', { name: 'Turn on' })).toBeEnabled())
    await user.click(screen.getByRole('button', { name: 'Turn on' }))
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith(expect.stringContaining('NRCC_ENCRYPTION_KEY')))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('turns MFA off with the current password', async () => {
    mock.getMfaStatus.mockResolvedValueOnce({ enabled: true, recoveryCodesRemaining: 1 }).mockResolvedValue(off)
    mock.disableMfa.mockRejectedValueOnce(fail(401, 'INVALID_PASSWORD')).mockResolvedValueOnce(undefined)
    const user = renderSection()

    expect(await screen.findByText(/1 recovery code left/)).toBeInTheDocument()
    expect(screen.getByText(/To get new recovery codes/)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Turn off' }))
    const sheet = await screen.findByRole('dialog')
    const password = within(sheet).getByLabelText('Current password')
    await user.type(password, 'wrong{Enter}')
    expect(await within(sheet).findByText('The current password is not correct.')).toBeInTheDocument()
    await user.clear(password)
    await user.type(password, 'right-pass{Enter}')
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(mock.disableMfa).toHaveBeenLastCalledWith('right-pass')
    expect(await screen.findByRole('button', { name: 'Turn on' })).toBeInTheDocument()
  })

  it('offers a retry when the status cannot be read', async () => {
    mock.getMfaStatus.mockRejectedValueOnce(new Error('down')).mockResolvedValue(off)
    const user = renderSection()

    expect(await screen.findByRole('alert')).toHaveTextContent('Could not read the two-step verification status.')
    await user.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByRole('button', { name: 'Turn on' })).toBeInTheDocument()
  })
})
