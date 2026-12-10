import { describe, it, expect, vi, beforeEach } from 'vitest';
import type { ReactNode } from 'react';
import { Route, Routes } from 'react-router-dom';
import { renderWithProviders, screen, waitFor } from '../test-utils';
import CheckInRoom from '@/pages/CheckInRoom';
import { CheckInCard } from '@/pages/dashboard/CheckInCard';
import { AuthContext, type AuthContextValue } from '@/contexts/auth';
import type { Booking, User } from '@/types';

/**
 * Il check-in si conferma solo inquadrando il QR dell'aula: senza `?t=` la
 * pagina non lo permette (salvo admin approvato) e la card della Dashboard non
 * apre la pagina di check-in.
 */

const checkinCandidates = vi.fn();
const checkin = vi.fn();

vi.mock('sonner', () => ({
  toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() },
  Toaster: () => null,
}));
vi.mock('@/api/bookings', () => ({
  bookingsApi: {
    checkinCandidates: (...args: unknown[]) => checkinCandidates(...args) as unknown,
    checkin: (...args: unknown[]) => checkin(...args) as unknown,
  },
}));

const openBooking = (): Booking =>
  ({
    id: 7,
    roomId: 3,
    userId: 1,
    // Iniziata da 2 minuti: finestra di check-in aperta.
    startTime: new Date(Date.now() - 2 * 60 * 1000).toISOString(),
    endTime: new Date(Date.now() + 58 * 60 * 1000).toISOString(),
    status: 'confirmed',
    checkedInAt: null,
    room: { id: 3, name: 'Aula 101' },
  }) as unknown as Booking;

function withUser(user: Partial<User>) {
  return function Wrapper({ children }: { children: ReactNode }) {
    const value = { user: user as User } as AuthContextValue;
    return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
  };
}

function renderPage(route: string, user: Partial<User>) {
  const Auth = withUser(user);
  return renderWithProviders(
    <Auth>
      <Routes>
        <Route path="/check-in/room/:id" element={<CheckInRoom />} />
      </Routes>
    </Auth>,
    { initialRoute: route },
  );
}

const student: Partial<User> = { id: 1, role: 'studente', status: 'approved' };

describe('<CheckInRoom /> — prova di presenza con il QR', () => {
  beforeEach(() => {
    checkinCandidates.mockReset();
    checkin.mockReset();
    checkinCandidates.mockResolvedValue({
      bookings: [openBooking()],
      config: { earlyMinutes: 5, graceMinutes: 15 },
    });
  });

  it('senza ?t= lo studente non può confermare e vede l’invito a inquadrare il QR', async () => {
    renderPage('/check-in/room/3', student);
    const button = await screen.findByRole('button', { name: /check_in\.confirm_button/ });
    expect(button).toBeDisabled();
    expect(screen.getByText('check_in.scan_qr_required')).toBeInTheDocument();
  });

  it('con ?t= lo studente conferma e il token arriva al server', async () => {
    checkin.mockResolvedValue({ booking: openBooking(), message: 'ok' });
    renderPage('/check-in/room/3?t=tok123', student);
    const button = await screen.findByRole('button', { name: /check_in\.confirm_button/ });
    expect(button).toBeEnabled();
    expect(screen.queryByText('check_in.scan_qr_required')).not.toBeInTheDocument();
    button.click();
    await waitFor(() => {
      expect(checkin).toHaveBeenCalledWith(7, 'tok123');
    });
  });

  it('un admin approvato può confermare anche senza ?t=', async () => {
    renderPage('/check-in/room/3', { id: 1, role: 'admin', status: 'approved' });
    const button = await screen.findByRole('button', { name: /check_in\.confirm_button/ });
    expect(button).toBeEnabled();
  });
});

describe('<CheckInCard /> — Dashboard', () => {
  it('non apre il check-in senza QR: nessun link, solo l’invito a inquadrarlo', () => {
    renderWithProviders(<CheckInCard bookings={[openBooking()]} />);
    expect(screen.queryAllByRole('link')).toHaveLength(0);
    expect(screen.getByText('check_in.dashboard_card_scan_hint')).toBeInTheDocument();
    expect(screen.getByText('Aula 101')).toBeInTheDocument();
  });
});
