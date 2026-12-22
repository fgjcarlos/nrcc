import { type FormEvent, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { QRCodeSVG } from 'qrcode.react';
import { useT } from '@/i18n';
import { Button, Input, Sheet, SheetBody, SheetCancel, SheetFooter, StatusChip } from '@/shared/components/ui';
import { notify } from '@/shared/lib/notify';
import { queryKeys } from '@/shared/lib/queryKeys';
import { apiErrorCode } from '../lib/signInError';
import { authService, type MfaEnrollment } from '../services/authService';

/** At or below this many recovery codes left, say how to get new ones. */
const FEW_RECOVERY_CODES = 3;

type OpenSheet =
  | { kind: 'enroll'; enrollment: MfaEnrollment }
  | { kind: 'codes'; codes: string[] }
  | { kind: 'disable' };

/** The signed-in user's own two-step verification: status, turn on, turn off. */
export function MfaSection({ username }: { username: string }) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const { data: status, isError, refetch } = useQuery({
    queryKey: queryKeys.auth.mfa,
    queryFn: authService.getMfaStatus,
  });
  const [sheet, setSheet] = useState<OpenSheet | null>(null);
  const [value, setValue] = useState('');
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);

  const refreshStatus = () => queryClient.invalidateQueries({ queryKey: queryKeys.auth.mfa });
  const close = () => {
    setSheet(null);
    setValue('');
    setError(undefined);
  };

  const start = async () => {
    setBusy(true);
    try {
      setSheet({ kind: 'enroll', enrollment: await authService.startMfa() });
    } catch (err) {
      if (apiErrorCode(err) === 'MFA_ENCRYPTION_KEY_REQUIRED') {
        notify.error(undefined, t('auth:profile.mfa.errors.keyRequired'));
      } else {
        notify.error(err, t('auth:profile.mfa.errors.start'));
      }
      void refreshStatus();
    } finally {
      setBusy(false);
    }
  };

  const confirm = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const code = value.replace(/\s/g, '');
    if (!/^\d{6}$/.test(code)) {
      setError(t('auth:login.mfa.errors.codeFormat'));
      return;
    }
    setError(undefined);
    setBusy(true);
    try {
      const codes = await authService.confirmMfa(code);
      setValue('');
      setSheet({ kind: 'codes', codes });
      void refreshStatus();
    } catch (err) {
      setError(t(apiErrorCode(err) === 'INVALID_CODE' ? 'auth:profile.mfa.errors.invalidCode' : 'auth:profile.mfa.errors.confirm'));
    } finally {
      setBusy(false);
    }
  };

  const disable = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!value) {
      setError(t('common:currentPasswordRequired'));
      return;
    }
    setError(undefined);
    setBusy(true);
    try {
      await authService.disableMfa(value);
      close();
      notify.success(t('auth:profile.mfa.disabled'));
      void refreshStatus();
    } catch (err) {
      setError(t(apiErrorCode(err) === 'INVALID_PASSWORD' ? 'auth:profile.mfa.errors.wrongPassword' : 'auth:profile.mfa.errors.disable'));
    } finally {
      setBusy(false);
    }
  };

  const copy = async (codes: string[]) => {
    await navigator.clipboard.writeText(codes.join('\n'));
    notify.success(t('auth:profile.mfa.copied'));
  };

  const download = (codes: string[]) => {
    const url = URL.createObjectURL(new Blob([`NRCC ${username}\n\n${codes.join('\n')}\n`], { type: 'text/plain' }));
    const link = document.createElement('a');
    link.href = url;
    link.download = 'nrcc-recovery-codes.txt';
    link.click();
    URL.revokeObjectURL(url);
  };

  return (
    <section aria-labelledby="profile-mfa-heading" className="flex flex-col gap-3 pt-4 sm:flex-row sm:items-start sm:justify-between sm:gap-6">
      <div className="min-w-0 space-y-1">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <h2 id="profile-mfa-heading" className="text-sm font-semibold text-ds-text-primary">
            {t('auth:profile.mfa.heading')}
          </h2>
          {status && (
            <StatusChip variant={status.enabled ? 'success' : 'neutral'} size="sm">
              {t(status.enabled ? 'auth:profile.mfa.on' : 'auth:profile.mfa.off')}
            </StatusChip>
          )}
        </div>
        {isError ? (
          <p role="alert" className="text-xs text-error">{t('auth:profile.mfa.loadFailed')}</p>
        ) : (
          <p className="text-xs text-ds-text-secondary">
            {status?.enabled
              ? t('auth:profile.mfa.summaryOn', { count: status.recoveryCodesRemaining })
              : t('auth:profile.mfa.summaryOff')}
          </p>
        )}
        {status?.enabled && status.recoveryCodesRemaining <= FEW_RECOVERY_CODES && (
          <p className="text-xs text-ds-text-secondary">{t('auth:profile.mfa.fewCodes')}</p>
        )}
      </div>

      {isError ? (
        <Button type="button" variant="secondary" className="shrink-0" onClick={() => void refetch()}>
          {t('common:tryAgain')}
        </Button>
      ) : status?.enabled ? (
        <Button type="button" variant="secondary" className="shrink-0" onClick={() => setSheet({ kind: 'disable' })}>
          {t('auth:profile.mfa.turnOff')}
        </Button>
      ) : (
        <Button type="button" variant="secondary" className="shrink-0" disabled={!status || busy} onClick={() => void start()}>
          {t('auth:profile.mfa.turnOn')}
        </Button>
      )}

      {sheet?.kind === 'enroll' && (
        <Sheet open onClose={close} title={t('auth:profile.mfa.turnOnTitle')} dismissible={!busy}>
          <form onSubmit={confirm} noValidate className="flex min-h-0 flex-1 flex-col">
            <SheetBody>
              <div className="space-y-3">
                <p className="text-pretty text-ds-text-secondary">{t('auth:profile.mfa.scan')}</p>
                {/* Always dark on white: scanners need the contrast in both themes. */}
                <QRCodeSVG
                  value={sheet.enrollment.otpauthUrl}
                  size={208}
                  marginSize={4}
                  title={t('auth:profile.mfa.qrLabel')}
                  className="rounded-box"
                />
                <p className="text-xs text-ds-text-secondary">{t('auth:profile.mfa.manual')}</p>
                <p className="select-all font-mono text-sm font-semibold text-ds-text-primary [overflow-wrap:anywhere]">
                  {sheet.enrollment.secret}
                </p>
              </div>
              <Input
                id="mfa-confirm-code"
                type="text"
                inputMode="numeric"
                autoComplete="one-time-code"
                className="font-mono"
                label={t('auth:profile.mfa.codeLabel')}
                value={value}
                onChange={(event) => setValue(event.target.value)}
                error={error}
              />
            </SheetBody>
            <SheetFooter>
              <SheetCancel disabled={busy}>{t('common:cancel')}</SheetCancel>
              <Button type="submit" disabled={busy}>
                {t(busy ? 'auth:profile.mfa.confirming' : 'auth:profile.mfa.confirm')}
              </Button>
            </SheetFooter>
          </form>
        </Sheet>
      )}

      {/* Not dismissible: the codes are shown once, so leaving takes an explicit action. */}
      {sheet?.kind === 'codes' && (
        <Sheet open onClose={close} title={t('auth:profile.mfa.codesTitle')} description={t('auth:profile.mfa.codesIntro')} dismissible={false}>
          <SheetBody>
            <ul className="grid grid-cols-1 gap-2 font-mono text-sm font-semibold tabular-nums text-ds-text-primary sm:grid-cols-2">
              {sheet.codes.map((code) => <li key={code}>{code}</li>)}
            </ul>
            <div className="flex flex-wrap gap-2">
              <Button type="button" variant="secondary" onClick={() => download(sheet.codes)}>
                {t('auth:profile.mfa.download')}
              </Button>
              {/* Browsers only offer the clipboard over HTTPS or localhost. */}
              {navigator.clipboard && (
                <Button type="button" variant="secondary" onClick={() => void copy(sheet.codes)}>
                  {t('auth:profile.mfa.copy')}
                </Button>
              )}
            </div>
          </SheetBody>
          <SheetFooter>
            <Button
              type="button"
              onClick={() => {
                close();
                notify.success(t('auth:profile.mfa.enabled'));
              }}
            >
              {t('auth:profile.mfa.done')}
            </Button>
          </SheetFooter>
        </Sheet>
      )}

      {sheet?.kind === 'disable' && (
        <Sheet open onClose={close} title={t('auth:profile.mfa.turnOffTitle')} description={t('auth:profile.mfa.turnOffBody')} dismissible={!busy}>
          <form onSubmit={disable} noValidate className="flex min-h-0 flex-1 flex-col">
            <SheetBody>
              <Input
                id="mfa-disable-password"
                type="password"
                autoComplete="current-password"
                label={t('common:currentPasswordLabel')}
                value={value}
                onChange={(event) => setValue(event.target.value)}
                error={error}
              />
            </SheetBody>
            <SheetFooter>
              <SheetCancel disabled={busy}>{t('common:cancel')}</SheetCancel>
              <Button type="submit" variant="danger" disabled={busy}>
                {t(busy ? 'auth:profile.mfa.turningOff' : 'auth:profile.mfa.turnOff')}
              </Button>
            </SheetFooter>
          </form>
        </Sheet>
      )}
    </section>
  );
}
