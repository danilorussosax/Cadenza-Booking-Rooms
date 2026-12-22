import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useMutation } from '@tanstack/react-query';
import { toast } from 'sonner';
import { LoaderCircle, Save, Trash2 } from 'lucide-react';
import { oauthSettingsApi, type UpsertOAuthSettings } from '@/api/oauthSettings';
import { httpErrorMessage } from '@/lib/api';
import type { OAuthSettings } from '@/types';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';
import { GoogleBadge } from '../SsoBadges';

/**
 * Lettura di gruppi e unità organizzativa Google Workspace: la chiave JSON
 * dell'account di servizio (che resta cifrata sul server), l'eventuale
 * amministratore da impersonare e una prova su un'email, senza dover fare un
 * accesso.
 */
export function GoogleGroupsSetup({
  settings,
  saving,
  onSave,
}: {
  settings: OAuthSettings;
  saving: boolean;
  onSave: (payload: UpsertOAuthSettings, message?: string) => void;
}) {
  const { t } = useTranslation();
  const [key, setKey] = useState('');
  const [admin, setAdmin] = useState(settings.googleGroupsAdminEmail);
  const [email, setEmail] = useState('');

  const check = useMutation({
    mutationFn: (e: string) => oauthSettingsApi.checkGoogleGroups(e),
    onError: (err) => toast.error(httpErrorMessage(err)),
  });

  const adminChanged = admin.trim() !== settings.googleGroupsAdminEmail;

  return (
    <div className="space-y-3 rounded-md border p-3">
      <h3 className="flex items-center gap-2 font-semibold">
        <GoogleBadge /> {t('admin.sso.gg_title')}
      </h3>
      <p className="text-sm text-muted-foreground">{t('admin.sso.gg_intro')}</p>
      <details className="rounded-md border bg-muted/30 p-3 text-sm">
        <summary className="cursor-pointer font-medium">{t('admin.sso.guide_title')}</summary>
        <ol className="mt-2 list-decimal space-y-1 pl-5 text-muted-foreground">
          <li>{t('admin.sso.gg_guide_1')}</li>
          <li>{t('admin.sso.gg_guide_2')}</li>
          <li>{t('admin.sso.gg_guide_3')}</li>
          <li>{t('admin.sso.gg_guide_4')}</li>
        </ol>
      </details>

      <div className="space-y-1.5">
        <Label htmlFor="gg-key">{t('admin.sso.gg_key_label')}</Label>
        {settings.googleGroupsKeySet && (
          <p className="text-xs text-muted-foreground">
            {t('admin.sso.gg_key_set', { email: settings.googleGroupsServiceEmail || '—' })}
          </p>
        )}
        <Textarea
          id="gg-key"
          rows={4}
          value={key}
          onChange={(e) => {
            setKey(e.target.value);
          }}
          placeholder={t('admin.sso.gg_key_placeholder')}
          className="font-mono text-xs"
          autoComplete="off"
          spellCheck={false}
        />
        <div className="flex flex-wrap justify-end gap-2">
          {settings.googleGroupsKeySet && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={saving}
              onClick={() => {
                onSave({ googleGroupsKey: '' }, t('admin.sso.gg_removed'));
              }}
            >
              <Trash2 className="h-4 w-4" /> {t('admin.sso.gg_remove')}
            </Button>
          )}
          <Button
            type="button"
            size="sm"
            disabled={saving || key.trim() === ''}
            onClick={() => {
              onSave({ googleGroupsKey: key.trim() }, t('admin.sso.gg_saved'));
              setKey('');
            }}
          >
            {saving ? (
              <LoaderCircle className="h-4 w-4 animate-spin" />
            ) : (
              <Save className="h-4 w-4" />
            )}
            {t('admin.sso.gg_save')}
          </Button>
        </div>
      </div>

      <div className="space-y-1.5">
        <Label htmlFor="gg-admin">{t('admin.sso.gg_admin_label')}</Label>
        <div className="flex gap-2">
          <Input
            id="gg-admin"
            type="email"
            value={admin}
            onChange={(e) => {
              setAdmin(e.target.value);
            }}
            placeholder="admin@conservatorio.it"
          />
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={saving || !adminChanged}
            onClick={() => {
              onSave({ googleGroupsAdminEmail: admin.trim() }, t('admin.sso.saved'));
            }}
          >
            {t('admin.sso.gg_admin_save')}
          </Button>
        </div>
        <p className="text-xs text-muted-foreground">{t('admin.sso.gg_admin_help')}</p>
      </div>

      {settings.googleGroupsKeySet ? (
        <div className="space-y-1.5 border-t pt-3">
          <Label htmlFor="gg-test">{t('admin.sso.gg_test_title')}</Label>
          <div className="flex gap-2">
            <Input
              id="gg-test"
              type="email"
              value={email}
              onChange={(e) => {
                setEmail(e.target.value);
              }}
              placeholder={t('admin.sso.gg_test_placeholder')}
            />
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={check.isPending || email.trim() === ''}
              onClick={() => {
                check.mutate(email.trim());
              }}
            >
              {check.isPending && <LoaderCircle className="h-4 w-4 animate-spin" />}
              {t('admin.sso.gg_test_run')}
            </Button>
          </div>
          {check.data?.groupsChecked &&
            (check.data.ok ? (
              <p className="text-xs text-green-700 dark:text-green-400">
                {check.data.groups.length > 0
                  ? t('admin.sso.gg_test_ok', { groups: check.data.groups.join(', ') })
                  : t('admin.sso.gg_test_none')}
              </p>
            ) : (
              <p className="text-xs text-destructive">{t('admin.sso.gg_test_fail')}</p>
            ))}
          {check.data &&
            (check.data.orgUnitOk ? (
              <p className="text-xs text-green-700 dark:text-green-400">
                {t('admin.sso.gg_test_ou_ok', { ou: check.data.orgUnit })}
              </p>
            ) : (
              <p className="text-xs text-muted-foreground">{t('admin.sso.gg_test_ou_fail')}</p>
            ))}
        </div>
      ) : (
        <p className="text-xs text-amber-700 dark:text-amber-400">
          {t('admin.sso.gg_missing_key')}
        </p>
      )}
    </div>
  );
}
