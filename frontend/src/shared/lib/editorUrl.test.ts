import { describe, expect, it } from 'vitest';
import { editorUrl } from './editorUrl';

const editor = { port: 3480, listenPort: 1880, portManaged: true, https: true, path: '/admin' };

describe('editorUrl', () => {
  it('uses the hostname NRCC was opened with, the published port and the admin root', () => {
    expect(editorUrl(editor)).toBe(`https://${window.location.hostname}:3480/admin`);
  });

  it('prefers the configured public URL', () => {
    expect(editorUrl({ ...editor, url: 'https://nr.example.com/' })).toBe('https://nr.example.com/');
  });

  it('falls back to the Node-RED defaults before the status is known', () => {
    expect(editorUrl()).toBe(`http://${window.location.hostname}:1880/`);
  });
});
