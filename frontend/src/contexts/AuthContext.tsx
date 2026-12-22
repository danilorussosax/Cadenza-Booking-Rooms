import { useCallback, useEffect, useMemo, useState, useRef, type ReactNode } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { authApi } from '@/api/auth';
import { AuthContext, type AuthContextValue, type AuthState } from '@/contexts/auth';
import { tokenStore, userCache } from '@/lib/api';
import { goToPortal, googleLogin } from '@/lib/portal';
import type { User } from '@/types';
import {
  isAdminRole,
  isAdminUser,
  isApprovedUser,
  isProfileCompleteUser as profileComplete,
} from '@/lib/roles';

export function AuthProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient();
  const generation = useRef(0);
  const resetSessionCache = useCallback(() => {
    generation.current++;
    queryClient.clear();
    if ('caches' in window)
      void caches.delete('storage-v1').catch(() => {
        /* Browser storage can be unavailable. */
      });
  }, [queryClient]);
  const [state, setState] = useState<AuthState>(() => ({
    user: tokenStore.get() ? (userCache.get() as User | null) : null,
    loading: Boolean(tokenStore.get()),
  }));

  const refreshUser = useCallback(async () => {
    if (!tokenStore.get()) {
      setState({ user: null, loading: false });
      return null;
    }
    const version = tokenStore.version();
    const token = tokenStore.get();
    try {
      const { user } = await authApi.me();
      if (version !== tokenStore.version() || token !== tokenStore.get()) return null;
      userCache.set(user);
      setState({ user, loading: false });
      return user;
    } catch {
      if (version !== tokenStore.version() || token !== tokenStore.get()) return null;
      // Keep credentials for retry after a transient outage; do not trust cached identity.
      userCache.clear();
      setState({ user: null, loading: false });
      return null;
    }
  }, []);

  useEffect(() => {
    if ('caches' in window)
      void caches.delete('storage-v1').catch(() => {
        /* Browser storage can be unavailable. */
      });
    void refreshUser();
  }, [refreshUser]);

  const loginWithCredentials = useCallback<AuthContextValue['loginWithCredentials']>(
    async (email, password) => {
      googleLogin.clear();
      const attempt = ++generation.current;
      const res = await authApi.login(email, password);
      if (attempt !== generation.current) throw new Error('Sessione cambiata');
      // Backend ritorna { needsTwoFa, tempToken } se l'utente ha il 2FA
      // attivo: NON popoliamo lo stato finché non completiamo lo step 2.
      if ('needsTwoFa' in res) {
        return {
          kind: 'twofa',
          tempToken: res.tempToken,
          sentTo: res.sentTo,
          expiresInMinutes: res.expiresInMinutes,
        };
      }
      resetSessionCache();
      tokenStore.set(res.token);
      userCache.set(res.user);
      setState({ user: res.user, loading: false });
      return { kind: 'ok', user: res.user };
    },
    [resetSessionCache],
  );

  const completeTwoFaLogin = useCallback<AuthContextValue['completeTwoFaLogin']>(
    async (tempToken, payload) => {
      const attempt = ++generation.current;
      const { token, user } = await authApi.twoFaLoginVerify(tempToken, payload);
      if (attempt !== generation.current) throw new Error('Sessione cambiata');
      resetSessionCache();
      tokenStore.set(token);
      userCache.set(user);
      setState({ user, loading: false });
      return user;
    },
    [resetSessionCache],
  );

  const registerAccount = useCallback<AuthContextValue['registerAccount']>(
    async (payload) => {
      googleLogin.clear();
      const attempt = ++generation.current;
      const { token, user } = await authApi.register(payload);
      if (attempt !== generation.current) throw new Error('Sessione cambiata');
      resetSessionCache();
      tokenStore.set(token);
      userCache.set(user);
      setState({ user, loading: false });
      return user;
    },
    [resetSessionCache],
  );

  const setSessionToken = useCallback(
    async (token: string) => {
      resetSessionCache();
      tokenStore.set(token);
      userCache.clear();
      const version = tokenStore.version();
      setState({ user: null, loading: true });
      try {
        const { user } = await authApi.me();
        if (version !== tokenStore.version() || token !== tokenStore.get())
          throw new Error('Sessione cambiata');
        userCache.set(user);
        setState({ user, loading: false });
        return user;
      } catch (error) {
        if (version === tokenStore.version()) setState({ user: null, loading: false });
        throw error;
      }
    },
    [resetSessionCache],
  );

  const updateUser = useCallback((updates: Partial<User>) => {
    setState((s) => {
      if (!s.user) return s;
      const merged = { ...s.user, ...updates };
      userCache.set(merged);
      return { ...s, user: merged };
    });
  }, []);

  const logout = useCallback<AuthContextValue['logout']>(
    (options) => {
      // Best-effort POST /api/auth/logout: bumpa tokenVersion lato server
      // così altri device dell'utente vengono kickati. Non aspettiamo:
      // l'effetto locale (clear + setState null) deve essere immediato anche
      // se il server è offline.
      authApi.logout().catch(() => {
        /* ignora — pulizia locale comunque */
      });
      resetSessionCache();
      tokenStore.clear();
      const toPortal = googleLogin.active() && !options?.stay;
      googleLogin.clear();
      // Verso il portale resta l'attesa, così non lampeggia la pagina di login.
      setState({ user: null, loading: toPortal });
      if (toPortal) goToPortal();
      return toPortal;
    },
    [resetSessionCache],
  );

  // Tasto Indietro dal portale: la pagina ripristinata dal browser non deve restare in attesa.
  useEffect(() => {
    const handler = (event: PageTransitionEvent) => {
      if (event.persisted && !tokenStore.get()) setState({ user: null, loading: false });
    };
    window.addEventListener('pageshow', handler);
    return () => window.removeEventListener('pageshow', handler);
  }, []);

  // Listener globale per eventi 'auth:expired' emessi da lib/api.ts su 401:
  // forza il logout locale (no API call: il token è già invalido lato server)
  // così l'utente viene rediretto al /login senza dover attendere
  // un'interazione esplicita con il bottone "Esci".
  useEffect(() => {
    const handler = () => {
      resetSessionCache();
      tokenStore.clear();
      setState({ user: null, loading: false });
    };
    const storageHandler = (event: StorageEvent) => {
      if (event.key !== 'conservatory_token' && event.key !== null) return;
      tokenStore.invalidateRequests();
      resetSessionCache();
      setState({ user: null, loading: Boolean(tokenStore.get()) });
      void refreshUser();
    };
    window.addEventListener('storage', storageHandler);
    window.addEventListener('auth:expired', handler);
    return () => {
      window.removeEventListener('auth:expired', handler);
      window.removeEventListener('storage', storageHandler);
    };
  }, [resetSessionCache, refreshUser]);

  // Sincronizza Sentry user scope quando cambia l'utente loggato. L'id reale
  // viene anonimizzato via SHA-256 dentro setSentryUser. No-op senza DSN.
  useEffect(() => {
    void import('@/lib/sentry').then(({ setSentryUser }) => {
      setSentryUser(state.user ? { id: state.user.id, role: state.user.role } : null);
    });
  }, [state.user]);

  const value = useMemo<AuthContextValue>(
    () => ({
      ...state,
      isAuthenticated: Boolean(state.user),
      isProfileComplete: profileComplete(state.user),
      isApproved: isApprovedUser(state.user),
      isPendingApproval: state.user?.status === 'pending' && profileComplete(state.user),
      // Come requireRole del server: il ruolo admin conta solo se l'account è approvato.
      hasRole: (...roles) =>
        Boolean(
          state.user &&
          roles.includes(state.user.role) &&
          (!isAdminRole(state.user.role) || isAdminUser(state.user)),
        ),
      loginWithCredentials,
      completeTwoFaLogin,
      registerAccount,
      setSessionToken,
      refreshUser,
      updateUser,
      logout,
    }),
    [
      state,
      loginWithCredentials,
      completeTwoFaLogin,
      registerAccount,
      setSessionToken,
      refreshUser,
      updateUser,
      logout,
    ],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}
