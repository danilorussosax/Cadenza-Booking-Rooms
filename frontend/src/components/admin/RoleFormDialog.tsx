import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { LoaderCircle } from 'lucide-react';
import { toast } from 'sonner';
import { accessApi, type AccessRole } from '@/api/access';
import { httpErrorMessage } from '@/lib/api';
import { invalidateAccessRoles } from '@/lib/invalidation';
import { qk } from '@/lib/queryKeys';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Ruolo da modificare; assente = nuovo ruolo. */
  role?: AccessRole | null;
}

/**
 * Crea o modifica un ruolo configurabile (ADR-001): nome, descrizione e i
 * permessi scelti dal catalogo del server. roles.manage non è nell'elenco: lo
 * server non lo concede a un ruolo. Dei ruoli di sistema si cambiano i
 * permessi, non la chiave né l'esistenza.
 */
export function RoleFormDialog({ open, onOpenChange, role }: Props) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const isEdit = !!role;
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [perms, setPerms] = useState<Set<string>>(new Set());
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    setName(role?.name ?? '');
    setDescription(role?.description ?? '');
    setPerms(new Set(role?.perms ?? []));
    setError(null);
  }, [open, role]);

  const catalog = useQuery({
    queryKey: qk.access.catalog(),
    queryFn: accessApi.catalog,
    staleTime: 5 * 60_000,
    enabled: open,
  });
  const grantable = (catalog.data?.permissions ?? []).filter((p) => p.grantable);

  const save = useMutation({
    mutationFn: () => {
      const input = {
        name: name.trim(),
        description: description.trim() === '' ? null : description.trim(),
        perms: [...perms],
      };
      return role ? accessApi.updateRole(role.id, input) : accessApi.createRole(input);
    },
    onSuccess: async () => {
      await invalidateAccessRoles(qc);
      toast.success(isEdit ? t('admin.roles.toast_updated') : t('admin.roles.toast_created'));
      onOpenChange(false);
    },
    onError: (err) => {
      setError(httpErrorMessage(err));
    },
  });

  const toggle = (perm: string, on: boolean) => {
    setPerms((prev) => {
      const next = new Set(prev);
      if (on) next.add(perm);
      else next.delete(perm);
      return next;
    });
  };

  const valid = name.trim().length > 0;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>
            {isEdit ? t('admin.roles.edit_title', { name: role.name }) : t('admin.roles.new_title')}
          </DialogTitle>
          <DialogDescription>
            {role?.isSystem ? t('admin.roles.system_hint') : t('admin.roles.form_hint')}
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-4">
          <div className="space-y-1.5">
            <Label htmlFor="role-name">{t('admin.roles.field_name')}</Label>
            <Input
              id="role-name"
              value={name}
              maxLength={120}
              onChange={(e) => {
                setName(e.target.value);
              }}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="role-description">{t('admin.roles.field_description')}</Label>
            <Textarea
              id="role-description"
              value={description}
              maxLength={1000}
              rows={2}
              onChange={(e) => {
                setDescription(e.target.value);
              }}
            />
          </div>

          <fieldset className="space-y-2">
            <legend className="text-sm font-medium">{t('admin.roles.field_perms')}</legend>
            {catalog.isPending ? (
              <LoaderCircle className="h-4 w-4 animate-spin text-muted-foreground" />
            ) : (
              <ul className="max-h-64 space-y-1.5 overflow-auto rounded-md border p-3">
                {grantable.map((p) => (
                  <li key={p.perm} className="flex items-start gap-2">
                    <Checkbox
                      id={`perm-${p.perm}`}
                      checked={perms.has(p.perm)}
                      onCheckedChange={(v) => {
                        toggle(p.perm, v === true);
                      }}
                    />
                    <Label htmlFor={`perm-${p.perm}`} className="flex-1 cursor-pointer font-normal">
                      <span className="block text-sm">{t(`admin.roles.perm.${p.perm}`)}</span>
                      <span className="block text-xs text-muted-foreground">
                        {t(`admin.roles.perm_desc.${p.perm}`)}
                      </span>
                    </Label>
                  </li>
                ))}
              </ul>
            )}
          </fieldset>

          {error && (
            <Alert variant="destructive">
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
        </div>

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
            disabled={!valid || save.isPending || catalog.isPending}
          >
            {save.isPending ? <LoaderCircle className="h-4 w-4 animate-spin" /> : t('common.save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
