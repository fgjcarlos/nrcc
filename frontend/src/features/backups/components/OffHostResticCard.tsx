import { useState } from 'react';
import { Cloud, RotateCcw } from 'lucide-react';
import { Button, Dialog, DialogBody, DialogFooter, Input, Select, Sheet, SheetBody, SheetCancel, SheetFooter, StatusChip, Toggle } from '@/shared/components/ui';
import { useAuth } from '@/features/auth/hooks/useAuth';
import { useT } from '@/i18n';
import { notify } from '@/shared/lib/notify';
import { formatBytes } from '@/shared/lib/utils';
import { useResticBackups } from '../hooks/useResticBackups';
import type { ResticConfigInput, ResticConfigView, ResticRetention, ResticStatus } from '../types';

type RepositoryType = ResticConfigInput['repositoryType'];
type Secret = 'accessKey' | 'secretKey' | 'accountId' | 'applicationKey' | 'password' | 'username' | 'backendPassword' | 'sshPrivateKey' | 'sshKnownHosts';

const REPOSITORY_TYPES: RepositoryType[] = ['local', 'sftp', 's3', 'b2', 'rest'];
/** Credentials each backend uses, in form order; the repository password is always last. */
const SECRETS_BY_TYPE: Record<RepositoryType, Secret[]> = {
  local: ['password'],
  sftp: ['username', 'backendPassword', 'sshPrivateKey', 'sshKnownHosts', 'password'],
  s3: ['accessKey', 'secretKey', 'password'],
  b2: ['accountId', 'applicationKey', 'password'],
  rest: ['username', 'backendPassword', 'password'],
};
const configuredFlag = (key: Secret) => `${key}Configured` as const;

type ResticState = 'notSet' | 'off' | 'pending' | 'failed' | 'on';

function resticState(config?: ResticConfigView, status?: ResticStatus): ResticState {
  if (!config?.repository) return 'notSet';
  if (!config.enabled) return 'off';
  if (!status?.lastResult) return 'pending';
  return status.lastResult === 'success' ? 'on' : 'failed';
}

const STATE_VARIANT = { notSet: 'neutral', off: 'neutral', pending: 'info', failed: 'danger', on: 'success' } as const;

interface Draft {
  enabled: boolean;
  repositoryType: RepositoryType;
  repository: string;
  endpoint: string;
  bucket: string;
  secrets: Partial<Record<Secret, string>>;
  retention: ResticRetention;
}

function draftFrom(config?: ResticConfigView, status?: ResticStatus): Draft {
  return {
    enabled: config?.enabled ?? false,
    repositoryType: (config?.repositoryType as RepositoryType) || 'local',
    repository: config?.repository ?? '',
    endpoint: config?.endpoint ?? '',
    bucket: config?.bucket ?? '',
    secrets: {},
    retention: { keepDaily: status?.keepDaily ?? 0, keepWeekly: status?.keepWeekly ?? 0, keepMonthly: status?.keepMonthly ?? 0 },
  };
}

function configChanged(draft: Draft, base: Draft) {
  return (
    draft.enabled !== base.enabled ||
    draft.repositoryType !== base.repositoryType ||
    draft.repository !== base.repository ||
    draft.endpoint !== base.endpoint ||
    draft.bucket !== base.bucket ||
    SECRETS_BY_TYPE[draft.repositoryType].some((key) => draft.secrets[key]?.trim())
  );
}

function retentionChanged(draft: Draft, base: Draft) {
  return (['keepDaily', 'keepWeekly', 'keepMonthly'] as const).some((key) => draft.retention[key] !== base.retention[key]);
}

/** The saved settings plus only the credentials the operator typed for this backend. */
function configInput(draft: Draft): ResticConfigInput {
  const input: ResticConfigInput = { enabled: draft.enabled, repositoryType: draft.repositoryType, repository: draft.repository.trim() };
  if (draft.repositoryType === 's3') {
    input.endpoint = draft.endpoint.trim();
    input.bucket = draft.bucket.trim();
  }
  for (const key of SECRETS_BY_TYPE[draft.repositoryType]) {
    const value = draft.secrets[key]?.trim();
    if (value) input[key] = value;
  }
  return input;
}

