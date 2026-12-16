import { StatusChip } from '@/shared/components/ui/StatusChip';
import type { CredentialStoreStatus as CredentialStoreStatusData } from '@/shared/types';
import { useT } from '@/i18n';

const VARIANT = {
  configured: 'success',
  generated: 'warning',
  plaintext: 'warning',
  none: 'neutral',
  unknown: 'neutral',
} as const;

// Read-only: shows where Node-RED keeps its credentials file and how it is
// encrypted. The server never sends credential or secret content.
export function CredentialStoreStatus({ status }: { status?: CredentialStoreStatusData }) {
  const { t } = useT();
  if (!status) return null;
  const warning = status.state === 'generated' || status.state === 'plaintext' ? status.state : null;
  return (
    <div className="mt-3 space-y-2" data-testid="credential-store-status">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-ds-text-secondary">
        <span>{t('configuration:credentialStore.label')}</span>
        {status.path && <code className="break-all font-mono text-ds-text-primary">{status.path}</code>}
        <StatusChip variant={VARIANT[status.state]} size="sm">
          {t(`configuration:credentialStore.state.${status.state}`)}
        </StatusChip>
      </div>
      {warning && (
        <p role="status" className="rounded-box border border-ds-warning/40 bg-ds-warning/10 px-3 py-2 text-sm text-ds-on-tint-warning">
          {t(`configuration:credentialStore.warning.${warning}`)}
        </p>
      )}
    </div>
  );
}
