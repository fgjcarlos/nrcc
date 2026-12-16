import { describe, expect, it } from 'vitest';
import { releaseNoteLines } from './releaseNotes';

describe('releaseNoteLines', () => {
  it('keeps headings, bullets and link text, drops markup', () => {
    const body = [
      '<!-- Release notes generated -->',
      "## What's Changed",
      '* **fix**: handle `null` by @dev in [#12](https://github.com/x/y/pull/12)',
      '- Second item',
      '1. Numbered',
      '',
      '---',
      '![logo](https://x/logo.png)',
      'Full <b>changelog</b>',
    ].join('\n');
    expect(releaseNoteLines(body)).toEqual([
      { kind: 'heading', text: "What's Changed" },
      { kind: 'bullet', text: 'fix: handle null by @dev in #12' },
      { kind: 'bullet', text: 'Second item' },
      { kind: 'bullet', text: 'Numbered' },
      { kind: 'text', text: 'Full changelog' },
    ]);
  });
});
