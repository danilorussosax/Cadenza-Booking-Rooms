import { useTranslation } from 'react-i18next';
import { useAuthProviders } from '@/hooks/useAuthProviders';
import { Button } from '@/components/ui/button';

const GoogleLogo = () => (
  <svg viewBox="0 0 48 48" className="h-4 w-4" aria-hidden>
    <path
      fill="#4285F4"
      d="M45.12 24.5c0-1.56-.14-3.06-.4-4.5H24v8.51h11.84c-.51 2.75-2.06 5.08-4.39 6.64v5.52h7.11c4.16-3.83 6.56-9.47 6.56-16.17z"
    />
    <path
      fill="#34A853"
      d="M24 46c5.94 0 10.92-1.97 14.56-5.33l-7.11-5.52c-1.97 1.32-4.49 2.1-7.45 2.1-5.73 0-10.58-3.87-12.31-9.07H4.34v5.7C7.96 41.07 15.4 46 24 46z"
    />
    <path
      fill="#FBBC05"
      d="M11.69 28.18c-.44-1.32-.69-2.73-.69-4.18s.25-2.86.69-4.18v-5.7H4.34A21.98 21.98 0 0 0 2 24c0 3.55.85 6.91 2.34 9.88l7.35-5.7z"
    />
    <path
      fill="#EA4335"
      d="M24 10.75c3.23 0 6.13 1.11 8.41 3.29l6.31-6.31C34.91 4.18 29.93 2 24 2 15.4 2 7.96 6.93 4.34 14.12l7.35 5.7c1.73-5.2 6.58-9.07 12.31-9.07z"
    />
  </svg>
);

const MicrosoftLogo = () => (
  <svg viewBox="0 0 24 24" className="h-4 w-4" aria-hidden>
    <rect x="2" y="2" width="9.5" height="9.5" fill="#F25022" />
    <rect x="12.5" y="2" width="9.5" height="9.5" fill="#7FBA00" />
    <rect x="2" y="12.5" width="9.5" height="9.5" fill="#00A4EF" />
    <rect x="12.5" y="12.5" width="9.5" height="9.5" fill="#FFB900" />
  </svg>
);

/**
 * Pulsanti di accesso esterno per la registrazione, preceduti dal separatore
 * «oppure». Mostra solo i provider attivi; nessuno attivo → niente.
 */
export function OAuthButtons({ disabled }: { disabled?: boolean }) {
  const { t } = useTranslation();
  const providers = useAuthProviders();
  if (!providers.any) return null;
  return (
    <>
      <div className="relative py-1 text-center">
        <span className="absolute inset-x-0 top-1/2 -z-10 h-px bg-border" />
        <span className="bg-background px-3 text-xs uppercase tracking-wider text-muted-foreground">
          {t('common.or')}
        </span>
      </div>
      <div
        className={
          providers.google && providers.microsoft ? 'grid gap-2 sm:grid-cols-2' : 'grid gap-2'
        }
      >
        {providers.google && (
          <Button asChild variant="outline" disabled={disabled}>
            <a href="/api/auth/google">
              <GoogleLogo />
              <span>Google</span>
            </a>
          </Button>
        )}
        {providers.microsoft && (
          <Button asChild variant="outline" disabled={disabled}>
            <a href="/api/auth/microsoft">
              <MicrosoftLogo />
              <span>Microsoft</span>
            </a>
          </Button>
        )}
      </div>
    </>
  );
}
