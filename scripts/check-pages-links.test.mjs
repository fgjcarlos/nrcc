// Tests for the docs/**/*.md link scan in scripts/check-pages-links.mjs.
// Run with: node --test scripts/check-pages-links.test.mjs
//
// The checker is exercised through its CLI (`--docs-root <dir>`) against
// throwaway fixture trees, so these tests never touch docs/ and never
// need the network. They assert:
//
//   1. A missing relative .md target fails the run and is named in the
//      output, with the #fragment stripped from the checked path.
//   2. Relative .md links resolve against the linking file's directory,
//      not against the docs root.
//   3. A tree where every relative .md link resolves passes, while
//      absolute URLs, mailto:, anchors-only links, non-.md targets and
//      links inside fenced code blocks are skipped.

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { execFile } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, '..');
const checker = path.join(here, 'check-pages-links.mjs');

// The HTML pass expects docs/index.html and a docs/sections/ directory,
// so every fixture provides an empty pair alongside the Markdown files.
function fixture(files) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'pages-links-'));
  fs.mkdirSync(path.join(root, 'sections'), { recursive: true });
  fs.writeFileSync(
    path.join(root, 'index.html'),
    '<!doctype html><html><body></body></html>\n',
  );
  for (const [relative, content] of Object.entries(files)) {
    const target = path.join(root, relative);
    fs.mkdirSync(path.dirname(target), { recursive: true });
    fs.writeFileSync(target, content);
  }
  return root;
}

function runChecker(docsRoot) {
  return new Promise((resolve) => {
    execFile(
      process.execPath,
      [checker, '--docs-root', docsRoot],
      { cwd: repoRoot },
      (error, stdout, stderr) => {
        resolve({ code: error ? error.code : 0, stdout, stderr });
      },
    );
  });
}

test('fails when a relative .md link target is missing', async () => {
  const root = fixture({
    'handbook/index.md': [
      '# Handbook',
      '',
      '- [setup](../operations/setup-recovery.md)',
      '- [adr](../adr/0004-linux-only-build.md#decision)',
      '',
    ].join('\n'),
  });

  const { code, stderr } = await runChecker(root);

  assert.equal(code, 1, `expected exit 1, got ${code}\n${stderr}`);
  assert.match(
    stderr,
    /markdown link target missing: handbook\/index\.md -> \.\.\/operations\/setup-recovery\.md/,
  );
  // The fragment must be stripped before the file check, so the reported
  // target has no #decision suffix.
  assert.match(
    stderr,
    /markdown link target missing: handbook\/index\.md -> \.\.\/adr\/0004-linux-only-build\.md/,
  );
  assert.doesNotMatch(stderr, /0004-linux-only-build\.md#decision/);
});

test('resolves relative .md links against the linking file directory', async () => {
  // docs/guide.md exists, but nested/note.md links to `guide.md`, which
  // must resolve to nested/guide.md. Resolving against the docs root
  // instead would wrongly pass.
  const root = fixture({
    'guide.md': '# Guide\n',
    'nested/note.md': '# Note\n\nSee [guide](guide.md).\n',
  });

  const { code, stderr, stdout } = await runChecker(root);

  assert.equal(code, 1, `expected exit 1, got ${code}\n${stderr}`);
  assert.match(
    stderr,
    /markdown link target missing: nested\/note\.md -> guide\.md/,
  );
  assert.doesNotMatch(stdout, /link integrity: PASSED/);
});

test('passes when relative .md links resolve and non-relative targets are skipped', async () => {
  const root = fixture({
    'index.md': [
      '# Index',
      '',
      '- [section](sections/start.md)',
      '- [fragment](sections/start.md#install)',
      '- [titled](sections/start.md "Start here")',
      '- [external](https://github.com/fgjcarlos/nrcc/blob/main/docs/control-plane.md)',
      '- [mail](mailto:dev@example.com)',
      '- [anchor](#install)',
      '- [asset](assets/diagram.png)',
      '',
      '```markdown',
      '- [example](broken.md)',
      '```',
      '',
    ].join('\n'),
    'sections/start.md': '# Start\n\n## Install\n',
  });

  const { code, stderr, stdout } = await runChecker(root);

  assert.equal(code, 0, `expected exit 0, got ${code}\n${stderr}`);
  assert.match(stdout, /markdown-relative=3/);
  assert.match(stdout, /link integrity: PASSED/);
  assert.doesNotMatch(stderr, /broken\.md/);
});
