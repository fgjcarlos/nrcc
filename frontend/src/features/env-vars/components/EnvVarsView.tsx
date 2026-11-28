import { useState } from 'react';
import { type EnvVar, type EffectiveEnvVar } from '@/features/env-vars/services';
import { Plus, FileStack } from 'lucide-react';
import { EnvVarRow } from '@/features/env-vars/components';
import { EnvVarModal } from '@/features/env-vars/components';
import { BulkImportModal } from '@/features/env-vars/components';
import { DotenvEditor } from '@/features/env-vars/components';
import { ConfirmationDialog, StateContainer } from '@/shared/components';
import { EmptyState, ErrorState } from '@/shared/components/feedback';
import { Button, Table, TabPanel, Tabs } from '@/shared/components/ui';
import { useEnvVarsData, useEnvVarsActions } from '@/features/env-vars/hooks';
import { useAuth } from '@/features/auth/hooks';
import { useT } from '@/i18n';

export function EnvVarsView() {
  const { t } = useT();
  const { user } = useAuth();

  // Data queries
  const { envVars, unmanaged, pendingRestart, isLoading, isError, refetchEnvVars } = useEnvVarsData();

  // Mutations
  const { createMutation, deleteMutation, adoptMutation, applyMutation } = useEnvVarsActions();
  const isAdmin = user?.role === 'admin';

  // UI state
  const [isModalOpen, setIsModalOpen] = useState(false);
  const [isBulkOpen, setIsBulkOpen] = useState(false);
  const [editingVar, setEditingVar] = useState<EffectiveEnvVar | null>(null);
  const [showSecrets, setShowSecrets] = useState<Record<string, boolean>>({});
  const [activeTab, setActiveTab] = useState<'table' | 'dotenv'>('table');
  const [confirmConfig, setConfirmConfig] = useState<{
    isOpen: boolean;
    title: string;
    description: string;
    confirmText?: string;
    variant: 'danger' | 'warning' | 'default';
    onConfirm: () => void;
  } | null>(null);
  const [formData, setFormData] = useState({
    key: '',
    value: '',
    type: 'string' as EnvVar['type'],
    description: '',
  });

  const openModal = (envVar?: EffectiveEnvVar) => {
    if (envVar) {
      setEditingVar(envVar);
      // Edit NRCC's own value: a higher layer (dotenv) may be what the row shows.
      const stored = envVar.source === 'nrcc' ? envVar : envVar.shadows.find((shadow) => shadow.source === 'nrcc');
      const value = !stored || stored.encrypted ? '' : stored.value;
      setFormData({
        key: envVar.key,
        value: value,
        type: envVar.type,
        description: envVar.description || '',
      });
    } else {
      setEditingVar(null);
      setFormData({ key: '', value: '', type: 'string', description: '' });
    }
    setIsModalOpen(true);
  };

  const closeModal = () => {
    setIsModalOpen(false);
    setEditingVar(null);
    setFormData({ key: '', value: '', type: 'string', description: '' });
  };

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    createMutation.mutate(formData, {
      onSuccess: () => {
        closeModal();
      },
    });
  };

  const toggleSecret = (key: string) => {
    setShowSecrets(prev => ({ ...prev, [key]: !prev[key] }));
  };

  const handleDelete = (key: string) => {
    setConfirmConfig({
      isOpen: true,
      title: t('env-vars:deleteDialogTitle'),
      description: t('env-vars:deleteDialogDescription', { key }),
      confirmText: key,
      variant: 'danger',
      onConfirm: () => {
        setConfirmConfig(null);
        deleteMutation.mutate(key);
      },
    });
  };

  return (
    <div className="space-y-4">
      <header className="flex flex-col gap-3 border-b border-ds-border-subtle pb-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="min-w-0 space-y-1">
          <h1 className="text-xl font-bold text-ds-text-primary">{t('env-vars:pageTitle')}</h1>
          <p className="max-w-[75ch] text-pretty text-sm text-ds-text-secondary">{t('env-vars:pageIntro')}</p>
        </div>
        {activeTab === 'table' && isAdmin && (
          <div className="flex shrink-0 flex-wrap gap-2">
            <Button
              type="button"
              variant="secondary"
              onClick={() => setIsBulkOpen(true)}
              data-testid="bulk-import-button"
              className="min-h-11 md:min-h-9"
            >
              <FileStack className="h-4 w-4" aria-hidden="true" />
              {t('env-vars:bulkImport')}
            </Button>
            <Button type="button" onClick={() => openModal()} className="min-h-11 md:min-h-9">
              <Plus className="h-4 w-4" aria-hidden="true" />
              {t('env-vars:add')}
            </Button>
          </div>
        )}
      </header>

      {pendingRestart && (
        <div
          role="status"
          data-testid="env-pending-banner"
          className="flex flex-wrap items-center gap-x-3 gap-y-2 border-l-2 border-ds-info py-1 pl-3 text-sm text-ds-text-secondary"
        >
          <span className="min-w-0 flex-1">{t('env-vars:pendingBanner')}</span>
          {isAdmin && (
            <Button
              type="button"
              variant="secondary"
              onClick={() => applyMutation.mutate()}
              disabled={applyMutation.isPending}
              title={t('env-vars:applyTitle')}
              className="min-h-11 md:min-h-9"
            >
              {applyMutation.isPending ? t('env-vars:applying') : t('env-vars:apply')}
            </Button>
          )}
        </div>
      )}

      {isAdmin && unmanaged.length > 0 && (
        <div
          role="status"
          data-testid="env-drift-banner"
          className="flex flex-wrap items-center gap-x-3 gap-y-2 border-l-2 border-ds-warning py-1 pl-3 text-sm text-ds-on-tint-warning"
        >
          <span className="min-w-0 flex-1">{t('env-vars:driftBanner', { count: unmanaged.length })}</span>
          <Button
            type="button"
            variant="secondary"
            onClick={() => adoptMutation.mutate()}
            disabled={adoptMutation.isPending}
            title={t('env-vars:adoptTitle')}
            className="min-h-11 md:min-h-9"
          >
            {adoptMutation.isPending ? t('env-vars:adopting') : t('env-vars:adopt')}
          </Button>
        </div>
      )}

      <Tabs
        label={t('env-vars:tabsLabel')}
        idBase="env-vars"
        items={[
          { id: 'table', label: t('env-vars:tabConfigured') },
          { id: 'dotenv', label: t('env-vars:tabDotenv') },
        ]}
        selected={activeTab}
        onSelect={setActiveTab}
      />

      <TabPanel idBase="env-vars" selected={activeTab}>
        {activeTab === 'table' ? (
          <StateContainer
            isLoading={isLoading}
            isError={!!isError}
            isEmpty={envVars.length === 0}
            errorSlot={<ErrorState title={t('env-vars:loadError')} onRetry={() => void refetchEnvVars()} />}
            emptySlot={<EmptyState headingLevel={2} title={t('env-vars:noEnvVarsConfigured')} description={t('env-vars:noEnvVarsHint')} />}
          >
            <Table stacked caption={t('env-vars:pageTitle')}>
              <thead>
                <tr>
                  <th>{t('env-vars:colKey')}</th>
                  <th>{t('env-vars:colValue')}</th>
                  <th>{t('env-vars:colType')}</th>
                  <th>{t('env-vars:colSource')}</th>
                  <th>{t('env-vars:colOverrides')}</th>
                  <th>{t('env-vars:colDescription')}</th>
                  <th className="text-right">{t('env-vars:colActions')}</th>
                </tr>
              </thead>
              <tbody>
                {envVars.map((envVar) => (
                  <EnvVarRow
                    key={envVar.key}
                    envVar={envVar}
                    canManage={isAdmin && envVar.managed}
                    onDelete={handleDelete}
                    onEdit={openModal}
                    onToggleSecret={toggleSecret}
                    showSecret={!!showSecrets[envVar.key]}
                  />
                ))}
              </tbody>
            </Table>
          </StateContainer>
        ) : (
          <DotenvEditor />
        )}
      </TabPanel>

      {/* Modal */}
      {isModalOpen && (
        <EnvVarModal
          editing={!!editingVar}
          formData={formData}
          setFormData={setFormData}
          onCancel={closeModal}
          onSubmit={handleSubmit}
          isPending={createMutation.isPending}
        />
      )}
      <BulkImportModal
        open={isBulkOpen}
        onClose={() => setIsBulkOpen(false)}
        onImported={() => refetchEnvVars()}
      />

      {confirmConfig && (
        <ConfirmationDialog
          isOpen={confirmConfig.isOpen}
          title={confirmConfig.title}
          description={confirmConfig.description}
          confirmText={confirmConfig.confirmText}
          variant={confirmConfig.variant}
          isPending={deleteMutation.isPending}
          onConfirm={confirmConfig.onConfirm}
          onCancel={() => setConfirmConfig(null)}
        />
      )}
    </div>
  );
}
