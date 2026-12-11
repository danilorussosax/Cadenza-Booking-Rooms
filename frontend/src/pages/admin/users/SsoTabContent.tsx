import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { AlertCircle, Globe, LoaderCircle, Save } from 'lucide-react';
import { toast } from 'sonner';
import { oauthSettingsApi, type UpsertOAuthSettings } from '@/api/oauthSettings';
import { parseAllowedDomains } from '@/lib/emailDomains';
import { httpErrorMessage } from '@/lib/api';
import { invalidateOAuthSettings } from '@/lib/invalidation';
import { qk } from '@/lib/queryKeys';
import type { OAuthSettings } from '@/types';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Skeleton } from '@/components/ui/skeleton';
import { Switch } from '@/components/ui/switch';
import { GoogleBadge, MicrosoftBadge } from './SsoBadges';
import { ProviderConfigCard } from './sso/ProviderConfigCard';
import { MicrosoftGroupsCard } from './sso/MicrosoftGroupsCard';
import { providerConfigured, type SsoProvider } from './sso/providers';

// =====================================================
// Scheda «Accesso esterno»: in cima gli interruttori dei provider; per ogni
// provider acceso compare la sua configurazione (Microsoft anche il ruolo dai
// gruppi); i domini consentiti valgono per tutti i provider accesi. Le
// impostazioni sono rilette a ogni login: nessun riavvio.
// =====================================================

function ProviderToggle({
  provider,
  settings,
  saving,
  onToggle,
}: {
  provider: SsoProvider;
  settings: OAuthSettings;
  saving: boolean;
  onToggle: (provider: SsoProvider, on: boolean) => void;
}) {
  const { t } = useTranslation();
  const isGoogle = provider === 'google';
  const name = t(isGoogle ? 'admin.sso.google_name' : 'admin.sso.microsoft_name');
  const on = isGoogle ? settings.googleEnabled : settings.microsoftEnabled;
  const status = !on
    ? { label: t('admin.sso.status_off'), variant: 'muted' as const }
    : providerConfigured(settings, provider)
      ? { label: t('admin.sso.status_active'), variant: 'success' as const }
      : { label: t('admin.sso.status_incomplete'), variant: 'warning' as const };
  return (
    <div className="flex items-center justify-between gap-3 rounded-md border p-3">
      <span className="flex items-center gap-2 font-medium">
        {isGoogle ? <GoogleBadge /> : <MicrosoftBadge />}
        {name}
      </span>
      <span className="flex items-center gap-3">
        <Badge variant={status.variant}>{status.label}</Badge>
        <Switch
          checked={on}
          disabled={saving}
          onCheckedChange={(v) => {
            onToggle(provider, v);
          }}
          aria-label={t('admin.sso.enable_aria', { provider: name })}
        />
      </span>
    </div>
  );
}

function DomainsCard({
  settings,
  saving,
  onSave,
}: {
  settings: OAuthSettings;
  saving: boolean;
  onSave: (payload: UpsertOAuthSettings) => void;
}) {
  const { t } = useTranslation();
  const initial = settings.allowedEmailDomainsList.join(', ');
  const [value, setValue] = useState(initial);
  useEffect(() => {
    setValue(initial);
  }, [initial]);
  const domains = useMemo(() => parseAllowedDomains(value), [value]);

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center justify-between gap-3 font-display text-lg">
          <span className="flex items-center gap-2">
            <Globe className="h-5 w-5 text-blue-600 dark:text-blue-400" />
            {t('admin.sso.domains_title')}
          </span>
          {domains.length === 0 ? (
            <Badge variant="muted">{t('admin.sso.domains_none')}</Badge>
          ) : (
            <Badge variant="secondary">
              {t('admin.sso.domains_count', { count: domains.length })}
            </Badge>
          )}
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-3 pt-0 sm:pt-0">
        <p className="text-sm text-muted-foreground">{t('admin.sso.domains_intro')}</p>
        <div className="space-y-1.5">
          <Label htmlFor="allowed-domains">{t('admin.sso.domains_label')}</Label>
          <Input
            id="allowed-domains"
            value={value}
            onChange={(e) => {
              setValue(e.target.value);
            }}
            placeholder="conservatorio.it, studenti.conservatorio.it"
          />
        </div>
        {domains.length > 0 && (
          <div className="flex flex-wrap gap-1.5">
            {domains.map((d) => (
              <Badge key={d} variant="secondary" className="font-mono text-xs">
                @{d}
              </Badge>
            ))}
          </div>
        )}
        <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
          <p className="text-xs text-muted-foreground">{t('admin.sso.domains_hint')}</p>
          <Button
            type="button"
            size="sm"
            onClick={() => {
              onSave({ allowedEmailDomains: domains });
            }}
            disabled={value === initial || saving}
          >
            {saving ? (
              <LoaderCircle className="h-4 w-4 animate-spin" />
            ) : (
              <Save className="h-4 w-4" />
            )}
            {t('admin.sso.domains_save')}
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}

export function SsoTabContent() {
  const { t } = useTranslation();
  const qc = useQueryClient();

  const query = useQuery({
    queryKey: qk.admin.oauthSettings(),
    queryFn: () => oauthSettingsApi.get(),
  });

  const mutation = useMutation({
    mutationFn: (payload: UpsertOAuthSettings) => oauthSettingsApi.update(payload),
    onSuccess: () => {
      void invalidateOAuthSettings(qc);
    },
    onError: (err) => toast.error(httpErrorMessage(err)),
  });

  const save = (payload: UpsertOAuthSettings, message = t('admin.sso.saved')) => {
    mutation.mutate(payload, {
      onSuccess: () => toast.success(message),
    });
  };

  if (query.isError) {
    return (
      <Alert variant="destructive">
        <AlertCircle className="h-4 w-4" />
        <AlertDescription>
          {t('admin.sso.load_error', { error: httpErrorMessage(query.error) })}
        </AlertDescription>
      </Alert>
    );
  }
  if (!query.data) {
    return <Skeleton className="h-72 w-full" />;
  }

  const s = query.data.settings;
  const saving = mutation.isPending;
  const toggle = (provider: SsoProvider, on: boolean) => {
    const name = t(provider === 'google' ? 'admin.sso.google_name' : 'admin.sso.microsoft_name');
    save(
      provider === 'google' ? { googleEnabled: on } : { microsoftEnabled: on },
      t(on ? 'admin.sso.toggled_on' : 'admin.sso.toggled_off', { provider: name }),
    );
  };

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader>
          <CardTitle className="font-display text-lg">{t('admin.sso.providers_title')}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-3 pt-0 sm:pt-0">
          <p className="text-sm text-muted-foreground">{t('admin.sso.providers_intro')}</p>
          <div className="grid gap-3 md:grid-cols-2">
            <ProviderToggle provider="google" settings={s} saving={saving} onToggle={toggle} />
            <ProviderToggle provider="microsoft" settings={s} saving={saving} onToggle={toggle} />
          </div>
        </CardContent>
      </Card>

      {s.googleEnabled && (
        <ProviderConfigCard provider="google" settings={s} saving={saving} onSave={save} />
      )}

      {s.microsoftEnabled && (
        <>
          <ProviderConfigCard provider="microsoft" settings={s} saving={saving} onSave={save} />
          <MicrosoftGroupsCard
            enabled={s.groupGateEnabled}
            credentialsSet={providerConfigured(s, 'microsoft')}
            saving={saving}
            onSaveSettings={save}
          />
        </>
      )}

      {(s.googleEnabled || s.microsoftEnabled) && (
        <DomainsCard settings={s} saving={saving} onSave={save} />
      )}
    </div>
  );
}
