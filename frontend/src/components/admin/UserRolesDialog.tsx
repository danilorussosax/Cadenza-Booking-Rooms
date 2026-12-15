import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { LoaderCircle } from 'lucide-react';
import { toast } from 'sonner';
import { accessApi } from '@/api/access';
import { httpErrorMessage } from '@/lib/api';
import { invalidateUserAccessRoles } from '@/lib/invalidation';
import { qk } from '@/lib/queryKeys';
import type { User } from '@/types';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Label } from '@/components/ui/label';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';

interface Props {
  user: User | null;
  onOpenChange: (open: boolean) => void;
}

/**
 * Assegna i ruoli configurabili a un utente (ADR-001). Il server decide cosa
 * si può dare: chi non è amministratore assegna solo ruoli più ristretti del
 * proprio, e il rifiuto torna come messaggio qui sotto.
 */
export function UserRolesDialog({ user, onOpenChange }: Props) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const open = user !== null;
  const [selected, setSelected] = useState<Set<number>>(new Set());
  const [error, setError] = useState<string | null>(null);

  const roles = useQuery({
    queryKey: qk.access.roles(),
    queryFn: accessApi.listRoles,
    enabled: open,
  });
  const current = useQuery({
    queryKey: qk.access.userRoles(user?.id),
    queryFn: () => accessApi.userRoles(user?.id ?? 0),
    enabled: open && user !== null,
  });

  useEffect(() => {
    setSelected(new Set((current.data?.roles ?? []).map((r) => r.id)));
    setError(null);
  }, [current.data, user]);

  const save = useMutation({
    mutationFn: () => accessApi.setUserRoles(user?.id ?? 0, [...selected]),
    onSuccess: async () => {
      await invalidateUserAccessRoles(qc, user?.id);
      toast.success(t('admin.roles.assign_saved'));
      onOpenChange(false);
    },
    onError: (err) => {
      setError(httpErrorMessage(err));
    },
  });

  const toggle = (id: number, on: boolean) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });
  };

  const loading = roles.isPending || current.isPending;
  // Ruoli che vengono da un gruppo SSO: tornano a ogni accesso finché il gruppo c'è.
  const fromGroup = new Set(
    (current.data?.roles ?? []).filter((r) => r.source === 'sso').map((r) => r.id),
  );
  const list = roles.data?.roles ?? [];

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>
            {t('admin.roles.assign_title', {
              name: `${user?.firstName ?? ''} ${user?.lastName ?? ''}`.trim(),
            })}
          </DialogTitle>
          <DialogDescription>{t('admin.roles.assign_hint')}</DialogDescription>
        </DialogHeader>

        {loading ? (
          <LoaderCircle className="mx-auto h-5 w-5 animate-spin text-muted-foreground" />
        ) : list.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('admin.roles.empty')}</p>
        ) : (
          <ul className="space-y-2">
            {list.map((r) => (
              <li key={r.id} className="flex items-start gap-2">
                <Checkbox
                  id={`user-role-${r.id}`}
                  checked={selected.has(r.id)}
                  onCheckedChange={(v) => {
                    toggle(r.id, v === true);
                  }}
                />
                <Label htmlFor={`user-role-${r.id}`} className="flex-1 cursor-pointer font-normal">
                  <span className="block text-sm font-medium">
                    {r.name}
                    {fromGroup.has(r.id) && (
                      <span className="ml-2 text-xs font-normal text-muted-foreground">
                        {t('admin.roles.source_sso')}
                      </span>
                    )}
                  </span>
                  {r.description && (
                    <span className="block text-xs text-muted-foreground">{r.description}</span>
                  )}
                </Label>
              </li>
            ))}
          </ul>
        )}

        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}

        <DialogFooter>
          <Button
            variant="outline"
            onClick={() => {
              onOpenChange(false);
            }}
            disabled={save.isPending}
          >
            {t('common.cancel')}
          </Button>
          <Button
            onClick={() => {
              setError(null);
              save.mutate();
            }}
            disabled={loading || save.isPending}
          >
            {save.isPending ? <LoaderCircle className="h-4 w-4 animate-spin" /> : t('common.save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
