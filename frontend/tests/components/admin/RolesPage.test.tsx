import { describe, it, expect, vi, beforeEach } from 'vitest';
import { renderWithProviders, screen, waitFor, fireEvent } from '../../test-utils';
import AdminRoles from '@/pages/admin/Roles';
import { UserRolesDialog } from '@/components/admin/UserRolesDialog';
import type { User } from '@/types';

const mocks = vi.hoisted(() => ({
  auth: {} as Record<string, unknown>,
  listRoles: vi.fn(),
  catalog: vi.fn(),
  createRole: vi.fn(),
  userRoles: vi.fn(),
  setUserRoles: vi.fn(),
  myPermissions: vi.fn(),
  toastSuccess: vi.fn(),
}));

vi.mock('@/contexts/auth', () => ({ useAuth: () => mocks.auth }));
vi.mock('sonner', () => ({
  toast: { success: mocks.toastSuccess, error: vi.fn(), info: vi.fn() },
  Toaster: () => null,
}));
vi.mock('@/api/access', () => ({
  accessApi: {
    myPermissions: mocks.myPermissions,
    listRoles: mocks.listRoles,
    catalog: mocks.catalog,
    createRole: mocks.createRole,
    updateRole: vi.fn(),
    deleteRole: vi.fn(),
    userRoles: mocks.userRoles,
    setUserRoles: mocks.setUserRoles,
  },
}));

const roles = [
  {
    id: 1,
    key: 'segreteria',
    name: 'Segreteria',
    description: 'Impiegati amministrativi',
    isSystem: true,
    perms: ['bookings.manage', 'users.manage'],
    members: 2,
  },
  {
    id: 7,
    key: 'biblioteca',
    name: 'Biblioteca',
    description: null,
    isSystem: false,
    perms: [],
    members: 0,
  },
];

const asAdmin = () => {
  mocks.auth = {
    user: { id: 1, role: 'admin', status: 'approved' },
    isAuthenticated: true,
    isApproved: true,
    loading: false,
  };
};
const asDelegate = () => {
  mocks.auth = {
    user: { id: 2, role: 'docente', status: 'approved' },
    isAuthenticated: true,
    isApproved: true,
    loading: false,
  };
  mocks.myPermissions.mockResolvedValue({ permissions: ['roles.assign'], twoFaRequired: true });
};

describe('pagina Ruoli e permessi', () => {
  beforeEach(() => {
    Object.values(mocks).forEach((m) => {
      if (typeof m === 'function' && 'mockReset' in m) m.mockReset();
    });
    mocks.listRoles.mockResolvedValue({ roles });
    mocks.catalog.mockResolvedValue({
      permissions: [
        { perm: 'bookings.manage', grantable: true },
        { perm: 'roles.manage', grantable: false },
      ],
    });
  });

  it("l'admin vede i ruoli e può crearne uno", async () => {
    asAdmin();
    renderWithProviders(<AdminRoles />);
    expect(await screen.findByText('Segreteria')).toBeInTheDocument();
    expect(screen.getByText('Biblioteca')).toBeInTheDocument();
    expect(screen.getByText('admin.roles.new_role')).toBeInTheDocument();
    // Il ruolo di sistema non si elimina, quello normale sì.
    expect(screen.getAllByTitle('common.delete')).toHaveLength(1);
  });

  it('chi può solo assegnare vede i ruoli in sola lettura', async () => {
    asDelegate();
    renderWithProviders(<AdminRoles />);
    expect(await screen.findByText('Segreteria')).toBeInTheDocument();
    expect(screen.queryByText('admin.roles.new_role')).not.toBeInTheDocument();
    expect(screen.queryByTitle('common.edit')).not.toBeInTheDocument();
    expect(screen.getByText('admin.roles.read_only')).toBeInTheDocument();
  });

  it('crea un ruolo dal catalogo, senza roles.manage fra le scelte', async () => {
    asAdmin();
    mocks.createRole.mockResolvedValue({ role: { ...roles[1], id: 9 } });
    renderWithProviders(<AdminRoles />);
    fireEvent.click(await screen.findByText('admin.roles.new_role'));
    const name = await screen.findByLabelText('admin.roles.field_name');
    fireEvent.change(name, { target: { value: 'Cassa' } });
    const perm = await screen.findByLabelText(/admin\.roles\.perm\.bookings\.manage/);
    expect(screen.queryByLabelText(/admin\.roles\.perm\.roles\.manage/)).not.toBeInTheDocument();
    fireEvent.click(perm);
    fireEvent.click(screen.getByText('common.save'));
    await waitFor(() => {
      expect(mocks.createRole).toHaveBeenCalledWith({
        name: 'Cassa',
        description: null,
        perms: ['bookings.manage'],
      });
    });
  });
});

describe('UserRolesDialog', () => {
  const target = { id: 5, firstName: 'Anna', lastName: 'Rossi', role: 'docente' } as User;

  beforeEach(() => {
    asAdmin();
    mocks.listRoles.mockReset().mockResolvedValue({ roles });
    mocks.userRoles
      .mockReset()
      .mockResolvedValue({ roles: [{ id: 1, key: 'segreteria', name: 'Segreteria' }] });
    mocks.setUserRoles.mockReset().mockResolvedValue({ roles: [] });
  });

  it('parte dai ruoli già assegnati e salva la nuova scelta', async () => {
    const onOpenChange = vi.fn();
    renderWithProviders(<UserRolesDialog user={target} onOpenChange={onOpenChange} />);
    const seg = await screen.findByLabelText(/Segreteria/);
    await waitFor(() => {
      expect(seg).toBeChecked();
    });
    fireEvent.click(seg);
    fireEvent.click(screen.getByLabelText(/Biblioteca/));
    fireEvent.click(screen.getByText('common.save'));
    await waitFor(() => {
      expect(mocks.setUserRoles).toHaveBeenCalledWith(5, [7]);
    });
    await waitFor(() => {
      expect(onOpenChange).toHaveBeenCalledWith(false);
    });
  });
});
