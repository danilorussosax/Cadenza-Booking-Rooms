import { describe, it, expect, vi, beforeEach } from 'vitest';
import { Route, Routes } from 'react-router-dom';
import { renderWithProviders, screen, waitFor } from '../test-utils';
import { RequirePermission } from '@/components/ProtectedRoute';

const mocks = vi.hoisted(() => ({
  auth: {} as Record<string, unknown>,
  myPermissions: vi.fn(),
}));

vi.mock('@/contexts/auth', () => ({ useAuth: () => mocks.auth }));
vi.mock('@/api/access', () => ({ accessApi: { myPermissions: mocks.myPermissions } }));

function App() {
  return (
    <Routes>
      <Route path="/dashboard" element={<p>dashboard</p>} />
      <Route
        path="/admin/roles"
        element={
          <RequirePermission perm="roles.assign">
            <p>pagina ruoli</p>
          </RequirePermission>
        }
      />
    </Routes>
  );
}

describe('RequirePermission', () => {
  beforeEach(() => {
    mocks.myPermissions.mockReset();
  });

  it("lascia passare l'admin", () => {
    mocks.auth = {
      user: { id: 1, role: 'admin', status: 'approved' },
      isAuthenticated: true,
      isApproved: true,
      loading: false,
    };
    renderWithProviders(<App />, { initialRoute: '/admin/roles' });
    expect(screen.getByText('pagina ruoli')).toBeInTheDocument();
  });

  it('lascia passare chi ha il permesso da un ruolo, dopo il caricamento', async () => {
    mocks.auth = {
      user: { id: 2, role: 'docente', status: 'approved' },
      isAuthenticated: true,
      isApproved: true,
      loading: false,
    };
    mocks.myPermissions.mockResolvedValue({ permissions: ['roles.assign'], twoFaRequired: true });
    renderWithProviders(<App />, { initialRoute: '/admin/roles' });
    expect(screen.queryByText('dashboard')).not.toBeInTheDocument();
    await waitFor(() => {
      expect(screen.getByText('pagina ruoli')).toBeInTheDocument();
    });
  });

  it('rimanda alla dashboard chi non ha il permesso', async () => {
    mocks.auth = {
      user: { id: 3, role: 'docente', status: 'approved' },
      isAuthenticated: true,
      isApproved: true,
      loading: false,
    };
    mocks.myPermissions.mockResolvedValue({
      permissions: ['bookings.manage'],
      twoFaRequired: false,
    });
    renderWithProviders(<App />, { initialRoute: '/admin/roles' });
    await waitFor(() => {
      expect(screen.getByText('dashboard')).toBeInTheDocument();
    });
    expect(screen.queryByText('pagina ruoli')).not.toBeInTheDocument();
  });
});
