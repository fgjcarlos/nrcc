import { describe, expect, it } from 'vitest';
import { validateConfigurationField } from './validateConfigurationField';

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
