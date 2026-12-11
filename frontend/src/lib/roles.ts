/** Helper per i confronti di ruolo (specchio di backend/lib/access.js). */
export function isAdminRole(role: string | null | undefined): boolean {
  return role === 'admin';
}

interface RoleStatus {
  role?: string | null;
  status?: string | null;
}

type ProfileFields = RoleStatus & { courseId?: unknown; matricola?: string | null };

/**
 * Poteri di amministratore: ruolo admin **e** account approvato, come
 * `isAdmin` del server. Un admin in attesa o rifiutato è trattato come
 * qualunque altro utente non approvato.
 */
export function isAdminUser(user: RoleStatus | null | undefined): boolean {
  return isAdminRole(user?.role) && user?.status === 'approved';
}

/** Account approvato dall'amministrazione (vale anche per gli admin). */
export function isApprovedUser(user: RoleStatus | null | undefined): boolean {
  return user?.status === 'approved';
}

/**
 * Profilo completo: il ruolo admin non ha corso né matricola, quindi non passa
 * mai dal completamento profilo (che cambierebbe il ruolo), anche se in attesa.
 */
export function isProfileCompleteUser(user: ProfileFields | null | undefined): boolean {
  if (!user) return false;
  if (isAdminRole(user.role)) return true;
  if (!user.courseId) return false;
  if (user.role === 'studente' && !user.matricola) return false;
  return true;
}
