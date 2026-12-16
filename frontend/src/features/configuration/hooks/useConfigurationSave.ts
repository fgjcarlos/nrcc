/**
 * useConfigurationSave slice F W2.
 *
 * Save gate. Wraps the existing `useConfigurationActions` mutation and
 * blocks the network call when the per-field diff says the form is
 * not saveable (no pending changes, validation errors, or backend in
 * read-only mode).
 *
 * Replaces the aggregate `validateAuthFields` from
 * `useConfigurationActions` — the per-field validator in
 * `validateConfigurationField` is now the source of truth.
 *
 * The hook returns a structured `SaveOutcome` so the caller can show
 * a targeted error (no pending changes / validation errors / backend
 * failure) without the toast noise the old aggregate helper caused.
 *
 * `expectedRevision` is the settings.js fingerprint the
 * operator read before composing the edit. It travels with the save so
 * the backend rejects a stale edit with 409 SETTINGS_REVISION_CONFLICT
 * instead of overwriting newer state. Without it the backend falls back
 * to the historical "no expectation" behaviour.
 */

import { useMemo } from 'react';
import type { NodeRedConfigFormData } from '@/shared/types';
import { formDataToConfigPayload } from '../lib/configTransformers';
import { useConfigurationActions } from './useConfigurationActions';
import type { ConfigurationDiffSummary } from './useConfigurationDiff';

export type SaveOutcome =
  | { ok: true }
  | { ok: false; reason: 'no-pending-changes' }
  | { ok: false; reason: 'validation-errors'; errors: Record<string, string> }
  | { ok: false; reason: 'read-only' }
  | { ok: false; reason: 'mutation-failed'; error: unknown };

interface UseConfigurationSaveInput {
  formData: NodeRedConfigFormData;
  diff: ConfigurationDiffSummary;
  /** settings.js revision the operator read. */
  expectedRevision?: string;
}

export function useConfigurationSave({ formData, diff, expectedRevision }: UseConfigurationSaveInput) {
  const { saveConfigMutation } = useConfigurationActions();

  // Stabilise the gate so a re-render with the same inputs does not
  // produce a new function reference and re-trigger the Save button
  // effect chain.
  return useMemo(() => {
    return {
      async save(): Promise<SaveOutcome> {
        // canSave is the composite gate (pendingCount>0, no validation
        // errors, editable). When it is false, identify the most
        // specific reason so the caller can show a targeted message.
        if (!diff.canSave) {
          if (diff.pendingCount === 0) {
            return { ok: false, reason: 'no-pending-changes' };
          }
          const errorKeys = Object.keys(diff.validationErrors);
          if (errorKeys.length > 0) {
            return { ok: false, reason: 'validation-errors', errors: diff.validationErrors };
          }
          // canSave was false but neither pendingCount nor errors
          // explains it → backend is read-only.
          return { ok: false, reason: 'read-only' };
        }

        const changed = new Set(
          (Object.keys(diff.fields) as Array<keyof NodeRedConfigFormData>).filter((key) => diff.fields[key].pending),
        );
        const payload = formDataToConfigPayload(formData, changed);
        try {
          await saveConfigMutation.mutateAsync({ config: payload, expectedRevision });
          return { ok: true };
        } catch (error) {
          return { ok: false, reason: 'mutation-failed', error };
        }
      },
      isPending: saveConfigMutation.isPending,
    };
  }, [formData, diff, expectedRevision, saveConfigMutation]);
}
