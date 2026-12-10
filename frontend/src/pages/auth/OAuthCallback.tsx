import { useEffect, useMemo, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { motion } from 'framer-motion';
import { LoaderCircle, ShieldAlert } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useAuth } from '@/contexts/auth';
import { httpErrorMessage } from '@/lib/api';
import { Button } from '@/components/ui/button';
import { isAdminUser } from '@/lib/roles';

export default function OAuthCallback() {
  // Il token arriva nel fragment (#token=...) per non finire in log/Referer/history.
  // Manteniamo la lettura da query string come fallback per backward compat
  // con eventuali link esterni vecchi.
  const [params] = useSearchParams();
  const hashParams = useMemo(() => new URLSearchParams(window.location.hash.replace(/^#/, '')), []);
  const navigate = useNavigate();
  const { setSessionToken } = useAuth();
  const { t } = useTranslation();
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    // Utente con la 2FA attiva: il server ha mandato il codice e restituisce
    // il tempToken pre-2FA. Si completa nella pagina di login, al passaggio
    // del codice, come dopo la password.
    const tempToken = hashParams.get('tempToken');
    if (hashParams.get('twoFa') === '1' && tempToken) {
      window.history.replaceState(null, '', window.location.pathname);
      const returnTo = sessionStorage.getItem('oauthReturnTo');
      sessionStorage.removeItem('oauthReturnTo');
      const from = returnTo && /^\/(?![/\\])/.test(returnTo) ? { pathname: returnTo } : undefined;
      void navigate('/login', {
        replace: true,
        state: {
          from,
          twoFa: {
            tempToken,
            sentTo: hashParams.get('sentTo') ?? '',
            expiresInMinutes: Number(hashParams.get('expiresInMinutes')) || 10,
          },
        },
      });
      return;
    }

    const token = hashParams.get('token') ?? params.get('token');
    const needsProfile = (hashParams.get('needsProfile') ?? params.get('needsProfile')) === 'true';

    // Pulisci il fragment dalla URL per evitare che resti in history/back
    if (hashParams.get('token')) {
      window.history.replaceState(null, '', window.location.pathname);
    }

    if (!token) {
      setError(t('auth.oauth_callback.missing_token'));
      return;
    }

    let cancelled = false;
    setSessionToken(token)
      .then((user) => {
        if (cancelled) return;
        const profileComplete =
          isAdminUser(user) ||
          (Boolean(user.courseId) && (user.role !== 'studente' || Boolean(user.matricola)));
        const approved = isAdminUser(user) || user.status === 'approved';
        const returnTo = sessionStorage.getItem('oauthReturnTo');
        sessionStorage.removeItem('oauthReturnTo');
        let dest = returnTo && /^\/(?![/\\])/.test(returnTo) ? returnTo : '/dashboard';
        if (needsProfile || !profileComplete) dest = '/complete-profile';
        else if (!approved) dest = '/pending-approval';
        void navigate(dest, { replace: true });
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(httpErrorMessage(err));
      });

    return () => {
      cancelled = true;
    };
  }, [params, hashParams, navigate, setSessionToken, t]);

  return (
    <div className="flex min-h-dvh items-center justify-center bg-background px-4">
      <motion.div
        initial={{ opacity: 0, y: 12 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.35 }}
        className="w-full max-w-sm rounded-xl border bg-card p-8 text-center shadow-xs"
      >
        {error ? (
          <>
            <ShieldAlert className="mx-auto mb-4 h-8 w-8 text-destructive" />
            <h1 className="mb-2 font-display text-xl font-medium">
              {t('auth.oauth_callback.error_title')}
            </h1>
            <p className="mb-5 text-sm text-muted-foreground">{error}</p>
            <Button
              onClick={() => {
                void navigate('/login', { replace: true });
              }}
              className="w-full"
            >
              {t('auth.oauth_callback.back_to_login')}
            </Button>
          </>
        ) : (
          <>
            <LoaderCircle className="mx-auto mb-4 h-8 w-8 animate-spin text-primary" />
            <h1 className="mb-1 font-display text-xl font-medium">
              {t('auth.oauth_callback.title')}
            </h1>
            <p className="text-sm text-muted-foreground">{t('auth.oauth_callback.subtitle')}</p>
          </>
        )}
      </motion.div>
    </div>
  );
}
