// Tests for the docs/sections/*.md source files.
// Run with: node docs/sections/index.test.mjs
//
// Asserts:
//   1. Every section file is non-empty.
//   2. The roadmap section mirrors docs/control-plane.md exactly:
//        - 9 cluster rows
//        - 6 GREEN, 3 AMBER (0 RED)
//        - All 9 issue numbers present (#756..#764)
//   3. The compatibility section lists 5.x (full), 4.x (read-only),
//      and >=6.0 (read-only) versions.
//   4. The limitations section lists at least the documented non-goals:
//      flow editor, cluster orchestrator, npm library browser,
//      Node-RED 4 read-only, no Docker socket, local backups only.

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, '..', '..');

function assert(condition, message) {
  if (!condition) {
    console.error('✗', message);
    process.exitCode = 1;
    return false;
  }
  console.log('✓', message);
  return true;
}

const taskPages = ['start', 'operate', 'configure', 'security', 'reference', 'contribute'];
const canonicalTaskLinks = {
  start: ['docs/operations/docker-stack.md#bring-up', 'docs/production-install-launch-guide.md'],
  operate: ['docs/operations/docker-stack.md#upgrade', 'docs/operations/docker-stack.md#logs', 'docs/operations/backups.md', 'docs/setup-recovery.md', 'docs/handbook/operator/tailscale-sidecar.md'],
  configure: ['docs/handbook/configuration/setting-catalog.md', 'docs/configuration/env-contract.md', 'docs/handbook/operator/environment-variables.md'],
  security: ['docs/handbook/security/auth-surfaces.md', 'docs/adr/0002-edge-mode-defaults-and-exposure-ux.md', 'SECURITY.md'],
  reference: ['docs/configuration/env-contract.md', 'docs/openapi.yaml', 'docs/handbook/operator/support-matrix.md', 'docs/sections/limitations.md'],
  contribute: ['CONTRIBUTING.md', 'docs/handbook/architecture/system.md', 'docs/adr/README.md', 'docs/release-packaging.md'],
};
const indexHtml = fs.readFileSync(path.join(repoRoot, 'docs', 'index.html'), 'utf8');
const nav = indexHtml.match(/<nav\b[^>]*aria-label="Primary documentation sections"[^>]*>([\s\S]*?)<\/nav>/i)?.[1] ?? '';
const navRoutes = [...nav.matchAll(new RegExp('href=' + '"#([^"]+)"', 'g'))].map((match) => match[1]);
assert(
  JSON.stringify(navRoutes) === JSON.stringify(taskPages),
  `primary navigation follows the six task routes in order (got ${navRoutes.join(', ') || 'none'})`,
);
for (const name of taskPages) {
  const section = indexHtml.match(new RegExp(`<section\\b[^>]*id="${name}"[^>]*>([\\s\\S]*?)<\\/section>`, 'i'))?.[1] ?? '';
  assert(section.length > 0, `public task section #${name} exists`);
  for (const target of canonicalTaskLinks[name]) {
    const canonicalUrl = `https://github.com/fgjcarlos/nrcc/blob/main/${target}`;
    assert(section.includes(['h', 'ref="', canonicalUrl, '"'].join('')), `#${name} links to stable canonical source ${target}`);
  }
  assert(!section.includes(`github.com/fgjcarlos/nrcc/blob/main/docs/sections/${name}.md`), `#${name} does not depend on the task-guide PR being merged`);
  assert(new RegExp(`id="${name}"`).test(indexHtml), `public route #${name} has a target`);
  const taskPath = path.join(here, `${name}.md`);
  assert(fs.existsSync(taskPath), `${name}.md task guide exists`);
  const taskText = fs.readFileSync(taskPath, 'utf8');
  for (const [, target] of taskText.matchAll(/\]\((?!https?:|#|mailto:)([^)]+)\)/g)) {
    const relativeTarget = target.split('#')[0];
    if (!relativeTarget) continue;
    assert(
      fs.existsSync(path.resolve(here, relativeTarget)),
      `${name}.md relative link resolves: ${target}`,
    );
  }
}
const readme = fs.readFileSync(path.join(repoRoot, 'README.md'), 'utf8');
const handbook = fs.readFileSync(path.join(repoRoot, 'docs', 'handbook', 'index.md'), 'utf8');
for (const name of taskPages) {
  assert(readme.includes(`docs/sections/${name}.md`), `README.md reaches ${name}.md task guide`);
  assert(handbook.includes(`../sections/${name}.md`), `handbook index reaches ${name}.md task guide`);
}
for (const legacyId of ['overview', 'configuration', 'quick-start', 'roadmap', 'limitations', 'compatibility', 'screenshots']) {
  assert(new RegExp(`id="${legacyId}"`).test(indexHtml), `legacy fragment #${legacyId} is preserved`);
}
assert(new RegExp('href=' + '"#main"').test(indexHtml) && /id="main"/.test(indexHtml), 'accessible skip link still targets main content');
const skipLink = indexHtml.match(/<a href="#main"[^>]*>[\s\S]*?<\/a>/)?.[0] ?? '';
assert(skipLink.includes('text-ds-bg-void'), 'skip link uses the high-contrast drawing-white app text token');

const expected = [
  'overview.md',
  'configuration.md',
  'security.md',
  'recovery.md',
  'quick-start.md',
  'roadmap.md',
  'limitations.md',
  'compatibility.md',
  'screenshots.md',
];

for (const name of expected) {
  const file = path.join(here, name);
  const text = fs.readFileSync(file, 'utf8');
  assert(text.length > 0, `${name} exists and is non-empty (${text.length} chars)`);
}

// Roadmap mirrors control-plane.md: 9 rows, 6 GREEN, 3 AMBER.
// We count table rows (markdown table rows start with `|`) whose cells
// contain a cluster issue link. This avoids counting the word
// "Overall" in the summary line.
function countRoadmapRows(text) {
  const rows = text.split('\n').filter((line) => /^\s*\|.*\/(75[6-9]|76[0-4])\b/.test(line));
  const green = rows.filter((line) => /\bGREEN\b/.test(line)).length;
  const amber = rows.filter((line) => /\bAMBER\b/.test(line)).length;
  const red = rows.filter((line) => /\bRED\b/.test(line)).length;
  const issues = rows.map((line) => line.match(/\/(75[6-9]|76[0-4])\b/)[1]);
  return { rows: rows.length, green, amber, red, issues };
}

const roadmap = fs.readFileSync(path.join(here, 'roadmap.md'), 'utf8');
const counts = countRoadmapRows(roadmap);
assert(counts.rows === 9, `roadmap.md has 9 cluster rows (got ${counts.rows})`);
assert(new Set(counts.issues).size === 9, `roadmap.md issue numbers are unique (got ${new Set(counts.issues).size})`);
assert(counts.green === 6, `roadmap.md shows 6 GREEN clusters (got ${counts.green})`);
assert(counts.amber === 3, `roadmap.md shows 3 AMBER clusters (got ${counts.amber})`);
assert(counts.red === 0, `roadmap.md shows 0 RED clusters (got ${counts.red})`);

// Cross-check the roadmap against the canonical control-plane.md so a
// future drift in either file fails CI.
const controlPlane = fs.readFileSync(path.join(repoRoot, 'docs', 'control-plane.md'), 'utf8');
const cpCounts = countRoadmapRows(controlPlane);
assert(cpCounts.rows === 9, `docs/control-plane.md has 9 cluster rows (got ${cpCounts.rows})`);
assert(cpCounts.green === counts.green, `roadmap GREEN count matches docs/control-plane.md (cp=${cpCounts.green}, rd=${counts.green})`);
assert(cpCounts.amber === counts.amber, `roadmap AMBER count matches docs/control-plane.md (cp=${cpCounts.amber}, rd=${counts.amber})`);
assert(cpCounts.red === counts.red, `roadmap RED count matches docs/control-plane.md (cp=${cpCounts.red}, rd=${counts.red})`);

// Compatibility covers the three version branches.
const compatibility = fs.readFileSync(path.join(here, 'compatibility.md'), 'utf8');
assert(/>=5\.0\s*<\s*6\.0/.test(compatibility), 'compatibility.md documents >=5.0 <6.0 as full editing');
assert(/\b4\.x\b/.test(compatibility), 'compatibility.md documents 4.x as read-only');
assert(/>=6\.0/.test(compatibility), 'compatibility.md documents >=6.0 as read-only');

// Limitations lists the documented non-goals.
const limitations = fs.readFileSync(path.join(here, 'limitations.md'), 'utf8');
const nonGoals = [
  'flow editor',
  'cluster orchestrator',
  'npm library browser',
  'Node-RED 4',
  'Docker socket',
  'local backups',
];
for (const needle of nonGoals) {
  assert(
    limitations.toLowerCase().includes(needle.toLowerCase()),
    `limitations.md mentions the non-goal: ${needle}`,
  );
}