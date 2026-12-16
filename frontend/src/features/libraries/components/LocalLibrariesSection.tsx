import { useState } from 'react';
import { Plus, Trash2, Upload } from 'lucide-react';
import { useAuth } from '@/features/auth/hooks/useAuth';
import { useLocalLibraries } from '@/features/libraries/hooks/useLocalLibraries';
import type { LocalLibraryUploadKind } from '@/features/libraries/types';
import { ConfirmationDialog, StateContainer } from '@/shared/components';
import { EmptyState, ErrorState, Skeleton } from '@/shared/components/feedback';
import { Button, Input, Sheet, SheetBody, SheetCancel, SheetFooter, Table } from '@/shared/components/ui';
import { notify } from '@/shared/lib/notify';
import { useT } from '@/i18n';

function errorMessage(error: unknown, fallback: string): string {
  const response = error as { response?: { data?: { error?: { message?: string } } } } | null;
  return response?.response?.data?.error?.message || fallback;
}

function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  return `${(bytes / 1024).toFixed(1)} KB`;
}

export function LocalLibrariesSection() {
  const { user } = useAuth();
  const isAdmin = user?.role === 'admin';
  const { t } = useT();
  const { libraries, upload, remove } = useLocalLibraries(isAdmin);
  const [alias, setAlias] = useState('');
  const [entryPoint, setEntryPoint] = useState('');
  const [exposePackage, setExposePackage] = useState<boolean | undefined>();
  const [kind, setKind] = useState<LocalLibraryUploadKind>('single');
  const [files, setFiles] = useState<File[]>([]);
  const [pendingRemove, setPendingRemove] = useState<string | null>(null);
  // null: closed; '': a new library; an alias: replacing that library.
  const [sheetFor, setSheetFor] = useState<string | null>(null);

  if (!isAdmin) return null;

  const openSheet = (target: string) => {
    setAlias(target);
    setEntryPoint('');
    setExposePackage(undefined);
    setKind('single');
    setFiles([]);
    upload.reset();
    setSheetFor(target);
  };
  const closeSheet = () => setSheetFor(null);
  const dirty = sheetFor !== null && (alias !== sheetFor || entryPoint !== '' || files.length > 0);

  const existing = libraries.data?.some((library) => library.alias === alias.trim()) ?? false;
  const shouldExposePackage = exposePackage ?? Boolean(libraries.data?.find((library) => library.alias === alias.trim())?.packageName);
  const chooseFiles = (selectedKind: LocalLibraryUploadKind, selected: FileList | null) => {
    setKind(selectedKind);
    setFiles(Array.from(selected ?? []));
    upload.reset();
  };
  const submit = () => {
    if (!alias.trim() || files.length === 0) return;
    upload.mutate({ alias: alias.trim(), kind, files, ...(entryPoint.trim() ? { entryPoint: entryPoint.trim() } : {}), ...(kind !== 'single' && shouldExposePackage ? { exposePackage: true } : {}) }, {
      onSuccess: (result) => {
        closeSheet();
        const registered = t('libraries:localRegistered', { alias: result.alias });
        notify.success(result.packageName ? `${registered} ${t('libraries:localModulesPackageResult', { name: result.packageName })}` : registered);
      },
    });
  };

  return (
    <section aria-labelledby="local-libraries-title" className="space-y-3 py-4">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div className="min-w-0 space-y-1">
          <h2 id="local-libraries-title" className="text-sm font-semibold text-ds-text-primary">{t('libraries:localTitle')}</h2>
          <p className="text-xs text-ds-text-secondary">{t('libraries:localDescription')}</p>
        </div>
        <Button type="button" variant="secondary" onClick={() => openSheet('')} className="min-h-11 shrink-0 md:min-h-9">
          <Plus className="h-4 w-4" aria-hidden="true" />{t('libraries:localAdd')}
        </Button>
      </div>

      <StateContainer
        isLoading={libraries.isLoading}
        isError={libraries.isError}
        isEmpty={(libraries.data?.length ?? 0) === 0}
        loadingSlot={<Skeleton rows={2} className="h-10" />}
        errorSlot={<ErrorState title={t('libraries:localLoadFailed')} description={t('libraries:localLoadHint')} onRetry={() => void libraries.refetch()} />}
        emptySlot={<EmptyState title={t('libraries:localEmpty')} description={t('libraries:localEmptyHint')} />}
      >
        <Table stacked caption={t('libraries:localTitle')}>
          <thead><tr><th>{t('libraries:localAlias')}</th><th>{t('libraries:localEntryPoint')}</th><th>{t('libraries:localModulesPackage')}</th><th>{t('libraries:localSize')}</th><th>{t('libraries:localUpdated')}</th><th className="text-right">{t('libraries:colActions')}</th></tr></thead>
          <tbody>{libraries.data?.map((library) => (
            <tr key={library.alias}>
              <td data-label={t('libraries:localAlias')}><code className="font-mono text-sm">{library.alias}</code></td>
              <td data-label={t('libraries:localEntryPoint')}><code className="break-all font-mono text-xs">{library.entryPoint}</code></td>
              <td data-label={t('libraries:localModulesPackage')}><code className="break-all font-mono text-xs">{library.packageName ?? '—'}</code></td>
              <td data-label={t('libraries:localSize')} className="tabular-nums">{formatSize(library.size)}</td>
              <td data-label={t('libraries:localUpdated')} className="tabular-nums">{new Date(library.updatedAt).toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' })}</td>
              <td data-label={t('libraries:colActions')} className="sm:text-right">
                <Button type="button" variant="ghost" size="sm" disabled={upload.isPending} onClick={() => openSheet(library.alias)} aria-label={t('libraries:localReplaceOne', { alias: library.alias })} className="min-h-11 md:min-h-8">
                  <Upload className="h-4 w-4" aria-hidden="true" />{t('libraries:localReplaceAction')}
                </Button>
                <Button type="button" variant="ghost" size="sm" disabled={remove.isPending} onClick={() => setPendingRemove(library.alias)} aria-label={t('libraries:localRemove', { alias: library.alias })} className="min-h-11 md:min-h-8">
                  <Trash2 className="h-4 w-4" aria-hidden="true" />{t('libraries:localRemoveAction')}
                </Button>
              </td>
            </tr>
          ))}</tbody>
        </Table>
      </StateContainer>

      <Sheet
        open={sheetFor !== null}
        onClose={closeSheet}
        title={sheetFor ? t('libraries:localReplaceTitle', { alias: sheetFor }) : t('libraries:localAddTitle')}
        description={t('libraries:localSheetDescription')}
        dirty={dirty}
        dismissible={!upload.isPending}
      >
        <form className="flex min-h-0 flex-1 flex-col" onSubmit={(event) => { event.preventDefault(); submit(); }}>
          <SheetBody>
            <div className="grid gap-3">
              <Input label={t('libraries:localAlias')} value={alias} onChange={(event) => {
                const value = event.target.value;
                setAlias(value);
                setExposePackage(undefined);
              }} required autoComplete="off" />
              <Input label={t('libraries:localEntryPointOptional')} value={entryPoint} onChange={(event) => setEntryPoint(event.target.value)} autoComplete="off" />
            </div>
            <div className="grid gap-3">
              <Input type="file" accept=".js,.cjs,.mjs" label={t('libraries:localSingleFile')} onChange={(event) => chooseFiles('single', event.target.files)} />
              <Input type="file" accept=".zip,application/zip" label={t('libraries:localZipFile')} onChange={(event) => chooseFiles('zip', event.target.files)} />
              <Input type="file" multiple label={t('libraries:localDirectory')} onChange={(event) => chooseFiles('directory', event.target.files)} {...({ webkitdirectory: '', directory: '' } as React.InputHTMLAttributes<HTMLInputElement> & { webkitdirectory: string; directory: string })} />
            </div>
            {kind !== 'single' && <div className="space-y-1">
              <label className="flex min-h-11 cursor-pointer items-center gap-2 text-sm text-ds-text-secondary md:min-h-6">
                <input type="checkbox" checked={shouldExposePackage} onChange={(event) => setExposePackage(event.target.checked)} />
                {t('libraries:localExposePackage')}
              </label>
              <p className="text-xs text-ds-text-secondary">{t('libraries:localExposePackageHint')}</p>
            </div>}
            <p className="text-xs text-ds-text-secondary">{t('libraries:localSelection', { count: files.length })}</p>
            {upload.isError && <p role="alert" className="text-sm text-ds-on-tint-error">{errorMessage(upload.error, t('libraries:localUploadFailed'))}</p>}
          </SheetBody>
          <SheetFooter>
            <SheetCancel disabled={upload.isPending}>{t('common:cancel')}</SheetCancel>
            <Button type="submit" disabled={upload.isPending || !alias.trim() || files.length === 0} className="min-h-11 md:min-h-9">
              {upload.isPending ? t('libraries:localUploading') : existing ? t('libraries:localReplace') : t('libraries:localRegister')}
            </Button>
          </SheetFooter>
        </form>
      </Sheet>

      <ConfirmationDialog
        isOpen={pendingRemove !== null}
        title={t('libraries:localRemoveTitle', { alias: pendingRemove ?? '' })}
        description={t('libraries:localRemoveDescription', { alias: pendingRemove ?? '' })}
        variant="danger"
        isPending={remove.isPending}
        onConfirm={() => {
          if (!pendingRemove) return;
          const target = pendingRemove;
          remove.mutate(target, {
            onSuccess: () => notify.success(t('libraries:localRemoved', { alias: target })),
            onError: (error) => notify.error(error, t('libraries:localRemoveFailed')),
            onSettled: () => setPendingRemove(null),
          });
        }}
        onCancel={() => setPendingRemove(null)}
      />
    </section>
  );
}
