import { FieldList, InputField, ToggleField } from './FormFields';
import { FieldStatusChip } from './FieldStatusChip';
import type { NodeRedConfigFormData } from '@/shared/types';
import type { FieldDiff } from '../hooks/useConfigurationDiff';
import { useT } from '@/i18n';

interface BasicSettingsProps {
  settings: NodeRedConfigFormData;
  onUpdate: (field: keyof NodeRedConfigFormData, value: string | number | boolean) => void;
  disabled?: boolean;
  /** Port NRCC starts Node-RED with. When set, uiPort has no effect. */
  managedPort?: number;
  /**
   * Per-field validation state, keyed by the `NodeRedConfigFormData`
   * field name. The per-field `FieldStatusChip` renders next to each `InputField` /
   * `ToggleField` so the operator sees feedback while typing instead
   * of waiting for the Save-time toast.
   */
  fieldErrors?: Partial<Record<keyof NodeRedConfigFormData, FieldDiff['validation']>>;
}

export function BasicSettings({ settings, onUpdate, disabled, managedPort, fieldErrors }: BasicSettingsProps) {
  const { t } = useT();
  return (
    <div className="space-y-4">
      <FieldList>
        <InputField
          label={t('configuration:fields.uiPort.label')}
          field="uiPort"
          value={settings.uiPort}
          onChange={(v) => onUpdate('uiPort', v as number)}
          type="number"
          placeholder="1880"
          help={managedPort
            ? t('configuration:fields.uiPort.managedHelp', { port: managedPort })
            : t('configuration:fields.uiPort.help')}
          disabled={disabled || managedPort !== undefined}
          error={fieldErrors?.uiPort?.state === 'invalid'}
          status={<FieldStatusChip validation={fieldErrors?.uiPort ?? { state: 'valid' }} fieldKey="uiPort" />}
        />
        <InputField
          label={t('configuration:fields.uiHost.label')}
          field="uiHost"
          value={settings.uiHost}
          onChange={(v) => onUpdate('uiHost', v as string)}
          placeholder="0.0.0.0"
          help={t('configuration:fields.uiHost.help')}
          disabled={disabled}
          error={fieldErrors?.uiHost?.state === 'invalid'}
          status={<FieldStatusChip validation={fieldErrors?.uiHost ?? { state: 'valid' }} fieldKey="uiHost" />}
        />
        <InputField
          label={t('configuration:fields.httpAdminRoot.label')}
          field="httpAdminRoot"
          value={settings.httpAdminRoot}
          onChange={(v) => onUpdate('httpAdminRoot', v as string)}
          placeholder="/"
          help={t('configuration:fields.httpAdminRoot.help')}
          disabled={disabled}
          error={fieldErrors?.httpAdminRoot?.state === 'invalid'}
          status={<FieldStatusChip validation={fieldErrors?.httpAdminRoot ?? { state: 'valid' }} fieldKey="httpAdminRoot" />}
        />
        <InputField
          label={t('configuration:fields.httpNodeRoot.label')}
          field="httpNodeRoot"
          value={settings.httpNodeRoot}
          onChange={(v) => onUpdate('httpNodeRoot', v as string)}
          placeholder="/"
          help={t('configuration:fields.httpNodeRoot.help')}
          disabled={disabled}
          error={fieldErrors?.httpNodeRoot?.state === 'invalid'}
          status={<FieldStatusChip validation={fieldErrors?.httpNodeRoot ?? { state: 'valid' }} fieldKey="httpNodeRoot" />}
        />
        <ToggleField
          label={t('configuration:fields.disableEditor.label')}
          field="disableEditor"
          value={settings.disableEditor}
          onChange={(v) => onUpdate('disableEditor', v)}
          help={t('configuration:fields.disableEditor.help')}
          disabled={disabled}
          status={<FieldStatusChip validation={fieldErrors?.disableEditor ?? { state: 'valid' }} fieldKey="disableEditor" />}
        />
      </FieldList>
    </div>
  );
}
