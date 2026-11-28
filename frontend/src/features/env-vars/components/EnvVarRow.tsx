import { type EffectiveEnvVar } from '@/features/env-vars/services/envService';
import { Eye, EyeOff, Trash2, Pencil } from 'lucide-react';
import { useT } from '@/i18n';
import { StatusChip } from '@/shared/components/ui';

const SOURCE_LABEL = {
  nrcc: 'env-vars:sourceNrcc',
  dotenv: 'env-vars:sourceDotenv',
  'node-red': 'env-vars:sourceNodeRed',
  container: 'env-vars:sourceContainer',
} as const;

export function EnvVarRow({ envVar, canManage, onDelete, onToggleSecret, onEdit, showSecret }: {
  envVar: EffectiveEnvVar;
  /** Admin and the key lives in NRCC's store: only then can it be edited or deleted. */
  canManage: boolean;
  onDelete: (key: string) => void;
  onToggleSecret: (key: string) => void;
  onEdit: (envVar: EffectiveEnvVar) => void;
  showSecret: boolean;
}) {
  const { t } = useT();
  return (
    <tr>
      <td data-label={t('env-vars:colKey')} className="font-mono">{envVar.key}</td>
      <td data-label={t('env-vars:colValue')} className="font-mono [overflow-wrap:anywhere]">
        <div className="flex items-center gap-2">
          {envVar.type === 'secret' ? (
            <>
              <span>{showSecret ? envVar.value : '••••••••'}</span>
              <button
                type="button"
                onClick={() => onToggleSecret(envVar.key)}
                aria-label={t(showSecret ? 'env-vars:hideValue' : 'env-vars:showValue', { key: envVar.key })}
                aria-pressed={showSecret}
                className="rounded p-1 text-ds-text-muted hover:text-base-content"
              >
                {showSecret ? <EyeOff className="w-4 h-4" aria-hidden="true" /> : <Eye className="w-4 h-4" aria-hidden="true" />}
              </button>
            </>
          ) : (
            envVar.value
          )}
        </div>
      </td>
      <td data-label={t('env-vars:colType')}>
        {/* Type and source are data, not state: neutral chips (colour is reserved for state). */}
        <StatusChip size="sm" className="whitespace-nowrap">{envVar.type}</StatusChip>
        {envVar.type === 'secret' && (
          <span className="ml-2 text-xs text-ds-text-muted">{t('env-vars:runtimeOnly')}</span>
        )}
      </td>
      <td data-label={t('env-vars:colSource')}>
        <StatusChip size="sm" className="whitespace-nowrap">
          {t(SOURCE_LABEL[envVar.source])}
        </StatusChip>
      </td>
      <td data-label={t('env-vars:colOverrides')} className="text-xs text-ds-text-secondary">
        {envVar.shadows.length === 0 ? '-' : (
          <ul className="space-y-0.5">
            {envVar.shadows.map((shadow) => (
              <li key={shadow.source} className="font-mono [overflow-wrap:anywhere]">
                {t(SOURCE_LABEL[shadow.source])}: {shadow.encrypted ? t('env-vars:overrideSecret') : shadow.value || '-'}
              </li>
            ))}
          </ul>
        )}
      </td>
      <td data-label={t('env-vars:colDescription')} className="text-ds-text-secondary">{envVar.description || '-'}</td>
      <td data-label={t('env-vars:colActions')} className="text-right">
        {canManage && (
          <div className="flex items-center justify-end gap-2">
            <button
              onClick={() => onEdit(envVar)}
              aria-label={`${t('common:edit')} ${envVar.key}`}
              className="rounded p-2 text-primary transition-colors hover:bg-primary/10"
            >
              <Pencil className="w-4 h-4" aria-hidden="true" />
            </button>
            <button
              onClick={() => onDelete(envVar.key)}
              aria-label={`${t('common:delete')} ${envVar.key}`}
              className="rounded p-2 text-error transition-colors hover:bg-error/10"
            >
              <Trash2 className="w-4 h-4" aria-hidden="true" />
            </button>
          </div>
        )}
      </td>
    </tr>
  );
}

export default EnvVarRow;
