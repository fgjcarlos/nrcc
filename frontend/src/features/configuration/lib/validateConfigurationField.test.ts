import { describe, expect, it } from 'vitest';
import type { NodeRedConfigFormData } from '@/shared/types';
import { validateConfigurationField, validateRequireHttps } from './validateConfigurationField';
import { INITIAL_FORM_DATA } from './initialFormData';

const state = (key: Parameters<typeof validateConfigurationField>[0], value: unknown) =>
  validateConfigurationField(key, value, '').state;

describe('validateConfigurationField basic settings', () => {
  it.each(['0.0.0.0', '127.0.0.1', '::', '::1', 'localhost', 'node-red.local'])('accepts uiHost %s', (host) => {
    expect(state('uiHost', host)).toBe('valid');
  });

  it.each(['abc def', '999.1.1.1', 'host_name', '-bad.example', 'http://host'])('rejects uiHost %s', (host) => {
    expect(validateConfigurationField('uiHost', host, '')).toEqual({ state: 'invalid', message: 'Must be a valid host name or IP address' });
  });

  it.each(['httpAdminRoot', 'httpNodeRoot'] as const)('requires a leading slash for %s', (key) => {
    expect(state(key, '/admin')).toBe('valid');
    expect(validateConfigurationField(key, 'admin', '')).toEqual({ state: 'invalid', message: 'Must start with /' });
  });
});

describe('validateRequireHttps', () => {
  const form = (patch: Partial<NodeRedConfigFormData>) => ({ ...INITIAL_FORM_DATA, ...patch });
  const invalid = { state: 'invalid', message: 'Needs a TLS key and certificate' };

  it('rejects requireHttps without a TLS listener', () => {
    expect(validateRequireHttps(form({ requireHttps: true }))).toEqual(invalid);
    expect(validateRequireHttps(form({ requireHttps: true, httpsKey: '/data/tls/tls-private' }))).toEqual(invalid);
    expect(validateRequireHttps(form({ requireHttps: true, httpsCert: '/data/tls/tls-cert' }))).toEqual(invalid);
  });

  it('accepts requireHttps with a key and certificate', () => {
    expect(validateRequireHttps(form({ requireHttps: true, httpsKey: '/data/tls/tls-private', httpsCert: '/data/tls/tls-cert' }))).toEqual({ state: 'valid' });
  });

  it('accepts requireHttps off without TLS', () => {
    expect(validateRequireHttps(form({ requireHttps: false }))).toEqual({ state: 'valid' });
  });
});
