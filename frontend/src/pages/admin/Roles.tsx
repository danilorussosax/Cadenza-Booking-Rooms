import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Pencil, Plus, ShieldCheck, Trash2, Users as UsersIcon } from 'lucide-react';
import { toast } from 'sonner';
import { accessApi, type AccessRole } from '@/api/access';
import { httpErrorMessage } from '@/lib/api';
import { invalidateAccessRoles } from '@/lib/invalidation';
import { qk } from '@/lib/queryKeys';
import { usePermissions } from '@/hooks/usePermissions';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { Skeleton } from '@/components/ui/skeleton';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { ConfirmDeleteDialog } from '@/components/admin/ConfirmDeleteDialog';
import { RoleFormDialog } from '@/components/admin/RoleFormDialog';
import { GroupRolesSection } from '@/components/admin/GroupRolesSection';

/**
 * Ruoli e permessi (ADR-001). Chi ha roles.assign vede i ruoli e li assegna
 * dagli utenti; solo l'amministratore (roles.manage) li crea, li modifica e
 * li elimina.
 */
export default function AdminRoles() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const { can } = usePermissions();
  const canManage = can('roles.manage');

  const [editing, setEditing] = useState<AccessRole | null>(null);
  const [creating, setCreating] = useState(false);
  const [deleting, setDeleting] = useState<AccessRole | null>(null);
  const [deleteError, setDeleteError] = useState<string | null>(null);

  const roles = useQuery({ queryKey: qk.access.roles(), queryFn: accessApi.listRoles });

  const remove = useMutation({
    mutationFn: (id: number) => accessApi.deleteRole(id),
    onSuccess: async () => {
      await invalidateAccessRoles(qc);
      toast.success(t('admin.roles.toast_deleted'));
      setDeleting(null);
    },
    onError: (err) => {
      setDeleteError(httpErrorMessage(err));
    },
  });

  return (
    <div className="mx-auto max-w-5xl space-y-6">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="space-y-1.5">
          <h1 className="font-display text-3xl font-medium">{t('admin.roles.title')}</h1>
          <p className="text-sm text-muted-foreground">{t('admin.roles.subtitle')}</p>
        </div>
        {canManage && (
          <Button
            onClick={() => {
              setCreating(true);
            }}
          >
            <Plus className="h-4 w-4" />
            {t('admin.roles.new_role')}
          </Button>
        )}
      </header>

      {!canManage && (
        <Alert>
          <AlertDescription>{t('admin.roles.read_only')}</AlertDescription>
        </Alert>
      )}

      {roles.isPending ? (
        <div className="space-y-3">
          <Skeleton className="h-28 w-full" />
          <Skeleton className="h-28 w-full" />
        </div>
      ) : roles.isError ? (
        <Alert variant="destructive">
          <AlertDescription>{httpErrorMessage(roles.error)}</AlertDescription>
        </Alert>
      ) : (
        <ul className="space-y-3">
          {roles.data.roles.map((r) => (
            <li key={r.id}>
              <Card className="space-y-3 p-4">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <h2 className="text-lg font-semibold">{r.name}</h2>
                      {r.isSystem && (
                        <Badge variant="secondary">
                          <ShieldCheck className="mr-1 h-3 w-3" />
                          {t('admin.roles.system_badge')}
                        </Badge>
                      )}
                      <Badge variant="muted">
                        <UsersIcon className="mr-1 h-3 w-3" />
                        {t('admin.roles.members', { count: r.members })}
                      </Badge>
                    </div>
                    {r.description && (
                      <p className="text-sm text-muted-foreground">{r.description}</p>
                    )}
                  </div>
                  {canManage && (
                    <div className="inline-flex items-center gap-1">
                      <Button
                        variant="ghost"
                        size="icon"
                        title={t('common.edit')}
                        onClick={() => {
                          setEditing(r);
                        }}
                      >
                        <Pencil className="h-4 w-4" />
                      </Button>
                      {!r.isSystem && (
                        <Button
                          variant="ghost"
                          size="icon"
                          title={t('common.delete')}
                          className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                          onClick={() => {
                            setDeleteError(null);
                            setDeleting(r);
                          }}
                        >
                          <Trash2 className="h-4 w-4" />
                        </Button>
                      )}
                    </div>
                  )}
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {r.perms.length === 0 ? (
                    <span className="text-xs text-muted-foreground">
                      {t('admin.roles.no_perms')}
                    </span>
                  ) : (
                    r.perms.map((p) => (
                      <Badge key={p} variant="outline" className="font-normal">
                        {t(`admin.roles.perm.${p}`, { defaultValue: p })}
                      </Badge>
                    ))
                  )}
                </div>
              </Card>
            </li>
          ))}
        </ul>
      )}

      {canManage && roles.data && <GroupRolesSection roles={roles.data.roles} />}

      <RoleFormDialog open={creating} onOpenChange={setCreating} />
      <RoleFormDialog
        open={editing !== null}
        onOpenChange={(o) => {
          if (!o) setEditing(null);
        }}
        role={editing}
      />
      <ConfirmDeleteDialog
        open={deleting !== null}
        onOpenChange={(o) => {
          if (!o) {
            setDeleting(null);
            setDeleteError(null);
          }
        }}
        title={t('admin.roles.delete_title', { name: deleting?.name ?? '' })}
        description={t('admin.roles.delete_description', { count: deleting?.members ?? 0 })}
        confirmLabel={t('common.delete')}
        loading={remove.isPending}
        error={deleteError}
        onConfirm={() => deleting && remove.mutate(deleting.id)}
      />
    </div>
  );
}
