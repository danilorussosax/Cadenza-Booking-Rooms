import { useQuery } from '@tanstack/react-query';
import { accessApi } from '@/api/access';
import { useAuth } from '@/contexts/auth';
import { isAdminUser } from '@/lib/roles';
import { qk } from '@/lib/queryKeys';
import type { Permission } from '@/lib/permissions';

/**
 * Permessi dell'utente corrente (ADR-001). L'amministratore approvato li ha
 * tutti senza chiedere nulla al server (è la stessa regola di `access.Can`);
 * per gli altri si legge `GET /api/auth/permissions`. Finché la risposta non
 * arriva `loading` è vero e `can` è falso: le guardie aspettano invece di
 * rimandare altrove.
 */
export function usePermissions() {
  const { user, isAuthenticated, isApproved } = useAuth();
  const admin = isAdminUser(user);
  const query = useQuery({
    queryKey: qk.access.permissions(),
    queryFn: accessApi.myPermissions,
    enabled: isAuthenticated && isApproved && !admin,
    staleTime: 60_000,
  });

  const granted = new Set(query.data?.permissions ?? []);
  const loading = isAuthenticated && !admin && isApproved && query.isPending;
  return {
    can: (perm: Permission): boolean => admin || granted.has(perm),
    /** Vero se ha almeno uno dei permessi. */
    canAny: (...perms: Permission[]): boolean => admin || perms.some((p) => granted.has(p)),
    loading,
    /** Gli serve il 2FA attivo (admin approvato o permessi sensibili). */
    twoFaRequired: admin || (query.data?.twoFaRequired ?? false),
  };
}
