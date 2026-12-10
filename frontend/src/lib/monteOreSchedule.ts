import type { MonteOreSchedule, SchedulePayload } from '@/api/monteOre';

/**
 * Giorni ammessi in una fascia del Monte Ore: lunedì (1) … sabato (6), come la
 * griglia e il server («La domenica non è un giorno di didattica»).
 */
export const SCHEDULE_DAYS = [1, 2, 3, 4, 5, 6] as const;

/** Valori iniziali del form "fascia" a partire da una riga esistente (o dai default). */
export function scheduleToForm(existing: MonteOreSchedule | null): SchedulePayload {
  return {
    roomId: existing?.roomId ?? null,
    dayOfWeek: existing?.dayOfWeek ?? 1,
    startTime: existing?.startTime ?? '14:00',
    endTime: existing?.endTime ?? '16:00',
    bookingType: existing?.bookingType ?? 'lezione',
    purpose: existing?.purpose ?? '',
    notes: existing?.notes ?? '',
  };
}
