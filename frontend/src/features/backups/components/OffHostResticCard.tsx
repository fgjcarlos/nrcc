import { useEffect, useState } from 'react';
import { toast } from 'sonner';
import { Button, Input, Select } from '@/shared/components/ui';
import { useAuth } from '@/features/auth/hooks/useAuth';
import { useT } from '@/i18n';
import { useResticBackups } from '../hooks/useResticBackups';
import type { ResticConfigInput, ResticRetention } from '../types';

const blank = (): ResticConfigInput => ({ enabled: false, repositoryType: 'local', repository: '' });
const secrets = ['accessKey', 'secretKey', 'accountId', 'applicationKey', 'password', 'username', 'backendPassword', 'sshPrivateKey', 'sshKnownHosts'] as const;
const labels = { accessKey: 'accessKey', secretKey: 'secretKey', accountId: 'accountId', applicationKey: 'applicationKey', password: 'password', username: 'username', backendPassword: 'backendPassword', sshPrivateKey: 'sshPrivateKey', sshKnownHosts: 'sshKnownHosts' } as const;
const configuredFlags = { accessKey: 'accessKeyConfigured', secretKey: 'secretKeyConfigured', accountId: 'accountIdConfigured', applicationKey: 'applicationKeyConfigured', password: 'passwordConfigured', username: 'usernameConfigured', backendPassword: 'backendPasswordConfigured', sshPrivateKey: 'sshPrivateKeyConfigured', sshKnownHosts: 'sshKnownHostsConfigured' } as const;

