import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { ArrowUpCircle, ChevronDown, ChevronRight, ExternalLink } from 'lucide-react';
import { useAuth } from '@/features/auth/hooks/useAuth';
import { libraryService } from '@/features/libraries/services';
import type { LibraryUpdate, ReleaseNote } from '@/features/libraries/types';
import { queryKeys } from '@/shared/lib/queryKeys';
import { Button } from '@/shared/components/ui';
import { useT } from '@/i18n';
import { releaseNoteLines } from '../lib/releaseNotes';

/** Registry answers are cached server-side for hours; no need to refetch often. */
const UPDATES_STALE_MS = 10 * 60_000;

function NoteBody({ body }: { body: string }) {
  return (
    <div className="space-y-1 text-xs text-ds-text-secondary">
      {releaseNoteLines(body).map((line, i) =>
        line.kind === 'heading' ? (
          <p key={i} className="pt-1 font-semibold text-ds-text-primary">{line.text}</p>
        ) : line.kind === 'bullet' ? (
          <p key={i} className="flex gap-2 pl-1">
            <span aria-hidden="true">•</span>
            <span className="min-w-0 break-words">{line.text}</span>
          </p>
        ) : (
          <p key={i} className="break-words">{line.text}</p>
        ),
      )}
    </div>
  );
}

function Note({ note }: { note: ReleaseNote }) {
  const { t, i18n } = useT();
  const date = note.publishedAt
    ? new Date(note.publishedAt).toLocaleDateString(i18n.language, { dateStyle: 'medium' })
    : null;
  return (
    <li className="space-y-1.5 py-3">
      <div className="flex flex-wrap items-baseline gap-x-2">
        <a
          href={note.url}
          target="_blank"
          rel="noopener noreferrer"
          className="font-mono text-xs font-semibold text-ds-accent-primary hover:underline"
        >
          {note.version}
        </a>
        {note.title && note.title !== note.version && note.title !== `v${note.version}` && (
          <span className="text-xs font-medium text-ds-text-primary">{note.title}</span>
        )}
        {date && <span className="text-xs text-ds-text-muted">{date}</span>}
      </div>
      {note.body ? <NoteBody body={note.body} /> : <p className="text-xs text-ds-text-muted">{t('libraries:updates.noBody')}</p>}
      {note.truncated && (
        <a href={note.url} target="_blank" rel="noopener noreferrer" className="text-xs text-ds-accent-primary hover:underline">
          {t('libraries:updates.readMore')}
        </a>
      )}
    </li>
  );
}

function WhatsNew({ name }: { name: string }) {
  const { t } = useT();
  const { data, isLoading, isError } = useQuery({
    queryKey: queryKeys.libraries.changelog(name),
    queryFn: () => libraryService.getChangelog(name),
    staleTime: UPDATES_STALE_MS,
  });
  if (isLoading) return <p className="py-2 text-xs text-ds-text-muted">{t('libraries:updates.loadingNotes')}</p>;
  if (isError || !data) return <p className="py-2 text-xs text-ds-text-muted">{t('libraries:updates.notesFailed')}</p>;
  return (
    <div data-testid="library-release-notes" className="space-y-1">
      {data.notes.length > 0 ? (
        <ul className="divide-y divide-ds-border-subtle">
          {data.notes.map((note) => <Note key={note.version} note={note} />)}
        </ul>
      ) : (
        <p className="py-2 text-xs text-ds-text-secondary">{t('libraries:updates.noNotes')}</p>
      )}
      <a
        href={data.changelogUrl}
        target="_blank"
        rel="noopener noreferrer"
        className="inline-flex items-center gap-1 text-xs text-ds-accent-primary hover:underline"
      >
        {t('libraries:updates.fullChangelog')}
        <ExternalLink className="h-3 w-3" aria-hidden="true" />
      </a>
    </div>
  );
}

