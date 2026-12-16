import { useTranslation } from 'react-i18next';
import { usePermissions } from '@/hooks/usePermissions';
import { FileUp, KeyRound, ShieldCheck, Users as UsersIcon } from 'lucide-react';
import { UsersCsvImportDialog } from '@/components/admin/UsersCsvImportDialog';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { UserFormDialog } from '@/components/admin/UserFormDialog';
import { ConfirmDeleteDialog } from '@/components/admin/ConfirmDeleteDialog';
import { RolesPanel } from '@/components/admin/RolesPanel';

import { useUsersAdmin } from './users/useUsersAdmin';
import { UsersActions } from './users/UsersActions';
import { UsersFilters } from './users/UsersFilters';
import { UsersBulkBar } from './users/UsersBulkBar';
import { UsersTable } from './users/UsersTable';
import { SsoTabContent } from './users/SsoTabContent';
import { Esse3ImportCard, IsidataImportCard } from './users/SsoImportCards';

const TRIGGER_CLASS =
  'group flex h-auto flex-col items-start justify-start gap-1 whitespace-normal rounded-lg border border-border bg-card p-4 text-left shadow-xs hover:bg-accent data-[state=active]:border-primary data-[state=active]:bg-primary/5 data-[state=active]:shadow-sm';

// Classi statiche (Tailwind non vede quelle costruite a runtime).
const GRID_COLS: Record<number, string> = {
  2: 'sm:grid-cols-2',
  3: 'sm:grid-cols-3',
  4: 'sm:grid-cols-4',
};

