import { Check, Minus } from 'lucide-react';
import { useT } from '@/i18n';
import { StatusChip } from '@/shared/components/ui';
import { ROUTES } from '@/shared/constants/routes';
import { securityVerdict, type SecurityPosture } from '../../lib';
import { Panel } from './Panel';

const CHECKS: Array<keyof SecurityPosture> = ['adminAuth', 'httpNodeAuth', 'httpStaticAuth', 'requireHttps'];
const VERDICT_VARIANT = { lockedDown: 'success', partial: 'warning', exposed: 'danger' } as const;

/** The four protection surfaces Node-RED exposes, each on or off. */
export function SecurityPanel({ posture }: { posture?: SecurityPosture }) {
  const { t } = useT();
  const verdict = posture && securityVerdict(posture);
  return (
    <Panel
      id="security"
      title={t('dashboard:board.security.title')}
      to={ROUTES.security}
      aside={verdict && (
        <StatusChip variant={VERDICT_VARIANT[verdict]} size="sm">
          {t(`dashboard:board.security.overall.${verdict}`)}
        </StatusChip>
      )}
    >
      <ul className="divide-y divide-ds-border-subtle text-sm">
        {CHECKS.map((check) => {
          const on = posture?.[check];
          return (
            <li key={check} className="flex items-center justify-between gap-3 py-2 first:pt-0 last:pb-0" data-testid={`security-${check}`}>
              <span className="text-ds-text-secondary">{t(`dashboard:board.security.checks.${check}`)}</span>
              <span className={on ? 'flex items-center gap-1.5 text-ds-on-tint-success' : 'flex items-center gap-1.5 text-ds-text-muted'}>
                {on ? <Check className="h-4 w-4" aria-hidden="true" /> : <Minus className="h-4 w-4" aria-hidden="true" />}
                {posture === undefined
                  ? t('dashboard:board.security.notReported')
                  : t(on ? 'dashboard:board.security.on' : 'dashboard:board.security.off')}
              </span>
            </li>
          );
        })}
      </ul>
    </Panel>
  );
}
