import { useEffect, useRef, useState } from 'react';
import { Link, useLocation, useNavigate } from 'react-router-dom';
import { useForm } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { z } from 'zod';
import { AnimatePresence, motion } from 'framer-motion';
import {
  ArrowLeft,
  ArrowRight,
  Eye,
  EyeOff,
  LoaderCircle,
  LogIn,
  ShieldCheck,
  UserPlus,
} from 'lucide-react';
import { googleLogin, PORTAL_URL } from '@/lib/portal';
import { useAuth } from '@/contexts/auth';
import { useAppIcon } from '@/hooks/useAppIcon';
import type { User } from '@/types';
import { httpErrorMessage, HttpError } from '@/lib/api';
import { passwordResetApi } from '@/api/passwordReset';
import { toast } from 'sonner';
import { AuthLayout } from '@/components/layout/AuthLayout';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { FieldError } from '@/components/ui/field-error';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { useTranslation } from 'react-i18next';
import { useAuthProviders } from '@/hooks/useAuthProviders';
import { isApprovedUser, isProfileCompleteUser } from '@/lib/roles';
import { AppIconImg } from '@/components/brand/AppIconImg';

const schema = z.object({
  email: z.email('email_required'),
  password: z.string().min(1, 'password_required'),
});
type FormValues = z.infer<typeof schema>;

function translateValidationKey(t: (k: string) => string, key?: string) {
  if (!key) return undefined;
  return t(`auth.validation.${key}`);
}

type Mode = 'choices' | 'email' | 'twofa';