function UpdateRow({ update, canUpdate, updating, onUpdate, busy }: {
  update: LibraryUpdate;
  canUpdate: boolean;
  updating: boolean;
  busy: boolean;
  onUpdate: (name: string) => void;
}) {
  const { t } = useT();
  const [open, setOpen] = useState(false);
  const panelId = `release-notes-${update.name.replace(/[^a-z0-9-]/gi, '-')}`;
  return (
    <li data-testid="library-update" className="py-3">
      <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between sm:gap-6">
        <div className="min-w-0 space-y-0.5">
          <p className="break-all font-mono text-sm font-semibold text-ds-text-primary">{update.name}</p>
          <p className="font-mono text-xs tabular-nums text-ds-text-secondary">
            {t('libraries:updates.versions', { installed: update.installed, latest: update.latest })}
          </p>
        </div>
        <div className="flex shrink-0 flex-wrap gap-2">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            aria-expanded={open}
            aria-controls={panelId}
            onClick={() => setOpen((v) => !v)}
            className="min-h-11 md:min-h-8"
          >
            {open ? <ChevronDown className="h-4 w-4" aria-hidden="true" /> : <ChevronRight className="h-4 w-4" aria-hidden="true" />}
            {t('libraries:updates.whatsNew')}
          </Button>
          {canUpdate && (
            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={() => onUpdate(update.name)}
              disabled={busy}
              aria-label={t('libraries:updates.updatePackage', { name: update.name, version: update.latest })}
              className="min-h-11 md:min-h-8"
            >
              <ArrowUpCircle className="h-4 w-4" aria-hidden="true" />
              {updating ? t('libraries:updates.updating') : t('libraries:updates.update', { version: update.latest })}
            </Button>
          )}
        </div>
      </div>
      {open && (
        <div id={panelId} className="mt-2 rounded-field border border-ds-border-subtle bg-ds-bg-base px-3 py-1">
          <WhatsNew name={update.name} />
        </div>
      )}
    </li>
  );
}

/**
 * Packages with a newer release on npm, with their release notes and an
 * Update button for admins. Hidden while loading and when every package is
 * current, so the page stays quiet when there is nothing to do.
 */
export function LibraryUpdatesSection() {
  const { t } = useT();
  const { user } = useAuth();
  const isAdmin = user?.role === 'admin';
  const queryClient = useQueryClient();
  const { data = [], isError } = useQuery({
    queryKey: queryKeys.libraries.updates,
    queryFn: libraryService.getUpdates,
    staleTime: UPDATES_STALE_MS,
  });
  const update = useMutation({
    mutationFn: libraryService.updateLibrary,
    onSuccess: (result) => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.libraries.root });
      if (result.warning) toast.warning(t('libraries:updates.updatedWithWarning', { name: result.name, version: result.version }));
      else toast.success(t('libraries:updates.updated', { name: result.name, version: result.version }));
    },
    onError: (error: unknown) => {
      const err = error as { response?: { data?: { error?: { message?: string } } } };
      toast.error(err.response?.data?.error?.message || t('libraries:updates.updateFailed'));
    },
  });

  const available = data.filter((u) => u.updateAvailable);
  if (isError || available.length === 0) return null;

  return (
    <section aria-labelledby="libraries-updates-title" data-testid="library-updates" className="space-y-2 py-4">
      <div className="space-y-1">
        <h2 id="libraries-updates-title" className="text-sm font-semibold text-ds-text-primary">
          {t('libraries:updates.title', { count: available.length })}
        </h2>
        <p className="text-xs text-ds-text-secondary">{t('libraries:updates.hint')}</p>
      </div>
      <ul className="divide-y divide-ds-border-subtle border-y border-ds-border-subtle">
        {available.map((u) => (
          <UpdateRow
            key={u.name}
            update={u}
            canUpdate={isAdmin}
            busy={update.isPending}
            updating={update.isPending && update.variables === u.name}
            onUpdate={(name) => update.mutate(name)}
          />
        ))}
      </ul>
    </section>
  );
}
