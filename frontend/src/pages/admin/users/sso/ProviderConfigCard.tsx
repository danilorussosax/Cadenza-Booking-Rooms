import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Eye, EyeOff, KeyRound, LoaderCircle, Save } from 'lucide-react';
import type { UpsertOAuthSettings } from '@/api/oauthSettings';
import type { OAuthSettings } from '@/types';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { GoogleBadge, MicrosoftBadge } from '../SsoBadges';
import { RedirectUriField } from './RedirectUriField';
import { providerConfigured, type SsoProvider } from './providers';

interface Form {
  clientId: string;
  secret: string; // vuoto = non cambiare quello salvato
  tenant: string;
}

function formFrom(s: OAuthSettings, provider: SsoProvider): Form {
  return provider === 'google'
    ? { clientId: s.googleClientId, secret: '', tenant: '' }
    : { clientId: s.microsoftClientId, secret: '', tenant: s.microsoftTenant || 'common' };
}

/**
 * Credenziali di un provider: guida breve, URI di reindirizzamento da
 * copiare, client ID, secret e (solo Microsoft) tenant. Le modifiche valgono
 * dal prossimo accesso, senza riavvii.
 */
export function ProviderConfigCard({
  provider,
  settings,
  saving,
  onSave,
}: {
  provider: SsoProvider;
  settings: OAuthSettings;
  saving: boolean;
  onSave: (payload: UpsertOAuthSettings) => void;
}) {
  const { t } = useTranslation();
  const isGoogle = provider === 'google';
  const name = t(isGoogle ? 'admin.sso.google_name' : 'admin.sso.microsoft_name');
  const [form, setForm] = useState<Form>(() => formFrom(settings, provider));
  const [showSecret, setShowSecret] = useState(false);

  useEffect(() => {
    setForm(formFrom(settings, provider));
  }, [settings, provider]);

  const initial = formFrom(settings, provider);
  const dirty =
    form.clientId.trim() !== initial.clientId ||
    form.secret !== '' ||
    (!isGoogle && (form.tenant.trim() || 'common') !== initial.tenant);
  const secretSet = isGoogle ? settings.googleClientSecretSet : settings.microsoftClientSecretSet;
  const configured = providerConfigured(settings, provider);
  const guide = isGoogle
    ? [
        t('admin.sso.google_guide_1'),
        t('admin.sso.google_guide_2'),
        t('admin.sso.google_guide_3'),
        t('admin.sso.google_guide_4'),
      ]
    : [
        t('admin.sso.microsoft_guide_1'),
        t('admin.sso.microsoft_guide_2'),
        t('admin.sso.microsoft_guide_3'),
        t('admin.sso.microsoft_guide_4'),
      ];

  const save = () => {
    const clientId = form.clientId.trim();
    // Il secret si invia solo se l'admin ne ha scritto uno nuovo.
    if (isGoogle) {
      onSave({
        googleClientId: clientId,
        ...(form.secret ? { googleClientSecret: form.secret } : {}),
      });
    } else {
      onSave({
        microsoftClientId: clientId,
        microsoftTenant: form.tenant.trim() || 'common',
        ...(form.secret ? { microsoftClientSecret: form.secret } : {}),
      });
    }
  };

  const resetCallback = () => {
    onSave(isGoogle ? { googleCallbackUrl: '' } : { microsoftCallbackUrl: '' });
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 font-display text-lg">
          {isGoogle ? <GoogleBadge /> : <MicrosoftBadge />}
          {t('admin.sso.card_title', { provider: name })}
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-4 pt-0 sm:pt-0">
        {!configured && (
          <Alert variant="info">
            <AlertDescription>{t('admin.sso.incomplete_hint')}</AlertDescription>
          </Alert>
        )}

        <details className="rounded-md border p-3 text-sm" open={!configured}>
          <summary className="cursor-pointer font-medium">{t('admin.sso.guide_title')}</summary>
          <ol className="mt-2 list-decimal space-y-1 pl-5 text-muted-foreground">
            {guide.map((step) => (
              <li key={step}>{step}</li>
            ))}
          </ol>
        </details>

        <RedirectUriField
          provider={provider}
          providerName={name}
          storedCallback={isGoogle ? settings.googleCallbackUrl : settings.microsoftCallbackUrl}
          onReset={resetCallback}
          resetting={saving}
        />

        <div className="grid gap-3 sm:grid-cols-2">
          <div className="space-y-1.5">
            <Label htmlFor={`${provider}-cid`}>
              {t(isGoogle ? 'admin.sso.client_id' : 'admin.sso.ms_client_id')}
            </Label>
            <Input
              id={`${provider}-cid`}
              value={form.clientId}
              onChange={(e) => {
                setForm({ ...form, clientId: e.target.value });
              }}
              placeholder={
                isGoogle
                  ? 'xxxxxxx.apps.googleusercontent.com'
                  : 'xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx'
              }
              autoComplete="off"
            />
          </div>
          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <Label htmlFor={`${provider}-secret`} className="flex items-center gap-1.5">
                <KeyRound className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" />
                {t('admin.sso.client_secret')}
              </Label>
              <button
                type="button"
                onClick={() => {
                  setShowSecret((v) => !v);
                }}
                className="text-muted-foreground hover:text-foreground"
                aria-label={t(showSecret ? 'admin.sso.hide_secret' : 'admin.sso.show_secret')}
              >
                {showSecret ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
              </button>
            </div>
            <Input
              id={`${provider}-secret`}
              type={showSecret ? 'text' : 'password'}
              value={form.secret}
              placeholder={t(
                secretSet ? 'admin.sso.secret_set_placeholder' : 'admin.sso.secret_placeholder',
              )}
              onChange={(e) => {
                setForm({ ...form, secret: e.target.value });
              }}
              autoComplete="new-password"
            />
          </div>
        </div>

        {!isGoogle && (
          <div className="space-y-1.5">
            <Label htmlFor="microsoft-tenant">{t('admin.sso.tenant')}</Label>
            <Input
              id="microsoft-tenant"
              value={form.tenant}
              onChange={(e) => {
                setForm({ ...form, tenant: e.target.value });
              }}
              placeholder="conservatorio.onmicrosoft.com"
              autoComplete="off"
            />
            <p className="text-xs text-muted-foreground">{t('admin.sso.tenant_help')}</p>
          </div>
        )}

        <div className="flex justify-end">
          <Button type="button" size="sm" onClick={save} disabled={!dirty || saving}>
            {saving ? (
              <LoaderCircle className="h-4 w-4 animate-spin" />
            ) : (
              <Save className="h-4 w-4" />
            )}
            {t('admin.sso.save')}
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}
