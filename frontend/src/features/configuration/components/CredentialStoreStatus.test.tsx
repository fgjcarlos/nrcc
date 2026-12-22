import { afterEach, describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { i18n } from '@/i18n';
import enConfiguration from '@/locales/en/configuration.json';
import esConfiguration from '@/locales/es/configuration.json';
import { INITIAL_FORM_DATA } from '../lib/initialFormData';
import { SecuritySettings } from './SecuritySettings';
import type { CredentialStoreStatus } from '@/shared/types';

const copy = enConfiguration.credentialStore;
const path = '/data/flows_cred.json';

const renderStatus = (credentialStore?: CredentialStoreStatus) =>
  render(<SecuritySettings settings={INITIAL_FORM_DATA} onUpdate={() => {}} credentialStore={credentialStore} />);

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('credential store status', () => {
  it.each([
    ['configured', copy.state.configured, false],
    ['generated', copy.state.generated, true],
    ['plaintext', copy.state.plaintext, true],
    ['pending', copy.state.pending, true],
    ['none', copy.state.none, false],
    ['unknown', copy.state.unknown, false],
  ] as const)('shows the path and the %s state (warning: %s)', (state, label, warns) => {
    renderStatus({ path, state });

    const status = screen.getByTestId('credential-store-status');
    expect(status).toHaveTextContent(path);
    expect(status).toHaveTextContent(label);
    const warning = status.querySelector('p[role="status"]');
    if (warns) {
      // A persistent hint, not an interrupting alert.
      expect(warning).toHaveTextContent(copy.warning[state as keyof typeof copy.warning]);
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    } else {
      expect(warning).not.toBeInTheDocument();
    }
  });

  it('renders nothing when the server reported no status', () => {
    renderStatus(undefined);
    expect(screen.queryByTestId('credential-store-status')).not.toBeInTheDocument();
  });

  it('shows the Spanish copy', async () => {
    await i18n.changeLanguage('es');
    renderStatus({ path, state: 'generated' });
    expect(screen.getByTestId('credential-store-status')).toHaveTextContent(esConfiguration.credentialStore.state.generated);
    expect(screen.getByText(esConfiguration.credentialStore.warning.generated)).toBeVisible();
  });

  it('shows only the state when the path cannot be resolved', () => {
    renderStatus({ path: '', state: 'configured' });
    const status = screen.getByTestId('credential-store-status');
    expect(status).toHaveTextContent(copy.state.configured);
    expect(status.querySelector('code')).toBeNull();
  });
});
