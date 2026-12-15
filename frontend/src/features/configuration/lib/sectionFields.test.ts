import { describe, expect, it } from 'vitest';
import { pendingCountsByTab, TAB_FIELDS } from './sectionFields';

describe('pendingCountsByTab', () => {
  it('counts only pending fields, under the tab that renders them', () => {
    const fields = {
      uiPort: { pending: true },
      uiHost: { pending: true },
      uiPort2: { pending: false },
      httpsCert: { pending: true },
      editorColorAccent: { pending: true },
      loggingConsoleLevel: { pending: false },
      flowFile: { pending: true },
    };
    expect(pendingCountsByTab(fields)).toEqual({ basic: 2, tls: 1, editor: 1 });
  });

  it('assigns each field to a single tab', () => {
    const all = Object.values(TAB_FIELDS).flat();
    expect(new Set(all).size).toBe(all.length);
  });
});
