import { InputField, ToggleField } from './FormFields';
import { FieldStatusChip } from './FieldStatusChip';
import type { NodeRedConfigFormData } from '@/shared/types';
import type { FieldDiff } from '../hooks/useConfigurationDiff';
import { useT } from '@/i18n';

interface BasicSettingsProps {
  settings: NodeRedConfigFormData;
  onUpdate: (field: keyof NodeRedConfigFormData, value: string | number | boolean) => void;
  disabled?: boolean;
  /**
   * Per-field validation state, keyed by the `NodeRedConfigFormData`
   * field name. The per-field `FieldStatusChip` renders next to each `InputField` /
   * `ToggleField` so the operator sees feedback while typing instead
   * of waiting for the Save-time toast.
   */
  fieldErrors?: Partial<Record<keyof NodeRedConfigFormData, FieldDiff['validation']>>;
}

export function BasicSettings({ settings, onUpdate, disabled, fieldErrors }: BasicSettingsProps) {
  const { t } = useT();
  return (
    <div className="space-y-4">
      <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
        <div className="space-y-1">
          <InputField
            label={t('configuration:fields.uiPort.label')}
            field="uiPort"
            value={settings.uiPort}
            onChange={(v) => onUpdate('uiPort', v as number)}
            type="number"
            placeholder="1880"
            help={t('configuration:fields.uiPort.help')}
            disabled={disabled}
            error={fieldErrors?.uiPort?.state === 'invalid'}
          />
          <FieldStatusChip validation={fieldErrors?.uiPort ?? { state: 'valid' }} fieldKey="uiPort" />
        </div>
        <div className="space-y-1">
          <InputField
            label={t('configuration:fields.uiHost.label')}
            field="uiHost"
            value={settings.uiHost}
            onChange={(v) => onUpdate('uiHost', v as string)}
            placeholder="0.0.0.0"
            help={t('configuration:fields.uiHost.help')}
            disabled={disabled}
            error={fieldErrors?.uiHost?.state === 'invalid'}
          />
          <FieldStatusChip validation={fieldErrors?.uiHost ?? { state: 'valid' }} fieldKey="uiHost" />
        </div>
        <div className="space-y-1">
          <InputField
            label={t('configuration:fields.httpAdminRoot.label')}
            field="httpAdminRoot"
            value={settings.httpAdminRoot}
            onChange={(v) => onUpdate('httpAdminRoot', v as string)}
            placeholder="/"
            help={t('configuration:fields.httpAdminRoot.help')}
            disabled={disabled}
            error={fieldErrors?.httpAdminRoot?.state === 'invalid'}
          />
          <FieldStatusChip validation={fieldErrors?.httpAdminRoot ?? { state: 'valid' }} fieldKey="httpAdminRoot" />
        </div>
        <div className="space-y-1">
          <InputField
            label={t('configuration:fields.httpNodeRoot.label')}
            field="httpNodeRoot"
            value={settings.httpNodeRoot}
            onChange={(v) => onUpdate('httpNodeRoot', v as string)}
            placeholder="/"
            help={t('configuration:fields.httpNodeRoot.help')}
            disabled={disabled}
            error={fieldErrors?.httpNodeRoot?.state === 'invalid'}
          />
          <FieldStatusChip validation={fieldErrors?.httpNodeRoot ?? { state: 'valid' }} fieldKey="httpNodeRoot" />
        </div>
        <div className="md:col-span-2 space-y-1">
          <ToggleField
            label={t('configuration:fields.disableEditor.label')}
            field="disableEditor"
            value={settings.disableEditor}
            onChange={(v) => onUpdate('disableEditor', v)}
            help={t('configuration:fields.disableEditor.help')}
            disabled={disabled}
          />
          <FieldStatusChip
            validation={fieldErrors?.disableEditor ?? { state: 'valid' }}
            fieldKey="disableEditor"
          />
        </div>
      </div>
    </div>
  );
}
