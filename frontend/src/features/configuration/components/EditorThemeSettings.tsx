import { InputField, ToggleField, SelectField, FieldLabel } from './FormFields';
import { ImageUpload } from './ImageUpload';
import { EDITOR_COLOR_FORM_FIELDS } from '@/shared/types';
import type { EditorColors, EditorColorFormField, NodeRedConfigFormData } from '@/shared/types';
import { useT } from '@/i18n';
import { NODERED_THEMES } from '../lib/noderedThemes';

const COLOR_KEYS = Object.keys(EDITOR_COLOR_FORM_FIELDS) as (keyof EditorColors)[];

// Neutral swatch colors for unset fields; the real editor keeps its own.
const PREVIEW_FALLBACK: Record<keyof EditorColors, string> = {
  headerBackground: '#4b5563',
  headerText: '#ffffff',
  accent: '#6b7280',
  workspaceBackground: '#f3f4f6',
  sidebarBackground: '#e5e7eb',
  environmentBanner: '#d1d5db',
};

// A color input cannot represent "unset", so it shows black until picked.
const PICKER_PLACEHOLDER = '#000000';

interface EditorThemeSettingsProps {
  settings: NodeRedConfigFormData;
  onUpdate: (field: keyof NodeRedConfigFormData, value: string | number | boolean) => void;
  disabled?: boolean;
}

