import { describe, it, expect, vi, beforeEach } from 'vitest';
import { renderWithProviders, screen, waitFor } from '../../test-utils';
import AdminUsers from '@/pages/admin/Users';

const mocks = vi.hoisted(() => ({
  auth: {} as Record<string, unknown>,
  myPermissions: vi.fn(),
}));

vi.mock('@/contexts/auth', () => ({ useAuth: () => mocks.auth }));
vi.mock('sonner', () => ({
  toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() },
  Toaster: () => null,
}));
vi.mock('@/api/users', () => ({
  usersApi: { list: vi.fn().mockResolvedValue({ users: [] }) },
}));
vi.mock('@/api/access', () => ({
  accessApi: {
    myPermissions: mocks.myPermissions,
    listRoles: vi.fn().mockResolvedValue({ roles: [] }),
    catalog: vi.fn().mockResolvedValue({ permissions: [] }),
    groupRoles: vi.fn().mockResolvedValue({ mappings: [] }),
  },
}));
// Le schede di sistema hanno molte dipendenze proprie: qui contano solo le intestazioni.
vi.mock('@/pages/admin/users/SsoTabContent', () => ({ SsoTabContent: () => <p>sso</p> }));
vi.mock('@/pages/admin/users/SsoImportCards', () => ({
  IsidataImportCard: () => <p>isidata</p>,
  Esse3ImportCard: () => <p>esse3</p>,
}));

const tabs = () => screen.getAllByRole('tab').map((t) => t.textContent ?? '');

const as = (role: string, perms: string[]) => {
  mocks.auth = {
    user: { id: 1, role, status: 'approved' },
    isAuthenticated: true,
    isApproved: true,
    loading: false,
  };
  mocks.myPermissions.mockResolvedValue({ permissions: perms, twoFaRequired: false });
};

describe('pagina Utenti: schede', () => {
  beforeEach(() => {
    mocks.myPermissions.mockReset();
  });

  it("l'admin vede Ruoli e permessi come prima scheda, poi Utenti, SSO e Import", async () => {
    as('admin', []);
    renderWithProviders(<AdminUsers />, { initialRoute: '/admin/users' });
    await waitFor(() => {
      expect(tabs()).toHaveLength(4);
    });
    const t = tabs();
    expect(t[0]).toContain('admin.users.tabs.roles_title');
    expect(t[1]).toContain('admin.users.tabs.users_title');
    expect(t[2]).toContain('admin.users.tabs.sso_title');
    expect(t[3]).toContain('admin.users.tabs.import_title');
  });

  it('chi gestisce utenti e assegna ruoli vede solo Ruoli e Utenti', async () => {
    as('docente', ['users.manage', 'roles.assign']);
    renderWithProviders(<AdminUsers />, { initialRoute: '/admin/users' });
    await waitFor(() => {
      expect(tabs()).toHaveLength(2);
    });
    expect(tabs()[0]).toContain('admin.users.tabs.roles_title');
    expect(tabs()[1]).toContain('admin.users.tabs.users_title');
  });

  it('la Segreteria (solo utenti) non ha la scheda dei ruoli', async () => {
    as('docente', ['users.manage']);
    renderWithProviders(<AdminUsers />, { initialRoute: '/admin/users' });
    await waitFor(() => {
      expect(tabs()).toHaveLength(1);
    });
    expect(tabs()[0]).toContain('admin.users.tabs.users_title');
  });

  it('chi può solo assegnare ruoli apre direttamente la scheda dei ruoli', async () => {
    as('docente', ['roles.assign']);
    renderWithProviders(<AdminUsers />, { initialRoute: '/admin/users' });
    await waitFor(() => {
      expect(tabs()).toHaveLength(1);
    });
    expect(screen.getByRole('tab', { selected: true }).textContent).toContain(
      'admin.users.tabs.roles_title',
    );
    expect(await screen.findByText('admin.roles.subtitle')).toBeInTheDocument();
  });

  it('con ?tab=roles apre la scheda dei ruoli', async () => {
    as('admin', []);
    renderWithProviders(<AdminUsers />, { initialRoute: '/admin/users?tab=roles' });
    expect(await screen.findByText('admin.roles.subtitle')).toBeInTheDocument();
    expect(screen.getByRole('tab', { selected: true }).textContent).toContain(
      'admin.users.tabs.roles_title',
    );
  });
});
