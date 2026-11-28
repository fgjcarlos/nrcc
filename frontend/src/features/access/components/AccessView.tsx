import { useCallback, useEffect, useState } from 'react';
import { ExternalLink, KeyRound, LogOut, Plug, Unplug } from 'lucide-react';
import { toast } from 'sonner';
import { ConfirmationDialog } from '@/shared/components';
import { Button, Input, StatusChip } from '@/shared/components/ui';
import { errorMessage } from '@/shared/lib/errorMessage';
import { useT } from '@/i18n';
import { accessService, type TailscaleStatus } from '../services/accessService';

const linkClass =
  'inline-flex min-h-11 items-center gap-1 text-sm font-medium text-ds-on-tint-primary underline-offset-4 hover:underline md:min-h-6';

/** "a, b,, c" -> ["a", "b", "c"] */
const parseTags = (text: string) => text.split(',').map((tag) => tag.trim()).filter(Boolean);

export function AccessView() {
  const { t } = useT();
  const [status, setStatus] = useState<TailscaleStatus>();
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const [authKey, setAuthKey] = useState('');
  const [hostname, setHostname] = useState('');
  const [tagsText, setTagsText] = useState('');
  const [confirmLogout, setConfirmLogout] = useState(false);

  const apply = useCallback((next: TailscaleStatus) => {
    setStatus(next);
    setHostname(next.configuredHostname ?? '');
    setTagsText(next.tags.join(', '));
  }, []);

  useEffect(() => {
    accessService
      .getStatus()
      .then(apply)
      .catch((err: unknown) => setError(errorMessage(err)))
      .finally(() => setLoading(false));
  }, [apply]);

  const run = async (action: () => Promise<TailscaleStatus>, successKey: string) => {
    setBusy(true);
    setError(undefined);
    try {
      apply(await action());
      setAuthKey('');
      toast.success(t(successKey));
    } catch (err) {
      const message = errorMessage(err);
      setError(message);
      toast.error(message);
    } finally {
      setBusy(false);
    }
  };

  const connect = () =>
    run(
      () => accessService.connect({ authKey: authKey || undefined, hostname: hostname.trim(), tags: parseTags(tagsText) }),
      'access:connected',
    );

  if (loading) return <div className="py-8 text-sm text-ds-text-muted">{t('access:loading')}</div>;

  const available = status?.available ?? false;
  const tailnet = status?.exposure === 'tailnet';
  const disabled = !available || busy;
  const keyStored = status?.authKeyConfigured ?? false;

  return (
    <div className="space-y-4">
      <header className="space-y-1 border-b border-ds-border-subtle pb-3">
        <h1 className="text-xl font-bold text-ds-text-primary">{t('access:title')}</h1>
        <p className="max-w-[75ch] text-pretty text-sm text-ds-text-secondary">{t('access:description')}</p>
      </header>

      {error && (
        <div role="alert" className="rounded-box border border-error/30 bg-error/8 p-3 text-sm text-ds-on-tint-error">
          {error}
        </div>
      )}

      {status && !available && (
        <div className="rounded-box border border-ds-warning/35 bg-ds-warning/15 p-3 text-sm text-ds-on-tint-warning">
          <p className="font-medium">{t('access:unavailableTitle')}</p>
          <p className="mt-1">{t('access:unavailableBody')}</p>
        </div>
      )}

      <section aria-labelledby="access-exposure-title" className="space-y-2 py-2">
        <div className="flex flex-wrap items-center gap-3">
          <h2 id="access-exposure-title" className="text-sm font-semibold text-ds-text-primary">{t('access:exposureTitle')}</h2>
          <StatusChip variant={tailnet ? 'warning' : 'success'} size="sm">
            {tailnet ? t('access:exposureTailnet') : t('access:exposureLocal')}
          </StatusChip>
        </div>
        <p className="max-w-[75ch] text-sm text-ds-text-secondary">{t('access:exposureWarning')}</p>
      </section>

      <section aria-labelledby="access-connection-title" className="space-y-3 border-t border-ds-border-subtle py-4">
        <h2 id="access-connection-title" className="text-sm font-semibold text-ds-text-primary">{t('access:connectionTitle')}</h2>
        <form
          className="grid grid-cols-1 gap-4 md:grid-cols-2"
          onSubmit={(event) => {
            event.preventDefault();
            if (!disabled && (authKey || keyStored)) void connect();
          }}
        >
          <div className="space-y-1">
            <Input
              label={t('access:authKey')}
              type="password"
              autoComplete="off"
              value={authKey}
              onChange={(event) => setAuthKey(event.target.value)}
              placeholder={keyStored ? t('access:authKeyStoredPlaceholder') : 'tskey-…'}
              aria-describedby="access-authkey-help"
              disabled={disabled}
            />
            <p id="access-authkey-help" className="flex items-center gap-1 text-xs text-ds-text-secondary">
              {keyStored && <KeyRound className="h-3 w-3" aria-hidden="true" />}
              {keyStored ? t('access:authKeyStored') : t('access:authKeyHelp')}
            </p>
          </div>
          <Input
            label={t('access:hostname')}
            value={hostname}
            onChange={(event) => setHostname(event.target.value)}
            placeholder="nrcc"
            disabled={disabled}
          />
          <div className="space-y-1 md:col-span-2">
            <Input
              label={t('access:tags')}
              value={tagsText}
              onChange={(event) => setTagsText(event.target.value)}
              placeholder="tag:nrcc, tag:servers"
              aria-describedby="access-tags-help"
              disabled={disabled}
            />
            <p id="access-tags-help" className="text-xs text-ds-text-secondary">{t('access:tagsHelp')}</p>
          </div>
          <div className="flex flex-wrap gap-3 md:col-span-2">
            <Button type="submit" variant="solid" disabled={disabled || (!authKey && !keyStored)}>
              <Plug className="h-4 w-4" aria-hidden="true" />
              {busy ? t('access:working') : t('access:connect')}
            </Button>
            <Button type="button" variant="secondary" disabled={disabled} onClick={() => void run(accessService.disconnect, 'access:disconnected')}>
              <Unplug className="h-4 w-4" aria-hidden="true" />
              {t('access:disconnect')}
            </Button>
            <Button type="button" variant="danger" disabled={disabled} onClick={() => setConfirmLogout(true)}>
              <LogOut className="h-4 w-4" aria-hidden="true" />
              {t('access:logout')}
            </Button>
          </div>
        </form>
      </section>

      {status && (
        <section aria-labelledby="access-status-title" className="space-y-3 border-t border-ds-border-subtle py-4">
          <h2 id="access-status-title" className="text-sm font-semibold text-ds-text-primary">{t('access:statusTitle')}</h2>
          <div aria-live="polite">
            <dl className="grid grid-cols-1 gap-x-6 gap-y-2 text-sm sm:grid-cols-[max-content_1fr]">
              <dt className="text-ds-text-secondary">{t('access:backendState')}</dt>
              <dd className="text-ds-text-primary">{status.backendState || t('access:none')}</dd>
              <dt className="text-ds-text-secondary">{t('access:tailnetIPs')}</dt>
              <dd className="font-mono text-ds-text-primary">{status.tailnetIPs.length ? status.tailnetIPs.join(', ') : t('access:none')}</dd>
              <dt className="text-ds-text-secondary">{t('access:dnsName')}</dt>
              <dd className="font-mono text-ds-text-primary">{status.dnsName || t('access:none')}</dd>
            </dl>
          </div>
          {status.urls && (
            <ul className="flex flex-wrap gap-x-6">
              <li>
                <a className={linkClass} href={status.urls.nrcc} target="_blank" rel="noopener noreferrer">
                  <ExternalLink className="h-3 w-3" aria-hidden="true" />{t('access:openNrcc')}
                </a>
              </li>
              <li>
                <a className={linkClass} href={status.urls.nodeRed} target="_blank" rel="noopener noreferrer">
                  <ExternalLink className="h-3 w-3" aria-hidden="true" />{t('access:openNodeRed')}
                </a>
              </li>
            </ul>
          )}
          {!!status.health?.length && (
            <div>
              <h3 className="text-xs font-semibold text-ds-text-secondary">{t('access:health')}</h3>
              <ul className="list-disc pl-5 text-sm text-ds-text-primary">
                {status.health.map((message) => <li key={message}>{message}</li>)}
              </ul>
            </div>
          )}
        </section>
      )}

      <ConfirmationDialog
        isOpen={confirmLogout}
        title={t('access:logoutTitle')}
        description={t('access:logoutDescription')}
        variant="danger"
        isPending={busy}
        onConfirm={() => {
          setConfirmLogout(false);
          void run(accessService.logout, 'access:loggedOut');
        }}
        onCancel={() => setConfirmLogout(false)}
      />
    </div>
  );
}
