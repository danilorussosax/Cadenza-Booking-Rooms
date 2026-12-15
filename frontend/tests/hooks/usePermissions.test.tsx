import { describe, it, expect, vi, beforeEach } from 'vitest';
import { renderHook, waitFor } from '@testing-library/react';
import { AllProviders } from '../test-utils';
import { usePermissions } from '@/hooks/usePermissions';

const mocks = vi.hoisted(() => ({
  auth: {} as Record<string, unknown>,
  myPermissions: vi.fn(),
}));

vi.mock('@/contexts/auth', () => ({ useAuth: () => mocks.auth }));
vi.mock('@/api/access', () => ({ accessApi: { myPermissions: mocks.myPermissions } }));

const wrapper = ({ children }: { children: React.ReactNode }) => (
  <AllProviders>{children}</AllProviders>
);

const authFor = (role: string, status = 'approved') => ({
  user: { id: 7, role, status },
  isAuthenticated: true,
  isApproved: status === 'approved',
});

describe('usePermissions', () => {
  beforeEach(() => {
    mocks.myPermissions.mockReset();
  });

  it("l'admin approvato ha ogni permesso senza chiedere nulla al server", () => {
    mocks.auth = authFor('admin');
    const { result } = renderHook(() => usePermissions(), { wrapper });
    expect(result.current.loading).toBe(false);
    expect(result.current.can('roles.manage')).toBe(true);
    expect(result.current.can('settings.system')).toBe(true);
    expect(result.current.twoFaRequired).toBe(true);
    expect(mocks.myPermissions).not.toHaveBeenCalled();
  });

  it("un admin in attesa non ha i poteri dell'admin", async () => {
    mocks.auth = authFor('admin', 'pending');
    const { result } = renderHook(() => usePermissions(), { wrapper });
    expect(result.current.can('users.manage')).toBe(false);
    expect(result.current.loading).toBe(false);
    expect(mocks.myPermissions).not.toHaveBeenCalled();
  });

  it('per gli altri legge i permessi dal server e aspetta la risposta', async () => {
    mocks.auth = authFor('docente');
    mocks.myPermissions.mockResolvedValue({
      permissions: ['bookings.manage', 'users.manage'],
      twoFaRequired: true,
    });
    const { result } = renderHook(() => usePermissions(), { wrapper });
    expect(result.current.loading).toBe(true);
    expect(result.current.can('users.manage')).toBe(false);
    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });
    expect(result.current.can('users.manage')).toBe(true);
    expect(result.current.can('bookings.manage')).toBe(true);
    expect(result.current.can('settings.system')).toBe(false);
    expect(result.current.canAny('settings.system', 'users.manage')).toBe(true);
    expect(result.current.canAny('settings.system', 'roles.manage')).toBe(false);
    expect(result.current.twoFaRequired).toBe(true);
  });

  it('uno studente senza ruoli non ha permessi e non gli serve il 2FA', async () => {
    mocks.auth = authFor('studente');
    mocks.myPermissions.mockResolvedValue({ permissions: [], twoFaRequired: false });
    const { result } = renderHook(() => usePermissions(), { wrapper });
    await waitFor(() => {
      expect(result.current.loading).toBe(false);
    });
    expect(result.current.can('bookings.manage')).toBe(false);
    expect(result.current.twoFaRequired).toBe(false);
  });
});
