import type { EditorAccess } from '@/shared/types';

/**
 * Address of the Node-RED editor for this browser: the configured public URL,
 * or the hostname NRCC was opened with plus the published port and admin root.
 */
export function editorUrl(editor?: EditorAccess): string {
  if (editor?.url) return editor.url;
  const { https = false, port = 1880, path = '/' } = editor ?? {};
  return `${https ? 'https' : 'http'}://${window.location.hostname}:${port}${path}`;
}

export function openEditor(editor?: EditorAccess) {
  window.open(editorUrl(editor), '_blank', 'noopener,noreferrer');
}
