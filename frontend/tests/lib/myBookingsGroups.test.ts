import { describe, expect, it } from 'vitest';
import { dayjs } from '@/lib/date';
import { groupMyBookings } from '@/lib/myBookingsGroups';
import type { Booking } from '@/types';

const now = dayjs('2026-12-10T12:00:00Z');
const b = (id: number, status: Booking['status'], start: string, end: string) =>
  ({ id, status, startTime: start, endTime: end }) as Booking;

describe('groupMyBookings', () => {
  const list = [
    b(1, 'confirmed', '2026-12-11T10:00:00Z', '2026-12-11T11:00:00Z'),
    b(2, 'pending_approval', '2026-12-12T10:00:00Z', '2026-12-12T11:00:00Z'),
    b(3, 'pending_approval', '2026-12-01T10:00:00Z', '2026-12-01T11:00:00Z'),
    b(4, 'completed', '2026-12-02T10:00:00Z', '2026-12-02T11:00:00Z'),
    b(5, 'no_show', '2026-12-03T10:00:00Z', '2026-12-03T11:00:00Z'),
    b(6, 'cancelled', '2026-12-04T10:00:00Z', '2026-12-04T11:00:00Z'),
    b(7, 'confirmed', '2026-12-05T10:00:00Z', '2026-12-05T11:00:00Z'),
  ];

  it('le prenotazioni in attesa di approvazione stanno fra le future', () => {
    const g = groupMyBookings(list, now);
    expect(g.future.map((x) => x.id)).toEqual([1, 2]);
  });

  it('una prenotazione mai approvata e già trascorsa va fra le passate', () => {
    const g = groupMyBookings(list, now);
    expect(g.past.map((x) => x.id)).toEqual([7, 5, 4, 3]);
    expect(g.cancelled.map((x) => x.id)).toEqual([6]);
  });

  it('ogni prenotazione finisce in una sola scheda', () => {
    const g = groupMyBookings(list, now);
    const ids = [...g.future, ...g.past, ...g.cancelled].map((x) => x.id).sort();
    expect(ids).toEqual(list.map((x) => x.id).sort());
  });
});
