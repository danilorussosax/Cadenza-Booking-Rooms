import { render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { AuthProvider } from '@/contexts/AuthContext';
import { ProtectedRoute, RequireAdmin } from '@/components/ProtectedRoute';
import { authApi } from '@/api/auth';
import { tokenStore } from '@/lib/api';
import { isAdminUser, isApprovedUser, isProfileCompleteUser } from '@/lib/roles';
import type { User } from '@/types';

vi.mock('@/api/auth', () => ({ authApi: { me: vi.fn(), login: vi.fn(), logout: vi.fn() } }));
vi.mock('@/lib/sentry', () => ({ setSentryUser: vi.fn() }));

const admin = (status: User['status']) =>
  ({ id: 1, role: 'admin', status, courseId: null, matricola: null }) as unknown as User;

describe('isAdminUser come isAdmin del server', () => {
  it('richiede ruolo admin e account approvato', () => {
    expect(isAdminUser(admin('approved'))).toBe(true);
    expect(isAdminUser(admin('pending'))).toBe(false);
    expect(isAdminUser(admin('rejected'))).toBe(false);
    expect(isAdminUser({ role: 'docente', status: 'approved' })).toBe(false);
    expect(isAdminUser(null)).toBe(false);
  });

  it('un admin non approvato ha il profilo completo ma non è approvato', () => {
    expect(isProfileCompleteUser(admin('pending'))).toBe(true);
    expect(isApprovedUser(admin('pending'))).toBe(false);
    expect(isApprovedUser(admin('approved'))).toBe(true);
  });
});

function mount(initial: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <AuthProvider>
        <MemoryRouter initialEntries={[initial]}>
          <Routes>
            <Route path="/pending-approval" element={<p>pagina-attesa</p>} />
            <Route path="/complete-profile" element={<p>completa-profilo</p>} />
            <Route element={<ProtectedRoute />}>
              <Route path="/dashboard" element={<p>dashboard</p>} />
              <Route
                path="/admin"
                element={
                  <RequireAdmin>
                    <p>area-admin</p>
                  </RequireAdmin>
                }
              />
            </Route>
          </Routes>
        </MemoryRouter>
      </AuthProvider>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  localStorage.clear();
  vi.resetAllMocks();
  tokenStore.set('token');
});
afterEach(() => localStorage.clear());

describe('instradamento di un admin non approvato', () => {
  it.each(['pending', 'rejected'] as const)(
    'un admin %s finisce sulla pagina di attesa, non nell’area admin',
    async (status) => {
      vi.mocked(authApi.me).mockResolvedValue({ user: admin(status) });
      mount('/admin');
      expect(await screen.findByText('pagina-attesa')).toBeInTheDocument();
      expect(screen.queryByText('area-admin')).not.toBeInTheDocument();
      expect(screen.queryByText('completa-profilo')).not.toBeInTheDocument();
    },
  );

  it('un admin approvato entra nell’area admin', async () => {
    vi.mocked(authApi.me).mockResolvedValue({ user: admin('approved') });
    mount('/admin');
    await waitFor(() => expect(screen.getByText('area-admin')).toBeInTheDocument());
  });
});