export function OffHostResticCard() {
  const { user } = useAuth();
  const { t } = useT();
  const restic = useResticBackups(user?.role === 'admin');
  const [draft, setDraft] = useState<ResticConfigInput>(blank);
  const [retention, setRetention] = useState<ResticRetention>({ keepDaily: 0, keepWeekly: 0, keepMonthly: 0 });
  const [restoreId, setRestoreId] = useState<string | null>(null);
  useEffect(() => {
    const config = restic.config.data;
    if (config) {
      setDraft({ enabled: config.enabled, repositoryType: (config.repositoryType as ResticConfigInput['repositoryType']) || 'local', repository: config.repository || '', endpoint: config.endpoint || '', bucket: config.bucket || '' });
    }
  }, [restic.config.data]);
  useEffect(() => {
    if (restic.status.data) setRetention({ keepDaily: restic.status.data.keepDaily, keepWeekly: restic.status.data.keepWeekly, keepMonthly: restic.status.data.keepMonthly });
  }, [restic.status.data]);
  if (user?.role !== 'admin') return null;
  const set = (key: keyof ResticConfigInput, value: string | boolean) => setDraft((current) => ({ ...current, [key]: value }));
  const save = () => {
    const input: ResticConfigInput = { ...draft };
    const applicableSecrets = {
      local: ['password'], sftp: ['username', 'backendPassword', 'sshPrivateKey', 'sshKnownHosts', 'password'],
      s3: ['accessKey', 'secretKey', 'password'], b2: ['accountId', 'applicationKey', 'password'], rest: ['username', 'backendPassword', 'password'],
    }[draft.repositoryType] as typeof secrets[number][];
    for (const key of secrets) {
      if (!applicableSecrets.includes(key)) { delete input[key]; continue; }
      const value = input[key]?.trim();
      if (value) input[key] = value;
      else delete input[key];
    }
    restic.saveConfig.mutate(input, { onSuccess: () => toast.success(t('backups:restic.saved')), onError: () => toast.error(t('backups:restic.saveFailed')) });
  };
  const action = (mutation: typeof restic.initialize, success: string, failure: string) => mutation.mutate(undefined, { onSuccess: () => toast.success(t(success)), onError: () => toast.error(t(failure)) });
  const field = (key: typeof secrets[number]) => <div key={key}><Input label={t(`backups:restic.${labels[key]}`)} type="password" autoComplete="new-password" value={draft[key] || ''} onChange={(event) => set(key, event.target.value)} />{restic.config.data?.[configuredFlags[key]] && <span className="text-xs text-ds-text-secondary">{t('backups:restic.credentialConfigured')}</span>}</div>;
  return <section aria-labelledby="restic-title" className="space-y-4 py-5">
    <div><h2 id="restic-title" className="text-lg font-semibold">{t('backups:restic.title')}</h2><p className="text-sm text-ds-text-secondary">{t('backups:restic.description')}</p></div>
    <label className="flex items-center gap-2"><input type="checkbox" checked={draft.enabled} onChange={(event) => set('enabled', event.target.checked)} />{t('backups:restic.enabled')}</label>
    <label className="block space-y-1 text-sm"><span>{t('backups:restic.repositoryType')}</span><Select aria-label={t('backups:restic.repositoryType')} value={draft.repositoryType} onChange={(event) => set('repositoryType', event.target.value)}>{(['local', 'sftp', 's3', 'b2', 'rest'] as const).map((value) => <option key={value} value={value}>{t(`backups:restic.types.${value}`)}</option>)}</Select></label>
    <div className="grid gap-3 sm:grid-cols-2"><Input label={t('backups:restic.repository')} value={draft.repository} onChange={(event) => set('repository', event.target.value)} />{draft.repositoryType === 's3' && <><Input label={t('backups:restic.endpoint')} value={draft.endpoint || ''} onChange={(event) => set('endpoint', event.target.value)} /><Input label={t('backups:restic.bucket')} value={draft.bucket || ''} onChange={(event) => set('bucket', event.target.value)} />{secrets.slice(0, 2).map(field)}</>}{draft.repositoryType === 'b2' && secrets.slice(2, 4).map(field)}{draft.repositoryType === 'sftp' && <>{secrets.slice(5).map(field)}</>}{draft.repositoryType === 'rest' && <>{field('username')}{field('backendPassword')}</>}{field('password')}</div>
    <Button type="button" onClick={save} disabled={restic.saveConfig.isPending}>{t('backups:restic.save')}</Button>
    <div className="flex flex-wrap gap-2"><Button type="button" variant="secondary" disabled={restic.initialize.isPending} onClick={() => action(restic.initialize, 'backups:restic.initialized', 'backups:restic.actionFailed')}>{t('backups:restic.initialize')}</Button><Button type="button" variant="secondary" disabled={restic.test.isPending} onClick={() => action(restic.test, 'backups:restic.tested', 'backups:restic.actionFailed')}>{t('backups:restic.test')}</Button></div>
    {restic.status.data && <div aria-label={t('backups:restic.status')} className="text-sm"><p>{t('backups:restic.lastRun')}: {restic.status.data.lastRunAt || t('backups:restic.never')}</p><p>{t('backups:restic.result')}: {restic.status.data.lastResult || t('backups:restic.unknown')}</p><p>{t('backups:restic.snapshotCount')}: {restic.status.data.snapshotCount}</p><p>{t('backups:restic.repositorySize')}: {restic.status.data.repositorySizeBytes} B</p></div>}
    <fieldset className="space-y-3"><legend className="font-semibold">{t('backups:restic.retention')}</legend><div className="grid gap-3 sm:grid-cols-3">{(['keepDaily', 'keepWeekly', 'keepMonthly'] as const).map((key) => <Input key={key} type="number" min={0} label={t(`backups:restic.${key}`)} value={retention[key]} onChange={(event) => setRetention((current) => ({ ...current, [key]: Math.max(0, Number(event.target.value)) }))} />)}</div><p className="text-sm text-ds-text-secondary">{t('backups:restic.zeroRetention')}</p><Button type="button" variant="secondary" onClick={() => restic.saveRetention.mutate(retention, { onSuccess: () => toast.success(t('backups:restic.retentionSaved')), onError: () => toast.error(t('backups:restic.saveFailed')) })}>{t('backups:restic.saveRetention')}</Button></fieldset>
    <div><h3 className="font-semibold">{t('backups:restic.snapshots')}</h3>{restic.snapshots.data?.map((snapshot) => <div key={snapshot.id} className="flex flex-wrap items-center justify-between gap-2 border-b border-ds-border-subtle py-2"><span>{snapshot.id} · {new Date(snapshot.time).toLocaleString()}</span><Button type="button" variant="secondary" onClick={() => setRestoreId(snapshot.id)}>{t('backups:restic.restore')}</Button></div>)}</div>
    {restoreId && <div role="dialog" aria-modal="true" aria-labelledby="restic-restore-title" className="rounded-box border border-ds-border-subtle p-4"><h3 id="restic-restore-title" className="font-semibold">{t('backups:restic.confirmRestoreTitle')}</h3><p>{t('backups:restic.confirmRestoreDescription', { id: restoreId })}</p><div className="mt-3 flex gap-2"><Button type="button" disabled={restic.restore.isPending} onClick={() => restic.restore.mutate(restoreId, { onSuccess: () => { toast.success(t('backups:restic.restored')); setRestoreId(null); }, onError: () => toast.error(t('backups:restic.actionFailed')) })}>{t('backups:restic.confirmRestore')}</Button><Button type="button" variant="secondary" onClick={() => setRestoreId(null)}>{t('common:cancel')}</Button></div></div>}
  </section>;
}
