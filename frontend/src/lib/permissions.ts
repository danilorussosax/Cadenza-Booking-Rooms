/**
 * Permessi del catalogo del server (ADR-001, docs/v2/ADR-001-permessi.md).
 * L'elenco vero sta nel backend (`internal/access`): qui servono solo i nomi
 * per cablare voci di menu, rotte e pulsanti. Il server decide e filtra,
 * l'interfaccia mostra: nessuna regola dei ruoli si riscrive qui.
 */
export const PERMISSIONS = [
  'bookings.manage',
  'loans.manage',
  'monteore.propose',
  'monteore.approve',
  'users.manage',
  'structure.manage',
  'settings.system',
  'audit.view',
  'roles.assign',
  'roles.manage',
] as const;

export type Permission = (typeof PERMISSIONS)[number];

/**
 * Permessi dell'area di amministrazione: tutti tranne quello, comune ai
 * docenti, di proporre il proprio Monte Ore. Chi ne ha uno legge il manuale
 * dell'amministratore.
 */
export const ADMIN_AREA_PERMISSIONS: readonly Permission[] = PERMISSIONS.filter(
  (p) => p !== 'monteore.propose',
);

/** Vero se `value` è un permesso noto (ignora quelli che il server aggiungesse dopo). */
export function isPermission(value: string): value is Permission {
  return (PERMISSIONS as readonly string[]).includes(value);
}
