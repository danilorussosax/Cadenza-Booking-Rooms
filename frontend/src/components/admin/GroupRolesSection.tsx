import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { LoaderCircle, Plus, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import { accessApi, type AccessRole, type GroupRoleMapping } from '@/api/access';
import { httpErrorMessage } from '@/lib/api';
import { invalidateGroupRoles } from '@/lib/invalidation';
import { qk } from '@/lib/queryKeys';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';

interface Props {
  roles: AccessRole[];
}

/**
 * Ruoli dati dai gruppi SSO (ADR-001, fase 3): per ogni gruppo Google o
 * Microsoft, i ruoli configurabili che i suoi membri ricevono all'accesso,
 * oltre al ruolo base della mappa gruppo → ruolo. Solo l'amministratore.
 */
export function GroupRolesSection({ roles }: Props) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [rows, setRows] = useState<GroupRoleMapping[]>([]);
  const [error, setError] = useState<string | null>(null);

  const query = useQuery({ queryKey: qk.access.groupRoles(), queryFn: accessApi.groupRoles });
  useEffect(() => {
    if (query.data) setRows(query.data.mappings.map((m) => ({ ...m, roleIds: [...m.roleIds] })));
  }, [query.data]);

  const save = useMutation({
    mutationFn: () =>
      accessApi.setGroupRoles(rows.filter((r) => r.group.trim() !== '' && r.roleIds.length > 0)),
    onSuccess: async () => {
      await invalidateGroupRoles(qc);
      toast.success(t('admin.roles.groups_saved'));
      setError(null);
    },
    onError: (err) => {
      setError(httpErrorMessage(err));
    },
  });

  const update = (i: number, patch: Partial<GroupRoleMapping>) => {
    setRows((prev) => prev.map((r, j) => (j === i ? { ...r, ...patch } : r)));
  };
  const toggle = (i: number, roleId: number, on: boolean) => {
    const cur = rows[i]?.roleIds ?? [];
    update(i, { roleIds: on ? [...new Set([...cur, roleId])] : cur.filter((id) => id !== roleId) });
  };

  return (
    <Card className="space-y-4 p-4">
      <div className="space-y-1">
        <h2 className="text-lg font-semibold">{t('admin.roles.groups_title')}</h2>
        <p className="text-sm text-muted-foreground">{t('admin.roles.groups_hint')}</p>
      </div>

      {query.isPending ? (
        <LoaderCircle className="h-4 w-4 animate-spin text-muted-foreground" />
      ) : (
        <ul className="space-y-3">
          {rows.length === 0 && (
            <li className="text-sm text-muted-foreground">{t('admin.roles.groups_empty')}</li>
          )}
          {rows.map((row, i) => (
            <li key={i} className="space-y-2 rounded-md border p-3">
              <div className="flex items-end gap-2">
                <div className="flex-1 space-y-1.5">
                  <Label htmlFor={`group-${i}`}>{t('admin.roles.group_name')}</Label>
                  <Input
                    id={`group-${i}`}
                    value={row.group}
                    maxLength={255}
                    onChange={(e) => {
                      update(i, { group: e.target.value });
                    }}
                  />
                </div>
                <Button
                  variant="ghost"
                  size="icon"
                  title={t('admin.roles.group_remove')}
                  className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                  onClick={() => {
                    setRows((prev) => prev.filter((_, j) => j !== i));
                  }}
                >
                  <Trash2 className="h-4 w-4" />
                </Button>
              </div>
              <div className="flex flex-wrap gap-x-4 gap-y-1.5">
                {roles.map((r) => (
                  <div key={r.id} className="flex items-center gap-2">
                    <Checkbox
                      id={`group-${i}-role-${r.id}`}
                      checked={row.roleIds.includes(r.id)}
                      onCheckedChange={(v) => {
                        toggle(i, r.id, v === true);
                      }}
                    />
                    <Label htmlFor={`group-${i}-role-${r.id}`} className="font-normal">
                      {r.name}
                    </Label>
                  </div>
                ))}
              </div>
            </li>
          ))}
        </ul>
      )}

      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}

      <div className="flex flex-wrap gap-2">
        <Button
          variant="outline"
          onClick={() => {
            setRows((prev) => [...prev, { group: '', roleIds: [] }]);
          }}
        >
          <Plus className="h-4 w-4" />
          {t('admin.roles.group_add')}
        </Button>
        <Button
          onClick={() => {
            setError(null);
            save.mutate();
          }}
          disabled={save.isPending || query.isPending}
        >
          {save.isPending ? <LoaderCircle className="h-4 w-4 animate-spin" /> : t('common.save')}
        </Button>
      </div>
    </Card>
  );
}
