import { useState } from 'react';
import { Button, Input, Sheet, SheetBody, SheetCancel, SheetFooter, StatusChip } from '@/shared/components/ui';
import { useT } from '@/i18n';
import type { BackupConfig } from '@/features/backups/services';
import { validateCron } from '@/features/backups/lib/cronUtils';
import { CronBuilder, type PresetType } from './CronBuilder';
import { dateTimeFromCron } from './cronBuilder.helpers';
import type { SchedulerState } from './BackupSummaryCards';

const RETENTION_FIELDS = [
  ['retentionManual', 'manual'],
  ['retentionAuto', 'auto'],
  ['retentionPreRestore', 'preRestore'],
] as const;

const STATE_VARIANT = { scheduled: 'success', unscheduled: 'neutral', failed: 'danger' } as const;

interface ScheduleRetentionSectionProps {
  /** The saved config; undefined until it loads. */
  config?: BackupConfig;
  state: SchedulerState;
  isSaving: boolean;
  /** Persists the whole config; rejects when the save fails (the caller reports it). */
  onSave: (config: BackupConfig) => Promise<unknown>;
}

type RetentionKey = (typeof RETENTION_FIELDS)[number][0];

/** A whole number from 1 to 3650, or null. */
function parseRetention(text: string): number | null {
  if (!/^\d+$/.test(text.trim())) return null;
  const value = Number(text);
  return value >= 1 && value <= 3650 ? value : null;
}

function sameConfig(a: BackupConfig, b: BackupConfig) {
  return JSON.stringify(a) === JSON.stringify(b);
}

/**
 * Automatic backups as one summary row (how often, how many are kept) with
 * the schedule and retention form in a side sheet. The draft is taken from
 * the saved config when the sheet opens, so background refetches never
 * overwrite what the operator is typing.
 */
