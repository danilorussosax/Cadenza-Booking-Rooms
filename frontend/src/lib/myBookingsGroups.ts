import { dayjs } from '@/lib/date';
import type { Booking } from '@/types';

/**
 * Schede di «Le mie prenotazioni». Ogni prenotazione finisce in una scheda:
 * una prenotazione in attesa di approvazione è fra le future finché non è
 * passata (prima della correzione non compariva da nessuna parte, mentre la
 * card della dashboard rimanda proprio qui); una mai approvata e già
 * trascorsa va fra le passate.
 */
export function groupMyBookings(list: Booking[], now = dayjs()) {
  const active = (b: Booking) => b.status === 'confirmed' || b.status === 'pending_approval';
  const byStartAsc = (a: Booking, b: Booking) =>
    dayjs(a.startTime).valueOf() - dayjs(b.startTime).valueOf();
  const byStartDesc = (a: Booking, b: Booking) => byStartAsc(b, a);
  const future = list.filter((b) => active(b) && dayjs(b.endTime).isAfter(now)).sort(byStartAsc);
  const past = list
    .filter(
      (b) =>
        b.status === 'completed' ||
        b.status === 'no_show' ||
        (active(b) && !dayjs(b.endTime).isAfter(now)),
    )
    .sort(byStartDesc);
  const cancelled = list.filter((b) => b.status === 'cancelled').sort(byStartDesc);
  return { future, past, cancelled };
}
