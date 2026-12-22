import { useMutation, useQueryClient } from '@tanstack/react-query';
import { notify } from '@/shared/lib/notify';
import { useT } from '@/i18n';
import { configService, settingsService } from '../services';
import { queryKeys } from '@/shared/lib/queryKeys';
export function useConfigurationActions() {
  const queryClient = useQueryClient();
  const { t } = useT();

  /**
   * Save config mutation.
   *
   * The payload carries the settings.js revision the
   * operator read before composing the edit. The backend rejects a stale
   * revision with 409 SETTINGS_REVISION_CONFLICT instead of overwriting
   * the newer state.
   */
  const saveConfigMutation = useMutation({
    mutationFn: (input: { config: unknown; expectedRevision?: string }) =>
      configService.updateConfig(
        input.config as Record<string, unknown>,
        input.expectedRevision,
      ),
    // No toast: the change circuit's contacts and its polite live region
    // carry the outcome of the gated apply (T9 THESIS).
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.config.root });
      // The save rewrites settings.js, so the raw-settings
      // document (and with it the revision fingerprint the next save
      // sends) must be refreshed. Without this the operator would send
      // the pre-save revision and the next save would be rejected as
      // stale.
      queryClient.invalidateQueries({ queryKey: queryKeys.config.rawSettings });
    },
  });

  // Save raw settings mutation.
  //
  // The mutation carries the revision of the document the
  // operator opened, so a stale editor session cannot overwrite newer
  // settings.js.
  const saveRawSettingsMutation = useMutation({
    mutationFn: (input: { content: string; expectedRevision?: string }) =>
      settingsService.saveRaw(input.content, input.expectedRevision),
    // Callers report the outcome: the raw editor below with a toast, a
    // preset with its own message, and both show a failure inline.
    onSuccess: async () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.bootstrap.status });
      // A raw save rewrites settings.js, and the backend
      // reconciles the structured configuration with the applied source.
      // The structured configuration query must be refreshed too, or the
      // operator keeps seeing the pre-save configuration.
      queryClient.invalidateQueries({ queryKey: queryKeys.config.root });
      // The save stays pending until the new revision is loaded: the next
      // save would otherwise send the old one and be rejected with a 409.
      await queryClient.invalidateQueries({ queryKey: queryKeys.config.rawSettings });
    },
  });

  /**
   * Handle raw settings save
   *
   * `expectedRevision` is the revision of the document the
   * operator opened. The backend rejects a stale write with 409
   * SETTINGS_REVISION_CONFLICT instead of overwriting newer source.
   */
  const handleSaveRawSettings = (content: string, expectedRevision?: string, onSaved?: () => void) => {
    saveRawSettingsMutation.mutate(
      { content, expectedRevision },
      {
        onSuccess: () => {
          notify.success(t('configuration:rawSaved'));
          onSaved?.();
        },
      },
    );
  };

  return {
    // Mutations
    saveConfigMutation,
    saveRawSettingsMutation,

    // Handlers
    handleSaveRawSettings,
  };
}
