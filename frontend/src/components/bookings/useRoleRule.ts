import { useQuery } from '@tanstack/react-query';
import { rulesApi } from '@/api/rules';
import { qk } from '@/lib/queryKeys';
import type { Role } from '@/types';

/**
 * Regola di prenotazione del ruolo (GET /api/rules/:role), condivisa fra il
 * riquadro «Limiti del tuo ruolo» e il form di prenotazione. Le BookingRule
 * cambiano raramente (solo l'admin le modifica): cache generosa.
 */
export function useRoleRule(role: Role | null | undefined, enabled = true) {
  return useQuery({
    queryKey: qk.rules.forRole(role),
    queryFn: () => (role ? rulesApi.get(role) : Promise.reject(new Error('ruolo mancante'))),
    staleTime: 5 * 60 * 1000,
    enabled: enabled && !!role,
  });
}

/**
 * Ricorrenze ammesse? Come il server (routes/bookings/recurring.js): negate
 * solo se la regola del ruolo esiste e ha `allowRecurring=false`. Mentre la
 * regola si carica l'opzione resta nascosta; se la regola non si legge
 * (es. 404, nessuna regola) l'opzione resta disponibile.
 */
export function recurringAllowed(query: ReturnType<typeof useRoleRule>): boolean {
  if (query.isSuccess) return query.data.rule.allowRecurring;
  return query.isError;
}
