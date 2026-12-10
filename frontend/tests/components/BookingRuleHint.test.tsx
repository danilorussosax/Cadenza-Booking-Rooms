import { describe, expect, it, vi } from 'vitest';
import i18n from 'i18next';
import { renderWithProviders, screen } from '../test-utils';
import { BookingRuleHint } from '@/components/bookings/BookingRuleHint';
import { rulesApi } from '@/api/rules';
import en from '@/i18n/locales/en.json';

vi.mock('@/api/rules', () => ({ rulesApi: { get: vi.fn() } }));

describe('<BookingRuleHint />', () => {
  it('i limiti del ruolo sono tradotti (inglese)', async () => {
    vi.mocked(rulesApi.get).mockResolvedValue({
      rule: {
        role: 'studente',
        minBookingDurationMinutes: 30,
        maxBookingDurationMinutes: 120,
        minAdvanceHours: 1,
        maxAdvanceDays: 7,
        maxActiveBookings: 3,
        maxHoursPerWeek: 10,
        maxHoursPerDay: 4,
        cancellationDeadlineHours: 2,
        minIntervalBetweenBookingsMinutes: 0,
        allowedStartTime: '08:00',
        allowedEndTime: '20:00',
        allowRecurring: false,
      },
    } as never);
    i18n.addResourceBundle('en', 'translation', en, true, true);
    await i18n.changeLanguage('en');
    try {
      renderWithProviders(<BookingRuleHint role="studente" />);
      expect(await screen.findByText(/Limits for your role/)).toBeInTheDocument();
      expect(screen.getByText(/Duration: 30 min – 2 hours/)).toBeInTheDocument();
      expect(screen.getByText(/Time window: 08:00 – 20:00/)).toBeInTheDocument();
      expect(screen.queryByText(/Weekly recurrences allowed/)).toBeNull();
      expect(document.body.textContent).not.toMatch(/Durata|Limiti del tuo ruolo/);
    } finally {
      await i18n.changeLanguage('it');
    }
  });
});
