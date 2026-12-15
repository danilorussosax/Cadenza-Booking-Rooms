import { describe, it, expect, vi, beforeEach } from 'vitest';
import { renderWithProviders, screen, waitFor, fireEvent, within } from '../../test-utils';
import { RolesPanel } from '@/components/admin/RolesPanel';
import { UserRolesDialog } from '@/components/admin/UserRolesDialog';
import type { User } from '@/types';

const mocks = vi.hoisted(() => ({
  auth: {} as Record<string, unknown>,
  listRoles: vi.fn(),
  catalog: vi.fn(),
  createRole: vi.fn(),
  userRoles: vi.fn(),
  setUserRoles: vi.fn(),
  groupRoles: vi.fn(),
  setGroupRoles: vi.fn(),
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
    groupRoles: mocks.groupRoles,
    setGroupRoles: mocks.setGroupRoles,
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
    mocks.groupRoles.mockResolvedValue({
      mappings: [{ group: 'segreteria amministrativa', roleIds: [1] }],
    });
    mocks.setGroupRoles.mockResolvedValue({ mappings: [] });
    mocks.catalog.mockResolvedValue({
      permissions: [
        { perm: 'bookings.manage', grantable: true },
        { perm: 'roles.manage', grantable: false },
      ],
    });
  });

  it("l'admin vede i ruoli e può crearne uno", async () => {
    asAdmin();
    renderWithProviders(<RolesPanel />);
    expect(await screen.findByText('Segreteria')).toBeInTheDocument();
    expect(screen.getByText('Biblioteca')).toBeInTheDocument();
    expect(screen.getByText('admin.roles.new_role')).toBeInTheDocument();
    // Il ruolo di sistema non si elimina, quello normale sì.
    expect(screen.getAllByTitle('common.delete')).toHaveLength(1);
  });

  it('chi può solo assegnare vede i ruoli in sola lettura', async () => {
    asDelegate();
    renderWithProviders(<RolesPanel />);
    expect(await screen.findByText('Segreteria')).toBeInTheDocument();
    expect(screen.queryByText('admin.roles.new_role')).not.toBeInTheDocument();
    expect(screen.queryByTitle('common.edit')).not.toBeInTheDocument();
    expect(screen.getByText('admin.roles.read_only')).toBeInTheDocument();
  });

  it('crea un ruolo dal catalogo, senza roles.manage fra le scelte', async () => {
    asAdmin();
    mocks.createRole.mockResolvedValue({ role: { ...roles[1], id: 9 } });
    renderWithProviders(<RolesPanel />);
    fireEvent.click(await screen.findByText('admin.roles.new_role'));
    const name = await screen.findByLabelText('admin.roles.field_name');
    fireEvent.change(name, { target: { value: 'Cassa' } });
    const perm = await screen.findByLabelText(/admin\.roles\.perm\.bookings\.manage/);
    expect(screen.queryByLabelText(/admin\.roles\.perm\.roles\.manage/)).not.toBeInTheDocument();
    fireEvent.click(perm);
    fireEvent.click(within(screen.getByRole('dialog')).getByText('common.save'));
    await waitFor(() => {
      expect(mocks.createRole).toHaveBeenCalledWith({
        name: 'Cassa',
        description: null,
        perms: ['bookings.manage'],
      });
    });
  });
});

describe('ruoli dai gruppi SSO', () => {
  beforeEach(() => {
    mocks.listRoles.mockReset().mockResolvedValue({ roles });
    mocks.groupRoles
      .mockReset()
      .mockResolvedValue({ mappings: [{ group: 'segreteria amministrativa', roleIds: [1] }] });
    mocks.setGroupRoles.mockReset().mockResolvedValue({ mappings: [] });
  });

  it("l'admin vede le mappature, ne aggiunge una e salva solo quelle complete", async () => {
    asAdmin();
    renderWithProviders(<RolesPanel />);
    const first = await screen.findByDisplayValue('segreteria amministrativa');
    expect(first).toBeInTheDocument();
    fireEvent.click(screen.getByText('admin.roles.group_add'));
    // Una riga nuova ma vuota non viene salvata.
    const groups = screen.getAllByLabelText('admin.roles.group_name');
    expect(groups).toHaveLength(2);
    fireEvent.change(groups[1], { target: { value: 'Direzione' } });
    const boxes = screen.getAllByLabelText('Biblioteca');
    fireEvent.click(boxes[1]);
    const saves = screen.getAllByText('common.save');
    fireEvent.click(saves[saves.length - 1]);
    await waitFor(() => {
      expect(mocks.setGroupRoles).toHaveBeenCalledWith([
        { group: 'segreteria amministrativa', roleIds: [1] },
        { group: 'Direzione', roleIds: [7] },
      ]);
    });
  });

  it('chi può solo assegnare non vede la sezione dei gruppi', async () => {
    asDelegate();
    renderWithProviders(<RolesPanel />);
    expect(await screen.findByText('Segreteria')).toBeInTheDocument();
    expect(screen.queryByText('admin.roles.groups_title')).not.toBeInTheDocument();
    expect(mocks.groupRoles).not.toHaveBeenCalled();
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
