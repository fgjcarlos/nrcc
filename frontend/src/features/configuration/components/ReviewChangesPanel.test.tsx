import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, cleanup, fireEvent, within } from '@testing-library/react';
import { ReviewChangesPanel } from './ReviewChangesPanel';
import { hasOpenModalLayerAbove, MODAL_LAYER_Z_INDEX } from '@/shared/hooks/useModalKeyboard';
import { Dialog } from '@/shared/components/ui/Dialog';
import type {
  ConfigurationDiff,
  FieldDiff,
} from '../hooks/useConfigurationDiff';
import type { NodeRedConfigFormData } from '@/shared/types';

// Mock the i18n module so the component can resolve `useT` in this
// sandbox (the real `react-i18next` chain is unavailable locally).
vi.mock('@/i18n', () => ({
  useT: () => ({
    t: (key: string, params?: Record<string, unknown>) => {
      if (!params) return key;
      return key.replace(/\{\{(\w+)\}\}/g, (_, name) => String(params[name]));
    },
  }),
}));

function makeDiff(overrides: Partial<Record<keyof NodeRedConfigFormData, Partial<FieldDiff>>> = {}): ConfigurationDiff {
  const base = {
    configuredValue: 'old',
    effectiveValue: 'old',
    formValue: 'old',
    effectiveLabel: 'Effective (NRCC-loaded)',
    source: 'settings.js' as const,
    pending: false,
    restart: 'none' as const,
    validation: { state: 'valid' as const },
  };
  const out = {} as ConfigurationDiff;
  const keys: Array<keyof NodeRedConfigFormData> = [
    'uiPort', 'loggingConsoleLevel', 'editorPageTitle',
  ];
  for (const key of keys) {
    out[key] = { ...base, ...(overrides[key] ?? {}) } as FieldDiff;
  }
  return out;
}

describe('ReviewChangesPanel', () => {
  beforeEach(() => {
    // jsdom portal target.
    document.body.innerHTML = '';
  });
  afterEach(() => {
    cleanup();
  });

  it('renders nothing when closed', () => {
    render(
      <ReviewChangesPanel
        isOpen={false}
        fields={makeDiff()}
        pendingCount={0}
        target="settings.js"
        onApply={vi.fn()}
        onCancel={vi.fn()}
      />
    );
    expect(screen.queryByTestId('review-changes-panel')).toBeNull();
  });

  it('renders the empty state when there are no pending changes', () => {
    render(
      <ReviewChangesPanel
        isOpen
        fields={makeDiff()}
        pendingCount={0}
        target="settings.js"
        onApply={vi.fn()}
        onCancel={vi.fn()}
      />
    );
    expect(screen.getByTestId('review-changes-panel')).toBeTruthy();
    expect(screen.getByTestId('review-changes-panel-empty')).toBeTruthy();
  });

  it('groups pending fields by restart severity in hard > soft > none order', () => {
    const fields = makeDiff({
      uiPort: { pending: true, restart: 'hard', formValue: '1880', configuredValue: '1881' },
      loggingConsoleLevel: { pending: true, restart: 'soft', formValue: 'info', configuredValue: 'error' },
      editorPageTitle: { pending: true, restart: 'none', formValue: 'New', configuredValue: 'Old' },
    });

    render(
      <ReviewChangesPanel
        isOpen
        fields={fields}
        pendingCount={3}
        target="settings.js"
        onApply={vi.fn()}
        onCancel={vi.fn()}
      />
    );

    const hard = screen.getByTestId('review-changes-panel-group-hard');
    const soft = screen.getByTestId('review-changes-panel-group-soft');
    const none = screen.getByTestId('review-changes-panel-group-none');
    expect(hard).toBeTruthy();
    expect(soft).toBeTruthy();
    expect(none).toBeTruthy();
    // Order: hard must come before soft, soft before none.
    const all = document.body.querySelectorAll('[data-testid^="review-changes-panel-group-"]');
    const ids = Array.from(all).map((el) => el.getAttribute('data-testid'));
    expect(ids).toEqual([
      'review-changes-panel-group-hard',
      'review-changes-panel-group-soft',
      'review-changes-panel-group-none',
    ]);
  });

  it('invokes onApply when the Apply button is clicked', () => {
    const onApply = vi.fn();
    const fields = makeDiff({
      uiPort: { pending: true, restart: 'hard', formValue: '1880' },
    });
    render(
      <ReviewChangesPanel
        isOpen
        fields={fields}
        pendingCount={1}
        target="settings.js"
        onApply={onApply}
        onCancel={vi.fn()}
      />
    );
    fireEvent.click(screen.getByTestId('review-changes-panel-apply'));
    expect(onApply).toHaveBeenCalledOnce();
  });

  it('invokes onCancel when Escape is pressed', () => {
    const onCancel = vi.fn();
    const fields = makeDiff({
      uiPort: { pending: true, restart: 'hard', formValue: '1880' },
    });
    render(
      <ReviewChangesPanel
        isOpen
        fields={fields}
        pendingCount={1}
        target="settings.js"
        onApply={vi.fn()}
        onCancel={onCancel}
      />
    );
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(onCancel).toHaveBeenCalledOnce();
  });

  it('does not invoke onCancel when pending and Escape is disabled', () => {
    const onCancel = vi.fn();
    const fields = makeDiff({
      uiPort: { pending: true, restart: 'hard', formValue: '1880' },
    });
    render(
      <ReviewChangesPanel
        isOpen
        fields={fields}
        pendingCount={1}
        target="settings.js"
        isPending
        onApply={vi.fn()}
        onCancel={onCancel}
      />
    );
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(onCancel).not.toHaveBeenCalled();
  });
});

