import { describe, expect, it } from 'vitest';
import { NODERED_THEMES } from './noderedThemes';

describe('NODERED_THEMES (issue #1078)', () => {
  it('lists the 36 names of theme-collection 5.0.1, unique and [a-z0-9-] only', () => {
    expect(NODERED_THEMES).toHaveLength(36);
    expect(new Set(NODERED_THEMES).size).toBe(36);
    for (const name of NODERED_THEMES) expect(name).toMatch(/^[a-z0-9-]+$/);
    expect(NODERED_THEMES).toContain('dracula');
    expect(NODERED_THEMES).toContain('zendesk-garden');
    expect(NODERED_THEMES).not.toContain('nord');
  });
});
