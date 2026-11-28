import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { i18n } from '@/i18n';
import enConfiguration from '@/locales/en/configuration.json';
import type { NodeRedConfigFormData } from '@/shared/types';
import { INITIAL_FORM_DATA } from '../lib/initialFormData';
import { NODERED_THEMES } from '../lib/noderedThemes';
import { EditorThemeSettings } from './EditorThemeSettings';

// Issue #1078 — Node-RED appearance section.
const copy = enConfiguration.noderedAppearance;

const renderSettings = (overrides: Partial<NodeRedConfigFormData> = {}) => {
  const onUpdate = vi.fn();
  render(<EditorThemeSettings settings={{ ...INITIAL_FORM_DATA, ...overrides }} onUpdate={onUpdate} />);
  return onUpdate;
};

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('EditorThemeSettings Node-RED appearance (issue #1078)', () => {
  it('is the first section and offers Default plus the 36 presets', () => {
    renderSettings();
    expect(screen.getAllByRole('heading', { level: 4 })[0]).toHaveTextContent(copy.title);
    const select = screen.getByLabelText(`${copy.presetLabel} (editorTheme.theme)`) as HTMLSelectElement;
    const options = Array.from(select.options);
    expect(options).toHaveLength(37);
    expect(options[0]).toHaveValue('');
    expect(options[0]).toHaveTextContent(copy.presetDefault);
    expect(options.slice(1).map((o) => o.value)).toEqual([...NODERED_THEMES]);
    expect(select).toHaveValue('');
  });

  it('keeps a live custom theme selected instead of falling back to a preset', () => {
    renderSettings({ editorThemePreset: 'custom-corp' });
    const select = screen.getByLabelText(`${copy.presetLabel} (editorTheme.theme)`) as HTMLSelectElement;
    expect(select).toHaveValue('custom-corp');
    expect(Array.from(select.options)).toHaveLength(38);
  });

  it('labels the preview deploy button through i18n', async () => {
    await i18n.changeLanguage('es');
    renderSettings();
    expect(screen.getByTestId('appearance-preview-accent')).toHaveTextContent('Desplegar');
  });

  it('reports a chosen preset through onUpdate', async () => {
    const user = userEvent.setup();
    const onUpdate = renderSettings();
    await user.selectOptions(screen.getByLabelText(`${copy.presetLabel} (editorTheme.theme)`), 'dracula');
    expect(onUpdate).toHaveBeenCalledWith('editorThemePreset', 'dracula');
  });

  it('keeps the code editor Theme select findable and distinct', () => {
    renderSettings();
    expect(screen.getByLabelText('Theme (editorTheme.codeEditor.options.theme)')).toHaveValue('vs');
  });

  it('shows the install and Monaco hints', () => {
    renderSettings();
    expect(screen.getByText(copy.presetHelp)).toBeVisible();
  });

  it('reports a changed color as a hex string', () => {
    const onUpdate = renderSettings();
    fireEvent.change(screen.getByLabelText(new RegExp(`^${copy.colors.headerBackground}`)), {
      target: { value: '#112233' },
    });
    expect(onUpdate).toHaveBeenCalledWith('editorColorHeaderBackground', '#112233');
  });

  it('shows the hex value of a set color and a per-field clear button', async () => {
    const user = userEvent.setup();
    const onUpdate = renderSettings({ editorColorAccent: '#00aa00' });
    expect(screen.getByText('#00aa00')).toBeVisible();
    await user.click(screen.getByRole('button', { name: `${copy.clear}: ${copy.colors.accent}` }));
    expect(onUpdate).toHaveBeenCalledWith('editorColorAccent', '');
  });

  it('hides the clear button for an unset color', () => {
    renderSettings();
    expect(screen.queryByRole('button', { name: new RegExp(`^${copy.clear}:`) })).not.toBeInTheDocument();
    expect(screen.getAllByText(copy.notSet)).toHaveLength(6);
  });

  it('reflects set colors in the preview and falls back for unset ones', () => {
    renderSettings({ editorColorHeaderBackground: '#ff0000', editorColorSidebarBackground: '#0000ff' });
    expect(screen.getByRole('img', { name: copy.previewLabel })).toBeInTheDocument();
    expect(screen.getByTestId('appearance-preview-header')).toHaveStyle({ backgroundColor: '#ff0000' });
    expect(screen.getByTestId('appearance-preview-sidebar')).toHaveStyle({ backgroundColor: '#0000ff' });
    expect(screen.getByTestId('appearance-preview-workspace').getAttribute('style')).toMatch(/background-color/);
  });

  it('resets the preset and all six colors to default', async () => {
    const user = userEvent.setup();
    const onUpdate = renderSettings({
      editorThemePreset: 'nord-ish',
      editorColorHeaderBackground: '#111111',
      editorColorHeaderText: '#222222',
      editorColorAccent: '#333333',
      editorColorWorkspaceBackground: '#444444',
      editorColorSidebarBackground: '#555555',
      editorColorEnvironmentBanner: '#666666',
    });
    await user.click(screen.getByRole('button', { name: copy.reset }));
    for (const field of [
      'editorThemePreset',
      'editorColorHeaderBackground',
      'editorColorHeaderText',
      'editorColorAccent',
      'editorColorWorkspaceBackground',
      'editorColorSidebarBackground',
      'editorColorEnvironmentBanner',
    ]) {
      expect(onUpdate).toHaveBeenCalledWith(field, '');
    }
    expect(onUpdate).toHaveBeenCalledTimes(7);
  });

  it('renders the Spanish copy', async () => {
    await i18n.changeLanguage('es');
    renderSettings();
    expect(screen.getAllByRole('heading', { level: 4 })[0]).toHaveTextContent('Apariencia de Node-RED');
  });
});