export function EditorThemeSettings({ settings, onUpdate, disabled }: EditorThemeSettingsProps) {
  const { t } = useT();
  const colorValue = (key: keyof EditorColors) =>
    (settings[EDITOR_COLOR_FORM_FIELDS[key]] as string | undefined) ?? '';
  const preview = (key: keyof EditorColors) => colorValue(key) || PREVIEW_FALLBACK[key];
  const resetAppearance = () => {
    onUpdate('editorThemePreset', '');
    for (const field of Object.values(EDITOR_COLOR_FORM_FIELDS)) onUpdate(field as EditorColorFormField, '');
  };
  return (
    <div className="space-y-4">
      <div className="space-y-6">
        {/* Node-RED appearance */}
        <div>
          <h4 className="mb-2 text-xs font-semibold uppercase tracking-wide text-ds-text-secondary">{t('configuration:noderedAppearance.title')}</h4>
          <p className="mb-3 text-xs text-ds-text-muted">{t('configuration:noderedAppearance.description')}</p>
          <div className="space-y-4">
            <div>
              <SelectField
                label={t('configuration:noderedAppearance.presetLabel')}
                field="editorThemePreset"
                value={settings.editorThemePreset ?? ''}
                onChange={(v) => onUpdate('editorThemePreset', v)}
                options={[
                  { value: '', label: t('configuration:noderedAppearance.presetDefault') },
                  ...NODERED_THEMES.map((name) => ({ value: name, label: name })),
                  // A live theme NRCC does not ship (third-party plugin) stays selectable.
                  ...(settings.editorThemePreset && !(NODERED_THEMES as readonly string[]).includes(settings.editorThemePreset)
                    ? [{ value: settings.editorThemePreset, label: settings.editorThemePreset }]
                    : []),
                ]}
                disabled={disabled}
              />
              <p className="mt-1 text-xs text-ds-text-muted">{t('configuration:noderedAppearance.presetHelp')}</p>
            </div>

            <div>
              <h5 className="mb-1 text-xs font-semibold text-ds-text-secondary">{t('configuration:noderedAppearance.colorsTitle')}</h5>
              <p className="mb-2 text-xs text-ds-text-muted">{t('configuration:noderedAppearance.colorsHelp')}</p>
              <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                {COLOR_KEYS.map((key) => {
                  const field = EDITOR_COLOR_FORM_FIELDS[key];
                  const id = `cfg-${field}`;
                  const label = t(`configuration:noderedAppearance.colors.${key}`);
                  const value = colorValue(key);
                  return (
                    <div key={key} className="space-y-1">
                      <FieldLabel label={label} settingKey={`editorColors.${key}`} htmlFor={id} />
                      <div className="flex items-center gap-2">
                        <input
                          id={id}
                          type="color"
                          aria-label={label}
                          value={value || PICKER_PLACEHOLDER}
                          onChange={(e) => onUpdate(field, e.target.value)}
                          disabled={disabled}
                          className="h-9 w-12 cursor-pointer rounded-md border border-solid border-[var(--ds-border-strong)] bg-transparent p-0.5 disabled:cursor-not-allowed disabled:opacity-50"
                        />
                        <span className="font-mono text-xs text-ds-text-primary">
                          {value || <span className="font-sans text-ds-text-muted">{t('configuration:noderedAppearance.notSet')}</span>}
                        </span>
                        {value && (
                          <button
                            type="button"
                            onClick={() => onUpdate(field, '')}
                            disabled={disabled}
                            aria-label={`${t('configuration:noderedAppearance.clear')}: ${label}`}
                            className="rounded-md border border-solid border-[var(--ds-border-strong)] px-2 py-1 text-xs text-ds-text-secondary hover:text-ds-text-primary focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary disabled:cursor-not-allowed disabled:opacity-50"
                          >
                            {t('configuration:noderedAppearance.clear')}
                          </button>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>

            <div>
              <h5 className="mb-1 text-xs font-semibold text-ds-text-secondary">{t('configuration:noderedAppearance.previewTitle')}</h5>
              <div
                role="img"
                aria-label={t('configuration:noderedAppearance.previewLabel')}
                className="overflow-hidden rounded-md border border-solid border-[var(--ds-border-strong)] text-[10px]"
              >
                <div
                  data-testid="appearance-preview-header"
                  className="flex items-center justify-between px-3 py-2 font-semibold"
                  style={{ backgroundColor: preview('headerBackground'), color: preview('headerText') }}
                >
                  <span>Node-RED</span>
                  <span
                    data-testid="appearance-preview-accent"
                    className="rounded px-2 py-0.5"
                    style={{ backgroundColor: preview('accent'), color: preview('headerText') }}
                  >
                    {t('configuration:noderedAppearance.previewDeploy')}
                  </span>
                </div>
                {/* The banner renders under the header, as the generated stylesheet does. */}
                <div
                  data-testid="appearance-preview-banner"
                  className="h-1"
                  style={{ backgroundColor: preview('environmentBanner') }}
                />
                <div className="flex h-16">
                  <div
                    data-testid="appearance-preview-workspace"
                    className="flex-1"
                    style={{ backgroundColor: preview('workspaceBackground') }}
                  />
                  <div
                    data-testid="appearance-preview-sidebar"
                    className="w-1/4"
                    style={{ backgroundColor: preview('sidebarBackground') }}
                  />
                </div>
              </div>
            </div>

            <button
              type="button"
              onClick={resetAppearance}
              disabled={disabled}
              className="rounded-md border border-solid border-[var(--ds-border-strong)] px-3 py-1.5 text-xs text-ds-text-secondary hover:text-ds-text-primary focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary disabled:cursor-not-allowed disabled:opacity-50"
            >
              {t('configuration:noderedAppearance.reset')}
            </button>
          </div>
        </div>

        {/* Page Settings */}
        <div>
          <h4 className="mb-2 text-xs font-semibold uppercase tracking-wide text-ds-text-secondary">{t('configuration:editorPage')}</h4>
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <InputField
              label={t('configuration:fields.editorPageTitle.label')}
              field="editorPageTitle"
              value={settings.editorPageTitle}
              onChange={(v) => onUpdate('editorPageTitle', v as string)}
              placeholder="Node-RED"
              disabled={disabled}
            />
            <div>
              <ImageUpload
                label={t('configuration:fields.editorPageFavicon.label')}
                field="editorPageFavicon"
                value={settings.editorPageFavicon}
                onChange={(v) => onUpdate('editorPageFavicon', v)}
                type="favicon"
                help={t('configuration:fields.editorPageFavicon.help')}
              />
            </div>
          </div>
        </div>

        {/* Header Settings */}
        <div>
          <h4 className="mb-2 text-xs font-semibold uppercase tracking-wide text-ds-text-secondary">{t('configuration:sections.header')}</h4>
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <InputField
              label={t('configuration:fields.editorHeaderTitle.label')}
              field="editorHeaderTitle"
              value={settings.editorHeaderTitle}
              onChange={(v) => onUpdate('editorHeaderTitle', v as string)}
              placeholder="Node-RED"
              disabled={disabled}
            />
            <InputField
              label={t('configuration:fields.editorHeaderUrl.label')}
              field="editorHeaderUrl"
              value={settings.editorHeaderUrl}
              onChange={(v) => onUpdate('editorHeaderUrl', v as string)}
              placeholder="http://nodered.org"
              disabled={disabled}
            />
            <div className="md:col-span-2">
              <ImageUpload
                label={t('configuration:fields.editorHeaderImage.label')}
                field="editorHeaderImage"
                value={settings.editorHeaderImage}
                onChange={(v) => onUpdate('editorHeaderImage', v)}
                type="header"
                help={t('configuration:fields.editorHeaderImage.help')}
              />
            </div>
          </div>
        </div>

        {/* Palette */}
        <div>
          <h4 className="mb-2 text-xs font-semibold uppercase tracking-wide text-ds-text-secondary">{t('configuration:sections.palette')}</h4>
          <div className="space-y-3">
            <ToggleField
              label={t('configuration:fields.editorPaletteEditable.label')}
              field="editorPaletteEditable"
              value={settings.editorPaletteEditable}
              onChange={(v) => onUpdate('editorPaletteEditable', v)}
              help={t('configuration:fields.editorPaletteEditable.help')}
              disabled={disabled}
            />
            <InputField
              label={t('configuration:fields.editorPaletteCatalogues.label')}
              field="editorPaletteCatalogues"
              value={settings.editorPaletteCatalogues}
              onChange={(v) => onUpdate('editorPaletteCatalogues', v as string)}
              placeholder="https://catalogue.nodered.org/catalogue.json"
              disabled={disabled}
            />
          </div>
        </div>

        {/* Code Editor */}
        <div>
          <h4 className="mb-2 text-xs font-semibold uppercase tracking-wide text-ds-text-secondary">{t('configuration:codeEditor')}</h4>
          <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
            <SelectField
              label={t('configuration:fields.editorCodeLib.label')}
              field="editorCodeLib"
              value={settings.editorCodeLib}
              onChange={(v) => onUpdate('editorCodeLib', v)}
              options={[
                { value: 'ace', label: 'Ace' },
                { value: 'monaco', label: 'Monaco' },
              ]}
              disabled={disabled}
            />
            <SelectField
              label={t('configuration:fields.editorCodeTheme.label')}
              field="editorCodeTheme"
              value={settings.editorCodeTheme}
              onChange={(v) => onUpdate('editorCodeTheme', v)}
              options={[
                { value: 'vs', label: 'Light (vs)' },
                { value: 'vs-dark', label: 'Dark (vs-dark)' },
                { value: 'hc-black', label: 'High Contrast' },
              ]}
              disabled={disabled}
            />
            <InputField
              label={t('configuration:fields.editorCodeFontSize.label')}
              field="editorCodeFontSize"
              value={settings.editorCodeFontSize}
              onChange={(v) => onUpdate('editorCodeFontSize', v as number)}
              type="number"
              disabled={disabled}
            />
          </div>
        </div>

        {/* Misc */}
        <div>
          <h4 className="mb-2 text-xs font-semibold uppercase tracking-wide text-ds-text-secondary">{t('configuration:sections.misc')}</h4>
          <div className="space-y-3">
            <ToggleField
              label={t('configuration:fields.editorUserMenu.label')}
              field="editorUserMenu"
              value={settings.editorUserMenu}
              onChange={(v) => onUpdate('editorUserMenu', v)}
              disabled={disabled}
            />
            <ToggleField
              label={t('configuration:fields.editorTours.label')}
              field="editorTours"
              value={settings.editorTours}
              onChange={(v) => onUpdate('editorTours', v)}
              disabled={disabled}
            />
            <ToggleField
              label={t('configuration:fields.editorProjectsEnabled.label')}
              field="editorProjectsEnabled"
              value={settings.editorProjectsEnabled}
              onChange={(v) => onUpdate('editorProjectsEnabled', v)}
              disabled={disabled}
            />
          </div>
        </div>

        {/* Login Image */}
        <div>
          <h4 className="mb-2 text-xs font-semibold uppercase tracking-wide text-ds-text-secondary">{t('configuration:loginScreen')}</h4>
          <ImageUpload
            label={t('configuration:fields.editorLoginImage.label')}
            field="editorLoginImage"
            value={settings.editorLoginImage}
            onChange={(v) => onUpdate('editorLoginImage', v)}
            type="login"
            help={t('configuration:fields.editorLoginImage.help')}
          />
          <div className="mt-3">
            <InputField
              label={t('configuration:fields.editorLogoutRedirect.label')}
              field="editorLogoutRedirect"
              value={settings.editorLogoutRedirect}
              onChange={(v) => onUpdate('editorLogoutRedirect', v as string)}
              placeholder="http://example.com"
              help={t('configuration:fields.editorLogoutRedirect.help')}
              disabled={disabled}
            />
          </div>
        </div>
      </div>
    </div>
  );
}