export default function Login() {
  const location = useLocation();
  // Login OAuth con la 2FA attiva: OAuthCallback arriva qui con il tempToken
  // e si parte direttamente dal passaggio del codice.
  const oauthTwoFa =
    (
      location.state as {
        twoFa?: { tempToken: string; sentTo: string; expiresInMinutes: number };
      } | null
    )?.twoFa ?? null;
  const [mode, setMode] = useState<Mode>(oauthTwoFa ? 'twofa' : 'choices');
  const { loginWithCredentials, completeTwoFaLogin } = useAuth();
  const navigate = useNavigate();
  const { t } = useTranslation();
  const [showPassword, setShowPassword] = useState(false);
  const [serverError, setServerError] = useState<string | null>(null);
  // Code dell'ultimo errore di login: usato per mostrare un CTA dedicato
  // quando l'utente non ha ancora impostato la password (importato da
  // Isidata o altro sistema esterno).
  const [serverErrorCode, setServerErrorCode] = useState<string | null>(null);
  const [resendingSetup, setResendingSetup] = useState(false);
  // Step 2 del login con 2FA: salviamo tempToken + info email in stato locale.
  const [twoFa, setTwoFa] = useState<{
    tempToken: string;
    sentTo: string;
    expiresInMinutes: number;
  } | null>(oauthTwoFa);
  const [twoFaCode, setTwoFaCode] = useState('');
  const [twoFaUseRecovery, setTwoFaUseRecovery] = useState(false);
  const [twoFaSubmitting, setTwoFaSubmitting] = useState(false);
  const [twoFaResending, setTwoFaResending] = useState(false);
  const appIcon = useAppIcon();

  const {
    register,
    handleSubmit,
    watch,
    formState: { errors, isSubmitting },
  } = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: { email: '', password: '' },
  });
  const currentEmail = watch('email');

  // Accesso diretto dalla pagina dei servizi: `?sso=google` (o `m365`) va subito
  // al provider senza mostrare il form; se la sessione è già attiva il login si
  // completa da solo. In caso di errore si torna a /login senza `sso`: niente cicli.
  const ssoParam = new URLSearchParams(location.search).get('sso');
  const ssoMode = ssoParam === 'google' || ssoParam === 'm365' ? ssoParam : null;
  const ssoFired = useRef(false);
  useEffect(() => {
    const params = new URLSearchParams(location.search);
    if (params.get('error') === 'twofa_send_failed')
      setServerError(t('errors.code.TWO_FA_SEND_FAILED'));
    else if (params.get('error') === 'oauth_email_untrusted')
      setServerError(t('errors.code.OAUTH_EMAIL_UNTRUSTED'));
    else if (params.has('error'))
      setServerError(params.get('message') ?? t('auth.oauth_callback.error_title'));
  }, [location.search, t]);
  useEffect(() => {
    if (ssoMode && !ssoFired.current) {
      ssoFired.current = true;
      if (ssoMode === 'google') googleLogin.start();
      else googleLogin.clear();
      window.location.href =
        ssoMode === 'google' ? '/api/auth/google?portale=1' : '/api/auth/microsoft';
    }
  }, [ssoMode]);

  const rememberOAuthReturn = () => {
    const from = (location.state as { from?: { pathname?: string } } | null)?.from?.pathname;
    if (from && /^\/(?![/\\])/.test(from)) sessionStorage.setItem('oauthReturnTo', from);
    else sessionStorage.removeItem('oauthReturnTo');
  };

  const proceedAfterLogin = (user: User) => {
    const rawRedirect =
      (location.state as { from?: { pathname?: string } } | null)?.from?.pathname ?? null;
    // Solo path relativi same-origin (`/foo`, non `//evil.com` né URL assoluti):
    // evita open redirect se lo state arriva da una navigazione manipolata.
    const redirectTo = rawRedirect && /^\/(?!\/)/.test(rawRedirect) ? rawRedirect : null;
    const profileComplete = isProfileCompleteUser(user);
    const approved = isApprovedUser(user);
    let dest = '/dashboard';
    if (!profileComplete) dest = '/complete-profile';
    else if (!approved) dest = '/pending-approval';
    void navigate(redirectTo ?? dest, { replace: true });
  };

  const onSubmit = async (values: FormValues) => {
    setServerError(null);
    setServerErrorCode(null);
    try {
      const result = await loginWithCredentials(values.email, values.password);
      if (result.kind === 'twofa') {
        setTwoFa({
          tempToken: result.tempToken,
          sentTo: result.sentTo,
          expiresInMinutes: result.expiresInMinutes,
        });
        setTwoFaCode('');
        setTwoFaUseRecovery(false);
        setMode('twofa');
        return;
      }
      proceedAfterLogin(result.user);
    } catch (err) {
      setServerError(httpErrorMessage(err));
      if (err instanceof HttpError) {
        const code = err.payload.code;
        if (code === 'PASSWORD_NOT_SET' || code === 'OAUTH_ONLY') {
          setServerErrorCode(code);
        }
      }
    }
  };

  // Re-invio self-service del magic-link "imposta password" per utenti
  // importati che hanno perso la mail di benvenuto. Riusa l'endpoint
  // pubblico /auth/forgot-password (anti-enumeration: risponde sempre OK).
  const resendSetupLink = async (email: string) => {
    if (!email) return;
    setResendingSetup(true);
    try {
      await passwordResetApi.forgot(email);
      toast.success(t('auth.login.setup_link_resent'));
    } catch (err) {
      toast.error(httpErrorMessage(err));
    } finally {
      setResendingSetup(false);
    }
  };

  const handleTwoFaResend = async () => {
    if (!twoFa) return;
    setTwoFaResending(true);
    setServerError(null);
    try {
      const { authApi } = await import('@/api/auth');
      const res = await authApi.twoFaResend(twoFa.tempToken);
      setTwoFa({ ...twoFa, sentTo: res.sentTo, expiresInMinutes: res.expiresInMinutes });
    } catch (err) {
      setServerError(httpErrorMessage(err));
    } finally {
      setTwoFaResending(false);
    }
  };

  const onSubmitTwoFa = async (e: React.SyntheticEvent) => {
    e.preventDefault();
    if (!twoFa) return;
    setServerError(null);
    setTwoFaSubmitting(true);
    try {
      const trimmed = twoFaCode.trim();
      const payload = twoFaUseRecovery ? { recoveryCode: trimmed } : { code: trimmed };
      const user = await completeTwoFaLogin(twoFa.tempToken, payload);
      setTwoFa(null);
      setMode('email');
      proceedAfterLogin(user);
    } catch (err) {
      setServerError(httpErrorMessage(err));
    } finally {
      setTwoFaSubmitting(false);
    }
  };

  // SSO silente in corso: schermata minima, niente form (si sta per navigare al provider).
  if (ssoMode) {
    return (
      <div className="flex min-h-dvh w-full flex-col items-center justify-center gap-4 px-4 text-center">
        <LoaderCircle className="h-7 w-7 animate-spin text-muted-foreground" />
        <p className="text-sm text-muted-foreground">
          {t('auth.login.institutional_provider', {
            provider: ssoMode === 'google' ? 'Google' : 'Microsoft',
          })}
          …
        </p>
      </div>
    );
  }

  // Layout adottato da /complete-profile: AuthLayout split-panel (brand a sx,
  // form a dx). Le 3 viste (choices/email/2FA) restano come motion children
  // dentro lo stesso slot. Il pannello form ha sfondo immagine sfocato
  // (sfondo.png) con overlay theme-aware per garantire leggibilità.
  return (
    <AuthLayout formBgImage="/assets/sfondo.png">
      {/* Brand block sopra le 3 viste: logo Cadenza + nome + tagline.
          Persistente: presente in choices/email/twofa per coerenza.
          Centrato orizzontalmente sul pannello form. */}
      <div className="mb-7 flex items-center justify-center gap-3">
        <AppIconImg src={appIcon} alt="" className="h-12 w-12 shrink-0 rounded-lg object-contain" />
        <div className="flex flex-col leading-tight">
          <span className="font-display text-2xl font-black tracking-tight text-primary">
            {t('app.name')}
          </span>
          <span className="text-sm text-muted-foreground">{t('app.tagline')}</span>
        </div>
      </div>

      {mode === 'choices' && serverError && (
        <p role="alert" className="mb-4 text-sm text-destructive">
          {serverError}
        </p>
      )}
      <AnimatePresence mode="wait" initial={false}>
        {mode === 'choices' && (
          <ChoicesView
            key="choices"
            rememberOAuthReturn={rememberOAuthReturn}
            onUseEmail={() => {
              setMode('email');
              setServerError(null);
            }}
          />
        )}
        {mode === 'email' && (
          <EmailView
            key="email"
            onBack={() => {
              setMode('choices');
            }}
            register={register}
            handleSubmit={handleSubmit(onSubmit)}
            errors={errors}
            isSubmitting={isSubmitting}
            serverError={serverError}
            serverErrorCode={serverErrorCode}
            currentEmail={currentEmail}
            onResendSetupLink={(email) => {
              void resendSetupLink(email);
            }}
            resendingSetup={resendingSetup}
            showPassword={showPassword}
            onTogglePassword={() => {
              setShowPassword((s) => !s);
            }}
          />
        )}
        {mode === 'twofa' && twoFa && (
          <TwoFaView
            key="twofa"
            code={twoFaCode}
            onCodeChange={setTwoFaCode}
            useRecovery={twoFaUseRecovery}
            onToggleRecovery={() => {
              setTwoFaUseRecovery((v) => !v);
              setTwoFaCode('');
            }}
            submitting={twoFaSubmitting}
            serverError={serverError}
            sentTo={twoFa.sentTo}
            expiresInMinutes={twoFa.expiresInMinutes}
            resending={twoFaResending}
            onResend={() => {
              void handleTwoFaResend();
            }}
            onSubmit={onSubmitTwoFa}
            onCancel={() => {
              setTwoFa(null);
              setTwoFaCode('');
              setMode('email');
              setServerError(null);
            }}
          />
        )}
      </AnimatePresence>
    </AuthLayout>
  );
}

