import { useQuery } from '@tanstack/react-query';
import { authProvidersApi, type AuthProviders } from '@/api/authProviders';
import { qk } from '@/lib/queryKeys';

const NONE: AuthProviders = { google: false, microsoft: false };

/**
 * Provider di accesso esterno da mostrare al login e alla registrazione.
 * Finché la risposta non arriva (o se fallisce) non mostra nessun pulsante:
 * meglio nessun pulsante che uno che porta a «accesso non disponibile».
 */
export function useAuthProviders(): AuthProviders & { any: boolean } {
  const { data } = useQuery({
    queryKey: qk.auth.providers(),
    queryFn: () => authProvidersApi.get(),
    staleTime: 60_000,
    retry: false,
  });
  const p = data ?? NONE;
  return { ...p, any: p.google || p.microsoft };
}