export default function AdminUsers() {
  const { t } = useTranslation();
  const vm = useUsersAdmin();
  // SSO e import dell'anagrafica sono impostazioni di sistema (settings.system):
  // chi gestisce solo gli utenti (la Segreteria) vede l'elenco.
  const {
    tab,
    handleTabChange,
    creating,
    setCreating,
    editTarget,
    setEditTarget,
    deleteTarget,
    setDeleteTarget,
    deleteError,
    setDeleteError,
    deleteMutation,
    bulkAction,
    setBulkAction,
    selected,
    pendingSelected,
    bulkApproveMutation,
    bulkDeleteMutation,
    bulkSetupLinksMutation,
    importingCsv,
    setImportingCsv,
  } = vm;

  const { can } = usePermissions();
  const canSettings = can('settings.system');
  const canUsers = can('users.manage');
  const canRoles = can('roles.assign');
  // Schede visibili, nell'ordine: chi non può vederne una non la trova.
  const visibleTabs = [
    ...(canRoles ? (['roles'] as const) : []),
    ...(canUsers ? (['users'] as const) : []),
    ...(canSettings ? (['sso', 'import'] as const) : []),
  ];
  const shownTab = visibleTabs.includes(tab) ? tab : (visibleTabs[0] ?? 'users');

  return (
    <div className="mx-auto max-w-6xl space-y-6">
      <header className="space-y-1.5">
        <h1 className="font-display text-3xl font-medium">{t('admin.users.title')}</h1>
        <p className="text-sm text-muted-foreground">{t('admin.users.subtitle')}</p>
      </header>

      <Tabs value={shownTab} onValueChange={handleTabChange}>
        <TabsList
          className={`grid h-auto w-full grid-cols-1 items-stretch gap-2 bg-transparent p-0 ${GRID_COLS[visibleTabs.length] ?? ''}`}
        >
          {/* Ruoli e permessi è la prima scheda (ADR-001): chi può assegnare i ruoli la vede. */}
          {canRoles && (
            <TabsTrigger value="roles" className={TRIGGER_CLASS}>
              <div className="flex items-center gap-2">
                <KeyRound className="h-5 w-5 text-amber-600 dark:text-amber-400" />
                <span className="text-base font-semibold">{t('admin.users.tabs.roles_title')}</span>
              </div>
              <span className="text-xs text-muted-foreground">
                {t('admin.users.tabs.roles_desc')}
              </span>
            </TabsTrigger>
          )}
          {canUsers && (
            <TabsTrigger value="users" className={TRIGGER_CLASS}>
              <div className="flex items-center gap-2">
                <UsersIcon className="h-5 w-5 text-primary" />
                <span className="text-base font-semibold">{t('admin.users.tabs.users_title')}</span>
              </div>
              <span className="text-xs text-muted-foreground">
                {t('admin.users.tabs.users_desc')}
              </span>
            </TabsTrigger>
          )}
          {canSettings && (
            <>
              <TabsTrigger value="sso" className={TRIGGER_CLASS}>
                <div className="flex items-center gap-2">
                  <ShieldCheck className="h-5 w-5 text-emerald-600 dark:text-emerald-400" />
                  <span className="text-base font-semibold">{t('admin.users.tabs.sso_title')}</span>
                </div>
                <span className="text-xs text-muted-foreground">
                  {t('admin.users.tabs.sso_desc')}
                </span>
              </TabsTrigger>
              <TabsTrigger value="import" className={TRIGGER_CLASS}>
                <div className="flex items-center gap-2">
                  <FileUp className="h-5 w-5 text-blue-600 dark:text-blue-400" />
                  <span className="text-base font-semibold">
                    {t('admin.users.tabs.import_title')}
                  </span>
                </div>
                <span className="text-xs text-muted-foreground">
                  {t('admin.users.tabs.import_desc')}
                </span>
              </TabsTrigger>
            </>
          )}
        </TabsList>

        {canRoles && (
          <TabsContent value="roles" className="mt-6">
            <RolesPanel />
          </TabsContent>
        )}

        {canUsers && (
          <TabsContent value="users" className="mt-6 space-y-6">
            <UsersActions {...vm} />
            <UsersFilters {...vm} />
            <UsersBulkBar {...vm} />
            <UsersTable {...vm} />
          </TabsContent>
        )}

        {canSettings && (
          <>
            <TabsContent value="sso" className="mt-6">
              <SsoTabContent />
            </TabsContent>

            <TabsContent value="import" className="mt-6">
              <div className="grid gap-3 md:grid-cols-2">
                <IsidataImportCard />
                <Esse3ImportCard />
              </div>
            </TabsContent>
          </>
        )}
      </Tabs>

      <UserFormDialog open={creating} onOpenChange={setCreating} />
      <UserFormDialog
        open={!!editTarget}
        onOpenChange={(o) => !o && setEditTarget(null)}
        user={editTarget}
      />
      <ConfirmDeleteDialog
        open={!!deleteTarget}
        onOpenChange={(o) => {
          if (!o) {
            setDeleteTarget(null);
            setDeleteError(null);
          }
        }}
        title={t('admin.users.delete_title', {
          name: `${deleteTarget?.firstName ?? ''} ${deleteTarget?.lastName ?? ''}`.trim(),
        })}
        description={t('admin.users.delete_description')}
        loading={deleteMutation.isPending}
        error={deleteError}
        onConfirm={() => deleteTarget && deleteMutation.mutate(deleteTarget.id)}
      />

      {/* Bulk action confirm: approve / reject / delete con riepilogo. */}
      <ConfirmDeleteDialog
        open={bulkAction !== null}
        onOpenChange={(o) => {
          if (!o) setBulkAction(null);
        }}
        title={
          bulkAction === 'approve'
            ? t('admin.users.bulk.confirm.approve_title')
            : bulkAction === 'reject'
              ? t('admin.users.bulk.confirm.reject_title')
              : bulkAction === 'setup_link'
                ? t('admin.users.bulk.confirm.setup_link_title')
                : t('admin.users.bulk.confirm.delete_title')
        }
        description={
          bulkAction === 'delete'
            ? t('admin.users.bulk.confirm.delete_description', { count: selected.size })
            : bulkAction === 'setup_link'
              ? t('admin.users.bulk.confirm.setup_link_description', { count: selected.size })
              : t('admin.users.bulk.confirm.approve_reject_description', {
                  count: pendingSelected.length,
                  skipped: selected.size - pendingSelected.length,
                })
        }
        confirmLabel={
          bulkAction === 'approve'
            ? t('admin.users.bulk.approve')
            : bulkAction === 'reject'
              ? t('admin.users.bulk.reject')
              : bulkAction === 'setup_link'
                ? t('admin.users.bulk.setup_link')
                : t('admin.users.bulk.delete')
        }
        variant={
          bulkAction === 'approve' || bulkAction === 'setup_link' ? 'default' : 'destructive'
        }
        loading={
          bulkApproveMutation.isPending ||
          bulkDeleteMutation.isPending ||
          bulkSetupLinksMutation.isPending
        }
        onConfirm={() => {
          if (bulkAction === 'approve') bulkApproveMutation.mutate('approve');
          else if (bulkAction === 'reject') bulkApproveMutation.mutate('reject');
          else if (bulkAction === 'delete') bulkDeleteMutation.mutate();
          else if (bulkAction === 'setup_link') bulkSetupLinksMutation.mutate();
        }}
      />

      <UsersCsvImportDialog open={importingCsv} onOpenChange={setImportingCsv} />
    </div>
  );
}
