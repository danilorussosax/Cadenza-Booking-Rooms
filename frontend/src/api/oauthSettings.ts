import { api } from '@/lib/api';
import type { OAuthSettings } from '@/types';

export interface UpsertOAuthSettings {
  googleEnabled?: boolean;
  googleClientId?: string;
  /** Assente = non modificare il secret salvato. */
  googleClientSecret?: string;
  googleCallbackUrl?: string;
  microsoftEnabled?: boolean;
  microsoftClientId?: string;
  microsoftClientSecret?: string;
  microsoftCallbackUrl?: string;
  microsoftTenant?: string;
  /** CSV o array; backend normalizza (lowercase, trim, dedup). Stringa vuota = rimuovi restrizione. */
  allowedEmailDomains?: string | string[];
  /** Ruolo dai gruppi M365: aggiunge lo scope GroupMember.Read.All dal prossimo login. */
  groupGateEnabled?: boolean;
  groupStudenti?: string;
  groupDocenti?: string;
  groupAmministrazione?: string;
  groupDirezione?: string;
}

export const oauthSettingsApi = {
  get: () => api<{ settings: OAuthSettings }>('/api/admin/oauth-settings'),
  update: (payload: UpsertOAuthSettings) =>
    api<{ settings: OAuthSettings; restartRequired: boolean }>('/api/admin/oauth-settings', {
      method: 'PUT',
      body: payload,
    }),
};
