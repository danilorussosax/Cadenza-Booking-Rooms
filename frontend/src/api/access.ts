import { api } from '@/lib/api';

/** Risposta di GET /api/auth/permissions: i permessi dell'utente corrente. */
export interface MyPermissions {
  permissions: string[];
  /** L'utente ha permessi sensibili: gli serve il 2FA attivo. */
  twoFaRequired: boolean;
}

export interface PermissionInfo {
  perm: string;
  /** Si può inserire in un ruolo configurabile (roles.manage no). */
  grantable: boolean;
}

export interface AccessRole {
  id: number;
  key: string;
  name: string;
  description: string | null;
  isSystem: boolean;
  perms: string[];
  /** Utenti che hanno il ruolo (solo nell'elenco). */
  members: number;
}

export interface AccessRoleInput {
  name?: string;
  description?: string | null;
  perms?: string[];
}

export interface UserAccessRole {
  id: number;
  key: string;
  name: string;
}

export const accessApi = {
  myPermissions: () => api<MyPermissions>('/api/auth/permissions'),

  catalog: () => api<{ permissions: PermissionInfo[] }>('/api/admin/access/permissions'),

  listRoles: () => api<{ roles: AccessRole[] }>('/api/admin/access/roles'),

  createRole: (input: AccessRoleInput) =>
    api<{ role: AccessRole }>('/api/admin/access/roles', { method: 'POST', body: input }),

  updateRole: (id: number, input: AccessRoleInput) =>
    api<{ role: AccessRole }>(`/api/admin/access/roles/${id}`, { method: 'PUT', body: input }),

  deleteRole: (id: number) =>
    api<{ message: string }>(`/api/admin/access/roles/${id}`, { method: 'DELETE' }),

  userRoles: (userId: number) =>
    api<{ roles: UserAccessRole[] }>(`/api/users/${userId}/access-roles`),

  setUserRoles: (userId: number, roleIds: number[]) =>
    api<{ roles: UserAccessRole[] }>(`/api/users/${userId}/access-roles`, {
      method: 'PUT',
      body: { roleIds },
    }),
};
