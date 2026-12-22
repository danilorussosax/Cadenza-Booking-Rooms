import { api } from '@/lib/api';

/** Accessi esterni attivi e configurati per l'istituto (GET /api/auth/providers). */
export interface AuthProviders {
  google: boolean;
  microsoft: boolean;
  /** L'istituto ha un portale dei servizi (PORTAL_URL). */
  portal?: boolean;
}

export const authProvidersApi = {
  get: () => api<AuthProviders>('/api/auth/providers'),
};
