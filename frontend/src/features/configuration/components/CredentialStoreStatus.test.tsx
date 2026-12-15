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
    ['none', copy.state.none, false],
    ['unknown', copy.state.unknown, false],
  ] as const)('shows the path and the %s state (warning: %s)', (state, label, warns) => {
    renderStatus({ path, state });

    const status = screen.getByTestId('credential-store-status');
    expect(status).toHaveTextContent(path);
    expect(status).toHaveTextContent(label);
    if (warns) {
      expect(screen.getByRole('alert')).toHaveTextContent(
        state === 'generated' ? copy.warning.generated : copy.warning.plaintext,
      );
    } else {
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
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
    expect(screen.getByRole('alert')).toHaveTextContent(esConfiguration.credentialStore.warning.generated);
  });
});
