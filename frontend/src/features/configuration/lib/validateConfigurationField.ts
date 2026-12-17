import { z } from 'zod';
import type { NodeRedConfigFormData } from '@/shared/types';
import type { FieldDiff, ValidationState } from '../hooks/useConfigurationDiff';

/**
 * Per-field validation helper.
 *
 * Promotes the auth-only `validateAuthFields` from
 * `useConfigurationActions` to a per-field callable so the six-column
 * row can show validation feedback while the operator types. The
 * pre-existing `validateAuthFields` wrapper still runs the aggregate on
 * Save; this module only adds the per-field primitive.
 */

interface ValidationResult {
  state: ValidationState;
  message?: string;
}

const portRange = z.number().int().min(1).max(65535);
const positiveInt = z.number().int().positive();
const requiredString = z.string().trim().min(1, 'Required');

const ipv4 = z.ipv4();
const ipv6 = z.ipv6();
const hostLabel = /^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$/;

/** Mirrors the backend rule: an IP address or an RFC 1123 host name. */
function isValidHost(host: string): boolean {
  if (ipv4.safeParse(host).success || ipv6.safeParse(host).success) return true;
  if (host.length > 253 || /^[0-9.]+$/.test(host)) return false;
  return host.split('.').every((label) => hostLabel.test(label));
}

/**
 * Per-field validators. Return `{ state: 'valid' }` for fields with no
 * specific rule.
 */
export function validateConfigurationField(
  key: keyof NodeRedConfigFormData,
  value: unknown,
  rawSettingsContent: string
): FieldDiff['validation'] {
  const result = validateOne(key, value);
  if (result.state === 'valid') return result;
  // Only fields the operator has touched are reported as invalid.
  // Untyped / untouched fields stay at `valid` so the row does not
  // light up red before any input.
  if (!isFieldTouched(key, value, rawSettingsContent)) {
    return { state: 'valid' };
  }
  return result;
}

function validateOne(key: keyof NodeRedConfigFormData, value: unknown): ValidationResult {
  switch (key) {
    case 'uiPort': {
      const parsed = portRange.safeParse(value);
      return parsed.success
        ? { state: 'valid' }
        : { state: 'invalid', message: 'Port must be 1–65535' };
    }
    case 'uiHost': {
      const v = typeof value === 'string' ? value.trim() : '';
      if (v.length === 0) return { state: 'invalid', message: 'Host is required' };
      return isValidHost(v) ? { state: 'valid' } : { state: 'invalid', message: 'Must be a valid host name or IP address' };
    }
    case 'httpAdminRoot':
    case 'httpNodeRoot': {
      const v = typeof value === 'string' ? value.trim() : '';
      if (!v.startsWith('/')) return { state: 'invalid', message: 'Must start with /' };
      return { state: 'valid' };
    }
    case 'flowFile': {
      const v = typeof value === 'string' ? value.trim() : '';
      return v.length === 0 ? { state: 'invalid', message: 'flowFile is required' } : { state: 'valid' };
    }
    case 'editorCodeFontSize': {
      const parsed = positiveInt.safeParse(value);
      return parsed.success
        ? { state: 'valid' }
        : { state: 'invalid', message: 'Font size must be a positive integer' };
    }
    case 'lang': {
      const parsed = requiredString.safeParse(value);
      return parsed.success
        ? { state: 'valid' }
        : { state: 'invalid', message: parsed.error.issues[0]?.message ?? 'Language is required' };
    }
    default:
      return { state: 'valid' };
  }
}

const corsOrigin = /^https?:\/\/[^/?#\s]+$/;

/**
 * Cross-field rule for httpNodeCors, mirroring validateHTTPNodeCors in
 * internal/service/config.go. Reported on the origins field.
 */
export function validateHttpNodeCorsOrigins(form: NodeRedConfigFormData): ValidationResult {
  if (!form.httpNodeCorsEnabled) return { state: 'valid' };
  const origins = (form.httpNodeCorsOrigins ?? '').split('\n').map((o) => o.trim()).filter(Boolean);
  if (origins.length === 0) return { state: 'invalid', message: 'At least one origin is required' };
  const bad = origins.find((o) => o !== '*' && !corsOrigin.test(o));
  if (bad) return { state: 'invalid', message: `Origin "${bad}" must be * or an http(s) URL without a path` };
  if (form.httpNodeCorsCredentials && origins.includes('*')) {
    return { state: 'invalid', message: 'Origin * cannot be combined with credentials' };
  }
  return { state: 'valid' };
}

/**
 * Cross-field rule for requireHttps, mirroring validateCandidate in
 * internal/service/config.go: the redirect needs a TLS listener.
 */
export function validateRequireHttps(form: NodeRedConfigFormData): ValidationResult {
  if (!form.requireHttps || (form.httpsKey?.trim() && form.httpsCert?.trim())) return { state: 'valid' };
  return { state: 'invalid', message: 'Needs a TLS key and certificate' };
}

/**
 * Heuristic: a field is "touched" if its value differs from the
 * raw-settings content (when present) or if it is currently invalid.
 * This prevents lighting up empty defaults as invalid before the
 * operator has interacted with the form.
 */
function isFieldTouched(
  _key: keyof NodeRedConfigFormData,
  value: unknown,
  rawSettingsContent: string
): boolean {
  if (!rawSettingsContent) {
    // Without raw settings as a baseline we cannot tell; default to
    // treating any present value as touched.
    return value !== undefined && value !== null && value !== '';
  }
  // Quick heuristic: if the value's string representation does not
  // appear anywhere in the raw settings, the operator has typed
  // something new. This is intentionally permissive — false positives
  // only show "invalid" for already-bad inputs.
  if (typeof value === 'string') {
    return !rawSettingsContent.includes(value);
  }
  if (typeof value === 'number') {
    return !rawSettingsContent.includes(String(value));
  }
  return false;
}