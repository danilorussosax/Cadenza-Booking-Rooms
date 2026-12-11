import type { OAuthSettings } from '@/types';

export type SsoProvider = 'google' | 'microsoft';

/** L'URI di reindirizzamento che Cadenza usa per un provider su questo sito. */
export function defaultRedirectUri(provider: SsoProvider): string {
  return `${window.location.origin}/api/auth/${provider}/callback`;
}

/** Il provider ha le credenziali complete (il pulsante può comparire al login). */
export function providerConfigured(s: OAuthSettings, provider: SsoProvider): boolean {
  return provider === 'google'
    ? s.googleClientId.trim() !== '' && s.googleClientSecretSet
    : s.microsoftClientId.trim() !== '' && s.microsoftClientSecretSet;
}
