import { Info } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Alert, AlertDescription } from '@/components/ui/alert';
import type { Role } from '@/types';
import { isAdminRole } from '@/lib/roles';
import { useRoleRule } from './useRoleRule';

/**
 * Hint compatto che mostra all'utente i vincoli di prenotazione del proprio
 * ruolo (durata, anticipo, finestra oraria, quote). Pensato per essere
 * inserito sopra i campi del BookingFormDialog: previene il "perché non
 * riesco a prenotare?" mostrando *prima* del submit cosa è ammesso.
 *
 * - Niente render per `admin` (vede già tutto in /admin/rules).
 * - Niente render se la fetch della rule fallisce o è in caricamento:
 *   l'hint è ausiliario, non blocca il flow.
 */
export function BookingRuleHint({ role }: { role: Role }) {
  const { t } = useTranslation();
  const query = useRoleRule(role, !isAdminRole(role));

  if (isAdminRole(role)) return null;
  if (!query.data?.rule) return null;
  const r = query.data.rule;

  const formatDuration = (mins: number) => {
    if (mins < 60) return t('booking.rule_hint.minutes', { count: mins });
    const h = mins / 60;
    return t('booking.rule_hint.hours', { count: Number.isInteger(h) ? h : h.toFixed(1) });
  };
  const formatAdvance = (hours: number) => {
    if (hours < 24) return t('booking.rule_hint.advance_hours', { count: hours });
    const d = hours / 24;
    return t('booking.rule_hint.advance_days', { count: Number.isInteger(d) ? d : d.toFixed(1) });
  };

  const items: string[] = [];
  items.push(
    t('booking.rule_hint.duration', {
      min: formatDuration(r.minBookingDurationMinutes),
      max: formatDuration(r.maxBookingDurationMinutes),
    }),
  );
  items.push(
    t('booking.rule_hint.advance', {
      min: formatAdvance(r.minAdvanceHours),
      days: r.maxAdvanceDays,
    }),
  );
  if (r.allowedStartTime && r.allowedEndTime) {
    items.push(t('booking.rule_hint.window', { start: r.allowedStartTime, end: r.allowedEndTime }));
  }
  items.push(
    t('booking.rule_hint.maximums', {
      active: r.maxActiveBookings,
      week: r.maxHoursPerWeek,
      day: r.maxHoursPerDay,
    }),
  );
  if (r.cancellationDeadlineHours > 0) {
    items.push(t('booking.rule_hint.cancellation', { hours: r.cancellationDeadlineHours }));
  }
  if (r.minIntervalBetweenBookingsMinutes > 0) {
    items.push(
      t('booking.rule_hint.interval', {
        duration: formatDuration(r.minIntervalBetweenBookingsMinutes),
      }),
    );
  }
  // Le ricorrenze settimanali sono permesse di default solo a docente/admin
  // (lo studente ha allowRecurring=false nella seed). Lo segnaliamo
  // esplicitamente per chi le ha così l'utente sa di poter usare il toggle
  // "Ripeti settimanalmente" del form.
  if (r.allowRecurring) {
    items.push(t('booking.rule_hint.recurring'));
  }

  return (
    <Alert variant="info">
      <Info className="h-4 w-4" />
      <AlertDescription>
        <p className="mb-1 text-xs font-medium uppercase tracking-wide opacity-70">
          {t('booking.rule_hint.title', { role: t(`roles.${role}`) })}
        </p>
        <ul className="space-y-0.5 text-xs leading-snug">
          {items.map((it) => (
            <li key={it}>· {it}</li>
          ))}
        </ul>
      </AlertDescription>
    </Alert>
  );
}