// ============================================================
// Choices view (OAuth + email/registrati)
//   Layout coerente con /complete-profile: titolo left-aligned,
//   sottotitolo muted, niente "shield hero" (il pannello di sx
//   già fornisce l'identità visiva del Conservatorio).
// ============================================================
function ChoicesView({
  onUseEmail,
  rememberOAuthReturn,
}: {
  onUseEmail: () => void;
  rememberOAuthReturn: () => void;
}) {
  const { t } = useTranslation();
  const providers = useAuthProviders();
  return (
    <motion.div
      initial={{ opacity: 0, x: -8 }}
      animate={{ opacity: 1, x: 0 }}
      exit={{ opacity: 0, x: 8 }}
      transition={{ duration: 0.2 }}
      className="space-y-6"
    >
      <div className="space-y-2">
        <h2 className="font-display text-3xl font-medium tracking-tight">
          {t('auth.login.title_choices')}
        </h2>
        <p className="text-sm text-muted-foreground">{t('auth.login.subtitle_choices')}</p>
      </div>

      {providers.any ? (
        <>
          {/* Accesso istituzionale in evidenza: solo i provider attivi e
              configurati dall'admin. Con un solo provider il testo non lo
              nomina (l'icona basta); con entrambi lo aggiunge per distinguerli. */}
          <div className="space-y-2">
            {providers.google && (
              <Button asChild className="h-11 w-full justify-center">
                <a
                  href="/api/auth/google"
                  onClick={() => {
                    googleLogin.start();
                    rememberOAuthReturn();
                  }}
                >
                  <ProviderBadge>
                    <GoogleIcon />
                  </ProviderBadge>
                  <span>
                    {providers.microsoft
                      ? t('auth.login.institutional_provider', { provider: 'Google' })
                      : t('auth.login.institutional')}
                  </span>
                </a>
              </Button>
            )}
            {providers.microsoft && (
              <Button asChild className="h-11 w-full justify-center">
                <a
                  href="/api/auth/microsoft"
                  onClick={() => {
                    googleLogin.clear();
                    rememberOAuthReturn();
                  }}
                >
                  <ProviderBadge>
                    <MicrosoftIcon />
                  </ProviderBadge>
                  <span>
                    {providers.google
                      ? t('auth.login.institutional_provider', { provider: 'Microsoft' })
                      : t('auth.login.institutional')}
                  </span>
                </a>
              </Button>
            )}
          </div>

          {/* Email e registrazione: secondari, per chi non ha l'account d'istituto */}
          <div className="space-y-1.5 text-center text-sm">
            <p className="text-muted-foreground">{t('auth.login.no_institutional_account')}</p>
            <p className="flex items-center justify-center gap-3">
              <button
                type="button"
                onClick={onUseEmail}
                className="inline-flex items-center gap-1.5 font-medium underline-offset-4 hover:underline"
              >
                <LogIn className="h-3.5 w-3.5" />
                {t('auth.login.use_email')}
              </button>
              <span aria-hidden className="text-muted-foreground">
                ·
              </span>
              <Link
                to="/register"
                className="inline-flex items-center gap-1.5 font-medium underline-offset-4 hover:underline"
              >
                <UserPlus className="h-3.5 w-3.5" />
                {t('auth.login.register')}
              </Link>
            </p>
          </div>
        </>
      ) : (
        /* Nessun accesso esterno: email e registrazione restano i tasti principali */
        <div className="grid grid-cols-2 gap-2">
          <Button variant="outline" className="h-11" onClick={onUseEmail}>
            <LogIn className="h-4 w-4" />
            <span>{t('auth.login.use_email')}</span>
          </Button>
          <Button asChild className="h-11">
            <Link to="/register">
              <UserPlus className="h-4 w-4" />
              <span>{t('auth.login.register')}</span>
            </Link>
          </Button>
        </div>
      )}

      {/* Link al portale dei servizi (landing che sceglie l'app) */}
      {providers.portal && (
        <p className="pt-1 text-center text-sm">
          <a
            href={PORTAL_URL}
            className="inline-flex items-center gap-1.5 font-medium text-muted-foreground underline-offset-4 transition-colors hover:text-foreground hover:underline"
          >
            <ArrowLeft className="h-3.5 w-3.5" />
            {t('auth.login.back_to_portal', { defaultValue: 'Torna al portale dei servizi' })}
          </a>
        </p>
      )}
    </motion.div>
  );
}

