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
  /** Chiave JSON dell'account di servizio; stringa vuota = rimuovi; assente = non modificare. */
  googleGroupsKey?: string;
  googleGroupsAdminEmail?: string;
}

export interface GoogleGroupsCheck {
  ok: boolean;
  groups: string[];
  /** false se nessuna regola nomina un gruppo: i gruppi non sono stati letti. */
  groupsChecked: boolean;
  /** Unità organizzativa letta (es. "/Docenti/Fiati"); vuota se orgUnitOk è false. */
  orgUnitOk: boolean;
  orgUnit: string;
}

export const oauthSettingsApi = {
  checkGoogleGroups: (email: string) =>
    api<GoogleGroupsCheck>('/api/admin/oauth-settings/google-groups-check', {
      method: 'POST',
      body: { email },
    }),
  get: () => api<{ settings: OAuthSettings }>('/api/admin/oauth-settings'),
  update: (payload: UpsertOAuthSettings) =>
    api<{ settings: OAuthSettings; restartRequired: boolean }>('/api/admin/oauth-settings', {
      method: 'PUT',
      body: payload,
    }),
};