describe('ReviewChangesPanel in the modal layer stack (#1177)', () => {
  afterEach(() => cleanup());

  const fields = makeDiff({ uiPort: { pending: true, restart: 'hard', formValue: '1880' } });

  it('registers above the command palette so Ctrl+K cannot open it underneath', () => {
    const { unmount } = render(
      <ReviewChangesPanel isOpen fields={fields} pendingCount={1} target="settings.js" onApply={vi.fn()} onCancel={vi.fn()} />
    );
    expect(hasOpenModalLayerAbove(MODAL_LAYER_Z_INDEX.palette)).toBe(true);
    unmount();
    expect(hasOpenModalLayerAbove(MODAL_LAYER_Z_INDEX.palette)).toBe(false);
  });

  it('closes only itself on Escape when opened over another modal', () => {
    const onDialogClose = vi.fn();
    const onCancel = vi.fn();
    render(
      <>
        <Dialog open onClose={onDialogClose} title="Below">
          <p>below</p>
        </Dialog>
        <ReviewChangesPanel isOpen fields={fields} pendingCount={1} target="settings.js" onApply={vi.fn()} onCancel={onCancel} />
      </>
    );
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(onCancel).toHaveBeenCalledOnce();
    expect(onDialogClose).not.toHaveBeenCalled();
  });
});

describe('ReviewChangesPanel secret fields', () => {
  afterEach(() => cleanup());

  it('prints stored and typed secrets as the redaction marker and an empty one as —', () => {
    const fields = makeDiff();
    const secret = (configuredValue: string, formValue: string) =>
      ({ ...fields.uiPort, configuredValue, effectiveValue: configuredValue, formValue, pending: true, restart: 'hard' }) as FieldDiff;
    fields.credentialSecret = secret('stored-credential-secret', 'typed-credential-secret');
    fields.httpsPassphrase = secret('', 'typed-key-passphrase');
    render(
      <ReviewChangesPanel isOpen fields={fields} pendingCount={2} target="settings.js" onApply={vi.fn()} onCancel={vi.fn()} />
    );

    const text = (id: string) =>
      within(screen.getByTestId(`review-changes-panel-row-${id}`))
        .getAllByText(/^(—|\[redacted\])$/)
        .map((el) => el.textContent);
    expect(text('credentialSecret')).toEqual(['[redacted]', '[redacted]']);
    expect(text('httpsPassphrase')).toEqual(['—', '[redacted]']);
    for (const plain of ['stored-credential-secret', 'typed-credential-secret', 'typed-key-passphrase']) {
      expect(document.body.textContent).not.toContain(plain);
    }
  });
});

describe('ReviewChangesPanel with entries (Security, P1 #1)', () => {
  afterEach(() => {
    cleanup();
  });

  it('lists the given rows as printed and reads the notice with Apply', () => {
    render(
      <ReviewChangesPanel
        isOpen
        entries={[
          { id: 'httpNodeAuth.pass', settingsKey: 'httpNodeAuth.pass', label: 'Password', restart: 'hard', configuredValue: '[redacted]', formValue: '[redacted]' },
        ]}
        notice="Editor login turns on"
        pendingCount={1}
        target="settings.js"
        onApply={vi.fn()}
        onCancel={vi.fn()}
      />
    );
    const row = screen.getByTestId('review-changes-panel-row-httpNodeAuth.pass');
    expect(row.textContent).toContain('Password');
    expect(row.textContent).toContain('[redacted]');
    expect(screen.getByTestId('review-changes-panel-group-hard')).toBeTruthy();
    expect(screen.getByTestId('review-changes-panel-notice').textContent).toBe('Editor login turns on');
    const describedBy = screen.getByTestId('review-changes-panel-apply').getAttribute('aria-describedby') ?? '';
    expect(describedBy.split(' ')).toContain(screen.getByTestId('review-changes-panel-notice').id);
  });
});