// ============================================================
// Email/password form view
// ============================================================
interface EmailViewProps {
  onBack: () => void;
  register: ReturnType<typeof useForm<FormValues>>['register'];
  handleSubmit: () => void;
  errors: ReturnType<typeof useForm<FormValues>>['formState']['errors'];
  isSubmitting: boolean;
  serverError: string | null;
  serverErrorCode: string | null;
  currentEmail: string;
  onResendSetupLink: (email: string) => void;
  resendingSetup: boolean;
  showPassword: boolean;
  onTogglePassword: () => void;
}

function EmailView({
  onBack,
  register,
  handleSubmit,
  errors,
  isSubmitting,
  serverError,
  serverErrorCode,
  currentEmail,
  onResendSetupLink,
  resendingSetup,
  showPassword,
  onTogglePassword,
}: EmailViewProps) {
  const { t } = useTranslation();
  return (
    <motion.form
      key="email"
      onSubmit={(e) => {
        e.preventDefault();
        handleSubmit();
      }}
      initial={{ opacity: 0, x: 8 }}
      animate={{ opacity: 1, x: 0 }}
      exit={{ opacity: 0, x: -8 }}
      transition={{ duration: 0.2 }}
      className="space-y-5"
      noValidate
    >
      <button
        type="button"
        onClick={onBack}
        className="inline-flex items-center gap-1.5 text-xs text-muted-foreground transition-colors hover:text-foreground"
      >
        <ArrowLeft className="h-3.5 w-3.5" />
        {t('auth.login.back_to_options')}
      </button>

      <div className="space-y-2">
        <h2 className="font-display text-3xl font-medium tracking-tight">
          {t('auth.login.title')}
        </h2>
        <p className="text-sm text-muted-foreground">{t('auth.login.subtitle')}</p>
      </div>

      {serverError && (
        <Alert variant={serverErrorCode === 'PASSWORD_NOT_SET' ? 'default' : 'destructive'}>
          <AlertDescription className="space-y-2">
            <p>{serverError}</p>
            {/* CTA self-service: l'utente importato che ha perso la mail di
                benvenuto chiede un nuovo magic-link senza passare per la
                Segreteria. Riusa l'endpoint /api/auth/forgot-password
                (anti-enumeration: risponde sempre OK). */}
            {serverErrorCode === 'PASSWORD_NOT_SET' && currentEmail && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={resendingSetup}
                onClick={() => onResendSetupLink(currentEmail)}
              >
                {resendingSetup ? (
                  <LoaderCircle className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <span>{t('auth.login.resend_setup_link')}</span>
                )}
              </Button>
            )}
          </AlertDescription>
        </Alert>
      )}

      <div className="space-y-2">
        <Label htmlFor="email">{t('auth.fields.email')}</Label>
        <Input
          id="email"
          type="email"
          autoComplete="email"
          autoFocus
          placeholder={t('auth.fields.email_placeholder')}
          aria-invalid={!!errors.email}
          aria-describedby={errors.email ? 'email-error' : undefined}
          {...register('email')}
        />
        <FieldError id="email-error">
          {errors.email && translateValidationKey(t, errors.email.message)}
        </FieldError>
      </div>

      <div className="space-y-2">
        <div className="flex items-center justify-between">
          <Label htmlFor="password">{t('auth.fields.password')}</Label>
          <button
            type="button"
            tabIndex={-1}
            onClick={onTogglePassword}
            className="text-xs text-muted-foreground transition-colors hover:text-foreground"
          >
            {showPassword ? (
              <span className="inline-flex items-center gap-1">
                <EyeOff className="h-3.5 w-3.5" /> {t('common.hide')}
              </span>
            ) : (
              <span className="inline-flex items-center gap-1">
                <Eye className="h-3.5 w-3.5" /> {t('common.show')}
              </span>
            )}
          </button>
        </div>
        <Input
          id="password"
          type={showPassword ? 'text' : 'password'}
          autoComplete="current-password"
          placeholder="••••••••"
          aria-invalid={!!errors.password}
          aria-describedby={errors.password ? 'password-error' : undefined}
          {...register('password')}
        />
        <FieldError id="password-error">
          {errors.password && translateValidationKey(t, errors.password.message)}
        </FieldError>
      </div>

      <Button type="submit" size="lg" className="w-full" disabled={isSubmitting}>
        {isSubmitting ? (
          <LoaderCircle className="h-4 w-4 animate-spin" />
        ) : (
          <>
            {t('auth.login.submit')}
            <ArrowRight className="h-4 w-4" />
          </>
        )}
      </Button>

      <p className="pt-1 text-center text-sm">
        <Link
          to="/forgot-password"
          className="font-medium text-muted-foreground hover:text-foreground underline-offset-4 hover:underline"
        >
          {t('auth.login.forgot_password')}
        </Link>
      </p>

      <p className="pt-1 text-center text-sm text-muted-foreground">
        {t('auth.login.no_account')}{' '}
        <Link
          to="/register"
          className="font-medium text-primary underline-offset-4 hover:underline"
        >
          {t('auth.login.register')}
        </Link>
      </p>
    </motion.form>
  );
}

