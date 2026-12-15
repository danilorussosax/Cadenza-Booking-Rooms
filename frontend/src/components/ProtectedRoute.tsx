import { Navigate, Outlet, useLocation } from 'react-router-dom';
import { useAuth } from '@/contexts/auth';
import { LoaderCircle } from 'lucide-react';
import type { ReactNode } from 'react';
import type { Role } from '@/types';
import { isAdminUser } from '@/lib/roles';
import { usePermissions } from '@/hooks/usePermissions';
import type { Permission } from '@/lib/permissions';

interface Props {
  roles?: Role[];
  requireProfile?: boolean;
  requireApproved?: boolean;
}

export function ProtectedRoute({ roles, requireProfile = true, requireApproved = true }: Props) {
  const {
    user,
    loading,
    isAuthenticated,
    isProfileComplete,
    isPendingApproval,
    isApproved,
    hasRole,
  } = useAuth();
  const location = useLocation();

  if (loading) {
    return (
      <div className="flex min-h-dvh items-center justify-center text-muted-foreground">
        <LoaderCircle className="h-6 w-6 animate-spin" />
      </div>
    );
  }

  if (!isAuthenticated) {
    return <Navigate to="/login" state={{ from: location }} replace />;
  }

  // Profilo non ancora completato → completa-profilo
  if (requireProfile && !isProfileComplete) {
    return <Navigate to="/complete-profile" replace />;
  }

  // Profilo completo ma in attesa dell'admin (docente) → pagina di attesa
  if (requireApproved && isPendingApproval) {
    return <Navigate to="/pending-approval" replace />;
  }

  // Account rifiutato dall'admin (vale anche per un admin rifiutato)
  if (requireApproved && !isApproved && !isPendingApproval) {
    return <Navigate to="/pending-approval" replace />;
  }

  if (roles?.length && !hasRole(...roles)) {
    return <Navigate to="/dashboard" replace />;
  }

  return <Outlet context={{ user }} />;
}

export function RequireAdmin({ children }: { children: ReactNode }) {
  const { user, loading } = useAuth();
  if (loading) return null;
  if (!isAdminUser(user)) return <Navigate to="/dashboard" replace />;
  return <>{children}</>;
}

/**
 * Rotta riservata a chi ha il permesso, o uno qualunque dell'elenco (ADR-001): l'amministratore passa
 * sempre, gli altri solo se il server glielo ha concesso con un ruolo.
 * Aspetta il caricamento dei permessi invece di rimandare alla dashboard.
 */
export function RequirePermission({
  perm,
  children,
}: {
  perm: Permission | Permission[];
  children: ReactNode;
}) {
  const { loading: authLoading } = useAuth();
  const { canAny, loading } = usePermissions();
  if (authLoading || loading) return null;
  if (!canAny(...(Array.isArray(perm) ? perm : [perm]))) {
    return <Navigate to="/dashboard" replace />;
  }
  return <>{children}</>;
}

export function PublicOnlyRoute() {
  const location = useLocation();
  const { loading, isAuthenticated, isProfileComplete, isPendingApproval, isApproved } = useAuth();
  if (loading) {
    return (
      <div className="flex min-h-dvh items-center justify-center text-muted-foreground">
        <LoaderCircle className="h-6 w-6 animate-spin" />
      </div>
    );
  }
  if (isAuthenticated) {
    const from = (location.state as { from?: { pathname?: string } } | null)?.from?.pathname;
    let dest = from && /^\/(?![/\\])/.test(from) ? from : '/dashboard';
    if (!isProfileComplete) dest = '/complete-profile';
    else if (isPendingApproval || !isApproved) dest = '/pending-approval';
    return <Navigate to={dest} replace />;
  }
  return <Outlet />;
}