function Fact({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-ds-text-secondary">{label}</dt>
      <dd className="mt-0.5 break-words text-sm text-ds-text-primary">{children}</dd>
    </div>
  );
}

/**
 * Off-host Restic backups as one summary row: state, where snapshots go,
 * the last run and retention. Setting it up or changing it happens in a
 * side sheet; snapshots restore through a confirmation dialog.
 */
export function OffHostResticCard() {
  const { user } = useAuth();
  const { t, i18n } = useT();
  const isAdmin = user?.role === 'admin';
  const restic = useResticBackups(isAdmin);
  const [sheetOpen, setSheetOpen] = useState(false);
  const [draft, setDraft] = useState<Draft>(() => draftFrom());
  const [restoreId, setRestoreId] = useState<string | null>(null);

  if (!isAdmin) return null;

  const config = restic.config.data;
  const status = restic.status.data;
  const snapshots = restic.snapshots.data ?? [];
  const loading = restic.config.isLoading || restic.status.isLoading;
  const state = resticState(config, status);
  const base = draftFrom(config, status);
  const dirtyConfig = sheetOpen && configChanged(draft, base);
  const dirtyRetention = sheetOpen && retentionChanged(draft, base);
  const dirty = dirtyConfig || dirtyRetention;
  const saving = restic.saveConfig.isPending || restic.saveRetention.isPending;
  const checking = restic.initialize.isPending || restic.test.isPending;

  const openSheet = () => {
    setDraft(draftFrom(config, status));
    setSheetOpen(true);
  };
  const set = <K extends keyof Draft>(key: K, value: Draft[K]) => setDraft((current) => ({ ...current, [key]: value }));
  const setSecret = (key: Secret, value: string) => setDraft((current) => ({ ...current, secrets: { ...current.secrets, [key]: value } }));

  const save = async () => {
    try {
      if (dirtyConfig) await restic.saveConfig.mutateAsync(configInput(draft));
      if (dirtyRetention) await restic.saveRetention.mutateAsync(draft.retention);
    } catch (error) {
      notify.error(error, t('backups:restic.saveFailed'));
      return;
    }
    notify.success(draft.enabled ? t('backups:restic.savedOn') : t('backups:restic.saved'));
    setSheetOpen(false);
  };

  const check = (kind: 'initialize' | 'test') =>
    restic[kind].mutate(undefined, {
      onSuccess: () => notify.success(t(kind === 'initialize' ? 'backups:restic.initialized' : 'backups:restic.tested')),
      onError: (error) => notify.error(error, t(kind === 'initialize' ? 'backups:restic.initializeFailed' : 'backups:restic.testFailed')),
    });

  const restore = () => {
    if (!restoreId) return;
    restic.restore.mutate(restoreId, {
      onSuccess: () => {
        notify.success(t('backups:restic.restored'));
        setRestoreId(null);
      },
      onError: (error) => notify.error(error, t('backups:restic.restoreFailed')),
    });
  };

  const retention = status && { daily: status.keepDaily, weekly: status.keepWeekly, monthly: status.keepMonthly };
  const lastRun = status?.lastRunAt ? new Date(status.lastRunAt).toLocaleString(i18n.language, { dateStyle: 'medium', timeStyle: 'short' }) : null;

  return (
    <section aria-labelledby="restic-title" data-testid="restic-card" className="space-y-4 py-5">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between sm:gap-6">
        <div className="min-w-0 space-y-1">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <h2 id="restic-title" className="text-sm font-semibold text-ds-text-primary">{t('backups:restic.title')}</h2>
            {!loading && <StatusChip size="sm" variant={STATE_VARIANT[state]} data-testid="restic-state">{t(`backups:restic.states.${state}`)}</StatusChip>}
          </div>
          <p className="text-xs text-ds-text-secondary">{t('backups:restic.description')}</p>
        </div>
        <Button type="button" variant={state === 'notSet' ? 'primary' : 'secondary'} onClick={openSheet} disabled={loading} className="shrink-0">
          {state === 'notSet' && <Cloud className="h-4 w-4" aria-hidden="true" />}
          {state === 'notSet' ? t('backups:restic.setUp') : t('backups:restic.configure')}
        </Button>
      </div>

      {state !== 'notSet' && config && (
        <dl aria-label={t('backups:restic.status')} className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
          <Fact label={t('backups:restic.repositoryLabel')}>
            <span className="text-ds-text-secondary">{t(`backups:restic.types.${(config.repositoryType as RepositoryType) || 'local'}`)}</span>{' '}
            <span className="font-mono text-xs">{config.repository}</span>
          </Fact>
          <Fact label={t('backups:restic.lastRun')}>
            {lastRun ?? t('backups:restic.never')}
            {status?.lastResult && <span className="block text-xs text-ds-text-secondary">{t(`backups:restic.results.${status.lastResult}`)}</span>}
          </Fact>
          <Fact label={t('backups:restic.snapshotCount')}>
            {t('backups:restic.snapshotSummary', { count: status?.snapshotCount ?? 0, size: formatBytes(status?.repositorySizeBytes ?? 0) })}
          </Fact>
          <Fact label={t('backups:restic.retention')}>
            {retention && (retention.daily || retention.weekly || retention.monthly)
              ? t('backups:restic.retentionSummary', retention)
              : t('backups:restic.noPruning')}
          </Fact>
        </dl>
      )}

      {state === 'failed' && status?.lastError && (
        <p role="alert" className="rounded-field border border-ds-danger/35 bg-ds-danger/10 px-3 py-2 text-xs text-ds-on-tint-error">{status.lastError}</p>
      )}

      {snapshots.length > 0 && (
        <div className="space-y-2">
          <h3 className="text-xs font-semibold text-ds-text-secondary">{t('backups:restic.snapshots')}</h3>
          <ul className="divide-y divide-ds-border-subtle border-y border-ds-border-subtle">
            {snapshots.map((snapshot) => (
              <li key={snapshot.id} className="flex flex-wrap items-center justify-between gap-2 py-2">
                <span className="text-sm">
                  <span className="font-mono text-xs">{snapshot.id}</span>{' '}
                  <span className="text-ds-text-secondary">· {new Date(snapshot.time).toLocaleString(i18n.language, { dateStyle: 'medium', timeStyle: 'short' })}</span>
                </span>
                <Button type="button" variant="ghost" size="sm" onClick={() => setRestoreId(snapshot.id)} aria-label={t('backups:restic.restoreSnapshot', { id: snapshot.id })} className="min-h-11 md:min-h-8">
                  <RotateCcw className="h-4 w-4" aria-hidden="true" />
                  {t('backups:restic.restore')}
                </Button>
              </li>
            ))}
          </ul>
        </div>
      )}

      <Sheet
        open={sheetOpen}
        onClose={() => setSheetOpen(false)}
        title={t('backups:restic.title')}
        description={t('backups:restic.sheetDescription')}
        dirty={dirty}
        dismissible={!saving}
      >
        <form
          className="flex min-h-0 flex-1 flex-col"
          onSubmit={(event) => {
            event.preventDefault();
            void save();
          }}
        >
          <SheetBody>
            <div className="flex items-start justify-between gap-4">
              <div className="space-y-0.5">
                <p id="restic-enabled-label" className="text-sm font-medium text-ds-text-primary">{t('backups:restic.enabled')}</p>
                <p className="text-xs text-ds-text-secondary">{t('backups:restic.enabledHint')}</p>
              </div>
              <Toggle checked={draft.enabled} onCheckedChange={(value) => set('enabled', value)} aria-labelledby="restic-enabled-label" />
            </div>

            <fieldset className="space-y-3">
              <legend className="mb-2 text-sm font-semibold text-ds-text-primary">{t('backups:restic.repositoryLabel')}</legend>
              <label className="block space-y-1">
                <span className="block text-xs text-ds-text-secondary">{t('backups:restic.repositoryType')}</span>
                <Select value={draft.repositoryType} onChange={(event) => set('repositoryType', event.target.value as RepositoryType)}>
                  {REPOSITORY_TYPES.map((value) => <option key={value} value={value}>{t(`backups:restic.types.${value}`)}</option>)}
                </Select>
              </label>
              <Input label={t('backups:restic.repository')} value={draft.repository} onChange={(event) => set('repository', event.target.value)} hint={t(`backups:restic.repositoryHints.${draft.repositoryType}`)} />
              {draft.repositoryType === 's3' && (
                <div className="grid gap-3 sm:grid-cols-2">
                  <Input label={t('backups:restic.endpoint')} value={draft.endpoint} onChange={(event) => set('endpoint', event.target.value)} />
                  <Input label={t('backups:restic.bucket')} value={draft.bucket} onChange={(event) => set('bucket', event.target.value)} />
                </div>
              )}
              {SECRETS_BY_TYPE[draft.repositoryType].map((key) => (
                <Input
                  key={key}
                  label={t(`backups:restic.${key}`)}
                  type="password"
                  autoComplete="new-password"
                  value={draft.secrets[key] ?? ''}
                  onChange={(event) => setSecret(key, event.target.value)}
                  hint={config?.[configuredFlag(key)] ? t('backups:restic.credentialConfigured') : undefined}
                />
              ))}
            </fieldset>

            <fieldset className="space-y-3">
              <legend className="mb-2 text-sm font-semibold text-ds-text-primary">{t('backups:restic.retention')}</legend>
              <div className="grid gap-3 sm:grid-cols-3">
                {(['keepDaily', 'keepWeekly', 'keepMonthly'] as const).map((key) => (
                  <Input
                    key={key}
                    type="number"
                    min={0}
                    label={t(`backups:restic.${key}`)}
                    value={draft.retention[key]}
                    onChange={(event) => set('retention', { ...draft.retention, [key]: Math.max(0, Number(event.target.value) || 0) })}
                  />
                ))}
              </div>
              <p className="text-xs text-ds-text-secondary">{t('backups:restic.zeroRetention')}</p>
            </fieldset>

            {state !== 'notSet' && (
              <div className="space-y-2 rounded-field border border-ds-border-subtle px-4 py-3">
                <p className="text-sm font-medium text-ds-text-primary">{t('backups:restic.checks')}</p>
                <p className="text-xs text-ds-text-secondary">{dirtyConfig ? t('backups:restic.checksSaveFirst') : t('backups:restic.checksHint')}</p>
                <div className="flex flex-wrap gap-2">
                  <Button type="button" size="sm" variant="secondary" disabled={dirtyConfig || checking} onClick={() => check('test')}>
                    {restic.test.isPending ? t('backups:restic.testing') : t('backups:restic.test')}
                  </Button>
                  <Button type="button" size="sm" variant="secondary" disabled={dirtyConfig || checking} onClick={() => check('initialize')}>
                    {restic.initialize.isPending ? t('backups:restic.initializing') : t('backups:restic.initialize')}
                  </Button>
                </div>
              </div>
            )}
          </SheetBody>
          <SheetFooter>
            <SheetCancel disabled={saving}>{t('common:cancel')}</SheetCancel>
            <Button type="submit" disabled={!dirty || saving}>{saving ? t('backups:restic.saving') : t('backups:restic.save')}</Button>
          </SheetFooter>
        </form>
      </Sheet>

      <Dialog
        open={restoreId !== null}
        onClose={() => setRestoreId(null)}
        title={t('backups:restic.confirmRestoreTitle')}
        description={t('backups:restic.confirmRestoreDescription', { id: restoreId ?? '' })}
        dismissible={!restic.restore.isPending}
        size="sm"
      >
        <DialogBody />
        <DialogFooter>
          <Button type="button" variant="secondary" onClick={() => setRestoreId(null)} disabled={restic.restore.isPending}>{t('common:cancel')}</Button>
          <Button type="button" variant="danger" onClick={restore} disabled={restic.restore.isPending}>
            {restic.restore.isPending ? t('backups:restic.restoring') : t('backups:restic.confirmRestore')}
          </Button>
        </DialogFooter>
      </Dialog>
    </section>
  );
}