// ============================================================
// Brand icons
// ============================================================
// Fondo bianco per i loghi dei provider sul pulsante pieno (i colori del
// logo Google restano leggibili e conformi alle linee guida del marchio).
const ProviderBadge = ({ children }: { children: React.ReactNode }) => (
  <span className="flex h-6 w-6 items-center justify-center rounded-sm bg-white">{children}</span>
);

const GoogleIcon = () => (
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

const MicrosoftIcon = () => (
  <svg viewBox="0 0 24 24" className="h-4 w-4" aria-hidden>
    <rect x="2" y="2" width="9.5" height="9.5" fill="#F25022" />
    <rect x="12.5" y="2" width="9.5" height="9.5" fill="#7FBA00" />
    <rect x="2" y="12.5" width="9.5" height="9.5" fill="#00A4EF" />
    <rect x="12.5" y="12.5" width="9.5" height="9.5" fill="#FFB900" />
  </svg>
);

// ============================================================
// 2FA view (step 2 del login) — codice via EMAIL
// ============================================================
interface TwoFaViewProps {
  code: string;
  onCodeChange: (v: string) => void;
  useRecovery: boolean;
  onToggleRecovery: () => void;
  submitting: boolean;
  serverError: string | null;
  sentTo: string;
  expiresInMinutes: number;
  resending: boolean;
  onResend: () => void;
  onSubmit: (e: React.SyntheticEvent) => void;
  onCancel: () => void;
}

function TwoFaView({
  code,
  onCodeChange,
  useRecovery,
  onToggleRecovery,
  submitting,
  serverError,
  sentTo,
  expiresInMinutes,
  resending,
  onResend,
  onSubmit,
  onCancel,
}: TwoFaViewProps) {
  const { t } = useTranslation();
  return (
    <motion.form
      key="twofa"
      onSubmit={onSubmit}
      initial={{ opacity: 0, x: 8 }}
      animate={{ opacity: 1, x: 0 }}
      exit={{ opacity: 0, x: -8 }}
      transition={{ duration: 0.2 }}
      className="space-y-5"
      noValidate
    >
      <button
        type="button"
        onClick={onCancel}
        className="inline-flex items-center gap-1.5 text-xs text-muted-foreground transition-colors hover:text-foreground"
      >
        <ArrowLeft className="h-3.5 w-3.5" />
        {t('auth.login.back_to_options')}
      </button>

      <div className="space-y-2">
        <div className="flex items-center gap-3">
          <div className="flex h-11 w-11 items-center justify-center rounded-lg bg-primary/10 text-primary ring-1 ring-primary/20">
            <ShieldCheck className="h-5 w-5" />
          </div>
          <div className="space-y-0.5">
            <h2 className="font-display text-2xl font-medium tracking-tight">
              {t('auth.twofa.title')}
            </h2>
            <p className="text-sm text-muted-foreground">
              {useRecovery
                ? t('auth.twofa.subtitle_recovery')
                : t('auth.twofa.subtitle_email', { email: sentTo, minutes: expiresInMinutes })}
            </p>
          </div>
        </div>
      </div>

      {serverError && (
        <Alert variant="destructive">
          <AlertDescription>{serverError}</AlertDescription>
        </Alert>
      )}

      <div className="space-y-2">
        <Label htmlFor="twofa-code">
          {useRecovery ? t('auth.twofa.recovery_label') : t('auth.twofa.code_label')}
        </Label>
        <Input
          id="twofa-code"
          autoFocus
          inputMode={useRecovery ? 'text' : 'numeric'}
          pattern={useRecovery ? undefined : '[0-9]*'}
          maxLength={useRecovery ? 24 : 6}
          autoComplete="one-time-code"
          placeholder={useRecovery ? 'XXXX-XXXX-XXXX-XXXX' : '••• •••'}
          value={code}
          onChange={(e) => {
            onCodeChange(e.target.value);
          }}
          className="text-center font-mono tracking-widest"
        />
      </div>

      <Button type="submit" size="lg" className="w-full" disabled={submitting || !code.trim()}>
        {submitting ? (
          <LoaderCircle className="h-4 w-4 animate-spin" />
        ) : (
          <LogIn className="h-4 w-4" />
        )}
        {t('auth.twofa.verify')}
      </Button>

      <div className="flex flex-col items-center gap-1">
        {!useRecovery && (
          <button
            type="button"
            onClick={onResend}
            disabled={resending}
            className="text-xs text-muted-foreground transition-colors hover:text-foreground"
          >
            {resending ? t('auth.twofa.resending') : t('auth.twofa.resend')}
          </button>
        )}
        <button
          type="button"
          onClick={onToggleRecovery}
          className="text-xs text-muted-foreground transition-colors hover:text-foreground"
        >
          {useRecovery ? t('auth.twofa.use_email') : t('auth.twofa.use_recovery')}
        </button>
      </div>
    </motion.form>
  );
}
