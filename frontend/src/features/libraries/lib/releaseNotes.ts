export interface NoteLine {
  kind: 'heading' | 'bullet' | 'text';
  text: string;
}

/**
 * Turns a release body (Markdown source) into plain lines for display:
 * headings and bullets are recognised, links keep their text, images, HTML
 * comments and tags are dropped. Never produces HTML.
 */
export function releaseNoteLines(body: string): NoteLine[] {
  const clean = body
    .replace(/<!--[\s\S]*?-->/g, '')
    .replace(/!\[[^\]]*\]\([^)]*\)/g, '')
    .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
    .replace(/<[^>]+>/g, '')
    .replace(/(\*\*|__|`)/g, '');
  const lines: NoteLine[] = [];
  for (const raw of clean.split('\n')) {
    const line = raw.trim();
    if (!line || /^[-*_]{3,}$/.test(line)) continue;
    const heading = /^#{1,6}\s+(.*)$/.exec(line);
    if (heading) {
      lines.push({ kind: 'heading', text: heading[1] });
      continue;
    }
    const bullet = /^(?:[-*+]|\d+[.)])\s+(.*)$/.exec(line);
    if (bullet) {
      lines.push({ kind: 'bullet', text: bullet[1] });
      continue;
    }
    lines.push({ kind: 'text', text: line });
  }
  return lines;
}
