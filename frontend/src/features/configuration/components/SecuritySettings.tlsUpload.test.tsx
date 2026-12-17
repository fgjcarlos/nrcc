import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { i18n } from '@/i18n';
import enConfiguration from '@/locales/en/configuration.json';
import { notify } from '@/shared/lib/notify';
import { configService } from '../services';
import { INITIAL_FORM_DATA } from '../lib/initialFormData';
import { SecuritySettings } from './SecuritySettings';

vi.mock('../services', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services')>()),
  configService: { uploadTlsFile: vi.fn() },
}));
vi.mock('@/shared/lib/notify', () => ({ notify: { success: vi.fn(), error: vi.fn(), warning: vi.fn() } }));

const uploadTlsFile = vi.mocked(configService.uploadTlsFile);
const tls = enConfiguration.tls;

const pem = (name = 'file.pem') => new File(['-----BEGIN CERTIFICATE-----\n'], name, { type: 'application/x-pem-file' });

const renderTls = () => {
  const onUpdate = vi.fn();
  render(<SecuritySettings settings={{ ...INITIAL_FORM_DATA, requireHttps: true }} onUpdate={onUpdate} />);
  return onUpdate;
};

const uploaded = (kind: string, path: string) =>
  ({ data: { success: true, data: { kind, path } } }) as Awaited<ReturnType<typeof configService.uploadTlsFile>>;

beforeEach(() => vi.clearAllMocks());
afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('SecuritySettings TLS upload', () => {
  it.each([
    ['key', 'httpsKey', '/data/tls/key-3fa9c1d2b4e6.pem'],
    ['cert', 'httpsCert', '/data/tls/cert-3fa9c1d2b4e6.pem'],
    ['ca', 'httpsCA', '/data/tls/ca-3fa9c1d2b4e6.pem'],
  ])('uploads the %s file and fills %s with the path Node-RED must use', async (kind, field, path) => {
    const user = userEvent.setup();
    uploadTlsFile.mockResolvedValueOnce(uploaded(kind, path));
    const onUpdate = renderTls();
    const file = pem('my-original.pem');

    await user.upload(screen.getByTestId(`tls-upload-input-${kind}`), file);

    await waitFor(() => expect(onUpdate).toHaveBeenCalledWith(field, path));
    expect(uploadTlsFile).toHaveBeenCalledWith(kind, file);
    expect(notify.success).toHaveBeenCalledTimes(1);
    expect(notify.success).toHaveBeenCalledWith(`my-original.pem saved as ${path}. Apply to use it.`);
  });

  it('puts one upload button next to each path field and none next to the passphrase', () => {
    renderTls();
    expect(screen.getAllByRole('button', { name: new RegExp(tls.upload) })).toHaveLength(3);
    expect(screen.getByRole('button', { name: tls.uploadLabel.key })).toBeVisible();
    expect(screen.getByRole('button', { name: tls.uploadLabel.cert })).toBeVisible();
    expect(screen.getByRole('button', { name: tls.uploadLabel.ca })).toBeVisible();
    expect(screen.queryByTestId('tls-upload-input-passphrase')).not.toBeInTheDocument();
  });

  it('keeps the typed path when the upload fails and says why', async () => {
    const user = userEvent.setup();
    const failure = new Error('Request failed with status code 400');
    uploadTlsFile.mockRejectedValueOnce(failure);
    const onUpdate = renderTls();

    await user.upload(screen.getByTestId('tls-upload-input-key'), pem());

    await waitFor(() => expect(notify.error).toHaveBeenCalledWith(failure, tls.uploadFailed));
    expect(onUpdate).not.toHaveBeenCalled();
    expect(notify.success).not.toHaveBeenCalled();
  });

  it('refuses an oversized file without calling the API', async () => {
    const user = userEvent.setup();
    const onUpdate = renderTls();
    const huge = new File([new Uint8Array(256 * 1024 + 1)], 'huge.pem');

    await user.upload(screen.getByTestId('tls-upload-input-cert'), huge);

    expect(notify.error).toHaveBeenCalledWith(undefined, tls.tooLarge);
    expect(uploadTlsFile).not.toHaveBeenCalled();
    expect(onUpdate).not.toHaveBeenCalled();
  });

  it('disables the upload buttons while the form is disabled', () => {
    render(<SecuritySettings settings={{ ...INITIAL_FORM_DATA, requireHttps: true }} onUpdate={vi.fn()} disabled />);
    for (const button of screen.getAllByRole('button', { name: new RegExp(tls.upload) })) {
      expect(button).toBeDisabled();
    }
  });

  it('labels the upload in Spanish when the locale is Spanish', async () => {
    await i18n.changeLanguage('es');
    renderTls();
    expect(screen.getAllByRole('button', { name: /^Subir/ })).toHaveLength(3);
  });
});