export function ScheduleRetentionSection({ config, state, isSaving, onSave }: ScheduleRetentionSectionProps) {
  const { t, i18n } = useT();
  const [draft, setDraft] = useState<BackupConfig | null>(null);
  const [cronError, setCronError] = useState<string | undefined>();
  // Typed text per retention field, so clearing a field to retype it works.
  const [retentionText, setRetentionText] = useState<Record<RetentionKey, string>>({ retentionManual: '', retentionAuto: '', retentionPreRestore: '' });
  const open = draft !== null;
  const retention = Object.fromEntries(
    RETENTION_FIELDS.map(([key]) => [key, parseRetention(retentionText[key])]),
  ) as Record<RetentionKey, number | null>;
  const retentionValid = Object.values(retention).every((value) => value !== null);
  const next = draft && retentionValid ? { ...draft, ...(retention as Record<RetentionKey, number>) } : draft;
  const dirty = open && config !== undefined && next !== null && (!retentionValid || !sameConfig(next, config));

  const frequency = (() => {
    if (!config) return '';
    if (config.schedule !== 'custom') return t(`backups:scheduler.presets.${config.schedule}`);
    const once = dateTimeFromCron(config.customSchedule);
    if (!once) return `${t('backups:scheduler.cron')} ${config.customSchedule}`;
    const [, month, day] = once.date.split('-').map(Number);
    const date = new Date(2000, month - 1, day).toLocaleDateString(i18n.language, { day: 'numeric', month: 'short' });
    return t('backups:scheduler.runsOnce', { date, time: once.time });
  })();

  const openSheet = () => {
    if (!config) return;
    setCronError(undefined);
    setRetentionText({
      retentionManual: String(config.retentionManual),
      retentionAuto: String(config.retentionAuto),
      retentionPreRestore: String(config.retentionPreRestore),
    });
    setDraft(config);
  };

  const update = (patch: Partial<BackupConfig>) => setDraft((current) => (current ? { ...current, ...patch } : current));

  const save = async () => {
    if (!draft || !next || !retentionValid) return;
    if (draft.schedule === 'custom' && (!draft.customSchedule.trim() || !validateCron(draft.customSchedule))) {
      setCronError(t('backups:scheduler.pickDateTime'));
      return;
    }
    try {
      await onSave(next);
      setDraft(null);
    } catch {
      // The mutation already told the operator; keep the sheet open to fix it.
    }
  };

  return (
    <section aria-labelledby="backups-automatic-title" data-testid="backup-schedule" className="space-y-3 py-5">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between sm:gap-6">
        <div className="min-w-0 space-y-1">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <h2 id="backups-automatic-title" className="text-sm font-semibold text-ds-text-primary">{t('backups:automatic.title')}</h2>
            {config && (
              <StatusChip size="sm" variant={STATE_VARIANT[state]}>{t(`backups:automatic.states.${state}`)}</StatusChip>
            )}
          </div>
          <p className="text-xs text-ds-text-secondary">{t('backups:automatic.desc')}</p>
        </div>
        <Button type="button" variant="secondary" onClick={openSheet} disabled={!config} className="shrink-0">
          {t('backups:automatic.edit')}
        </Button>
      </div>

      {config && (
        <dl className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div className="min-w-0">
            <dt className="text-xs text-ds-text-secondary">{t('backups:scheduler.frequency')}</dt>
            <dd className="mt-0.5 text-sm text-ds-text-primary" data-testid="backup-frequency">{frequency}</dd>
          </div>
          <div className="min-w-0">
            <dt className="text-xs text-ds-text-secondary">{t('backups:retention.title')}</dt>
            <dd className="mt-0.5 text-sm text-ds-text-primary" data-testid="backup-retention">
              {t('backups:automatic.retentionSummary', {
                manual: config.retentionManual,
                auto: config.retentionAuto,
                preRestore: config.retentionPreRestore,
              })}
            </dd>
          </div>
        </dl>
      )}

      <Sheet
        open={open}
        onClose={() => setDraft(null)}
        title={t('backups:automatic.title')}
        description={t('backups:automatic.sheetDesc')}
        dirty={dirty}
        dismissible={!isSaving}
      >
        {draft && (
          <form
            className="flex min-h-0 flex-1 flex-col"
            onSubmit={(event) => {
              event.preventDefault();
              void save();
            }}
          >
            <SheetBody>
              <fieldset className="space-y-3">
                <legend className="mb-1 text-sm font-semibold text-ds-text-primary">{t('backups:scheduler.title')}</legend>
                <p className="text-xs text-ds-text-secondary">{t('backups:scheduler.desc')}</p>
                <CronBuilder
                  schedule={draft.schedule as PresetType}
                  customSchedule={draft.customSchedule}
                  onChange={(cron) => {
                    setCronError(undefined);
                    update({ customSchedule: cron });
                  }}
                  onPresetChange={(preset) => {
                    const schedule = (preset || 'disabled') as BackupConfig['schedule'];
                    setCronError(undefined);
                    update({ schedule, enabled: schedule !== 'disabled', customSchedule: schedule === 'custom' ? draft.customSchedule : '' });
                  }}
                />
                {cronError && <p role="alert" className="text-xs text-error">{cronError}</p>}
              </fieldset>

              <fieldset className="space-y-3">
                <legend className="mb-1 text-sm font-semibold text-ds-text-primary">{t('backups:retention.title')}</legend>
                <p className="text-xs text-ds-text-secondary">{t('backups:retention.desc')}</p>
                <div className="grid gap-3 sm:grid-cols-3">
                  {RETENTION_FIELDS.map(([key, label]) => (
                    <Input
                      key={key}
                      id={`backup-retention-${label}`}
                      label={t(`backups:retention.${label}`)}
                      type="number"
                      inputMode="numeric"
                      min={1}
                      max={3650}
                      value={retentionText[key]}
                      onChange={(event) => setRetentionText((current) => ({ ...current, [key]: event.target.value }))}
                      error={retention[key] === null ? t('backups:automatic.retentionInvalid') : undefined}
                      className="tabular-nums"
                    />
                  ))}
                </div>
              </fieldset>
            </SheetBody>
            <SheetFooter>
              <SheetCancel disabled={isSaving}>{t('common:cancel')}</SheetCancel>
              <Button type="submit" disabled={!dirty || !retentionValid || isSaving} aria-busy={isSaving}>
                {isSaving ? t('common:saving') : t('backups:automatic.save')}
              </Button>
            </SheetFooter>
          </form>
        )}
      </Sheet>
    </section>
  );
}
