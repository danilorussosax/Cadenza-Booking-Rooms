import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import { Download, FileText, LoaderCircle, Lock, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import { useAuth } from '@/contexts/auth';
import { gdprApi } from '@/api/gdpr';
import { PRIVACY_POLICY_VERSION, TERMS_VERSION } from '@/pages/legal/policyVersions';
import { httpErrorMessage } from '@/lib/api';
import { cn } from '@/lib/utils';
import { dayjs } from '@/lib/date';
import { qk } from '@/lib/queryKeys';
import { invalidateConsents } from '@/lib/invalidation';
import { isAdminUser } from '@/lib/roles';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Switch } from '@/components/ui/switch';
import { Separator } from '@/components/ui/separator';
import { DeleteAccountDialog } from './DeleteAccountDialog';
import type { ProfileUser } from './types';
import { useTranslation } from 'react-i18next';

// =====================================================
// Privacy & GDPR section
// Espone i diritti dell'interessato (artt. 15, 17, 20):
//   - stato consensi correnti (privacy_policy / terms / marketing)
//   - download dei propri dati (portabilità)
//   - cancellazione account (con conferma testuale: l'utente deve digitare
//     la propria email per confermare un'operazione irreversibile)
// =====================================================
export function PrivacySection({ user }: { user: ProfileUser }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const { logout } = useAuth();
  const [deleteOpen, setDeleteOpen] = useState(false);

  const consentsQuery = useQuery({
    queryKey: qk.gdpr.consents(),
    queryFn: () => gdprApi.getConsents(),
  });

  const exportMutation = useMutation({
    mutationFn: () => gdprApi.exportData(),
    onSuccess: ({ filename }) => toast.success(t('toasts.profile.export_downloaded', { filename })),
    onError: (err: Error) => toast.error(err.message),
  });

  const marketingMutation = useMutation({
    mutationFn: (granted: boolean) =>
      gdprApi.setConsent({
        consentType: 'marketing',
        granted,
        policyVersion: PRIVACY_POLICY_VERSION,
      }),
    onSuccess: (_, granted) => {
      void invalidateConsents(qc);
      toast.success(granted ? t('toasts.profile.marketing_on') : t('toasts.profile.marketing_off'));
    },
    onError: (err) => toast.error(httpErrorMessage(err)),
  });

  const consents = consentsQuery.data?.consents ?? {};
  const marketingGranted = consents.marketing?.granted ?? false;

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 font-display text-xl">
          <Lock className="h-5 w-5 text-muted-foreground" />
          {t('profile.privacy.title')}
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-5 pt-0 sm:pt-0">
        {/* Documenti legali */}
        <div className="space-y-2">
          <p className="text-sm font-medium">{t('profile.privacy.documents')}</p>
          <div className="flex flex-wrap gap-2">
            <Button asChild variant="outline" size="sm">
              <Link to="/privacy-policy">
                <FileText className="h-3.5 w-3.5" />
                {t('profile.privacy.privacy_policy', { version: PRIVACY_POLICY_VERSION })}
              </Link>
            </Button>
            <Button asChild variant="outline" size="sm">
              <Link to="/terms">
                <FileText className="h-3.5 w-3.5" />
                {t('profile.privacy.terms', { version: TERMS_VERSION })}
              </Link>
            </Button>
          </div>
        </div>

        <Separator />

        {/* Stato consensi */}
        <div className="space-y-2">
          <p className="text-sm font-medium">{t('profile.privacy.consents_title')}</p>
          {consentsQuery.isLoading ? (
            <p className="text-xs text-muted-foreground">
              <LoaderCircle className="inline h-3 w-3 animate-spin" /> {t('common.loading')}
            </p>
          ) : (
            <ul className="space-y-1 text-xs text-muted-foreground">
              <ConsentRow
                label={t('profile.privacy.consent_privacy')}
                record={consents.privacy_policy}
              />
              <ConsentRow label={t('profile.privacy.consent_terms')} record={consents.terms} />
              <ConsentRow
                label={t('profile.privacy.consent_marketing')}
                record={consents.marketing}
              />
            </ul>
          )}

          <div className="flex items-center justify-between rounded-lg border bg-muted/30 p-3">
            <div className="pr-3">
              <p className="text-sm font-medium">{t('profile.privacy.marketing_title')}</p>
              <p className="text-xs text-muted-foreground">{t('profile.privacy.marketing_help')}</p>
            </div>
            <Switch
              checked={marketingGranted}
              disabled={marketingMutation.isPending}
              onCheckedChange={(v) => {
                marketingMutation.mutate(v);
              }}
              aria-label={t('profile.privacy.marketing_aria')}
            />
          </div>
        </div>

        <Separator />

        {/* Diritti GDPR */}
        <div className="space-y-2">
          <p className="text-sm font-medium">{t('profile.privacy.gdpr_title')}</p>
          <p className="text-xs text-muted-foreground">{t('profile.privacy.gdpr_help')}</p>

          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                exportMutation.mutate();
              }}
              disabled={exportMutation.isPending}
            >
              {exportMutation.isPending ? (
                <LoaderCircle className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <Download className="h-3.5 w-3.5" />
              )}
              {t('profile.privacy.export')}
            </Button>

            {!isAdminUser(user) && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                onClick={() => {
                  setDeleteOpen(true);
                }}
              >
                <Trash2 className="h-3.5 w-3.5" />
                {t('profile.privacy.delete')}
              </Button>
            )}
          </div>
          {isAdminUser(user) && (
            <p className="text-[11px] text-muted-foreground">
              {t('profile.privacy.admin_cannot_delete')}
            </p>
          )}
        </div>
      </CardContent>

      <DeleteAccountDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        userEmail={user.email}
        onDeleted={() => {
          setDeleteOpen(false);
          toast.success(t('toasts.profile.account_deleted'));
          logout({ stay: true });
        }}
      />
    </Card>
  );
}

function ConsentRow({
  label,
  record,
}: {
  label: string;
  record: { granted: boolean; policyVersion: string; decidedAt: string } | undefined;
}) {
  const { t } = useTranslation();
  if (!record) {
    return (
      <li className="flex items-center justify-between gap-3">
        <span>{label}</span>
        <span className="text-muted-foreground">{t('profile.privacy.consent_none')}</span>
      </li>
    );
  }
  return (
    <li className="flex items-center justify-between gap-3">
      <span>{label}</span>
      <span className={cn(record.granted ? 'text-emerald-600' : 'text-muted-foreground')}>
        {record.granted
          ? t('profile.privacy.consent_granted')
          : t('profile.privacy.consent_refused')}{' '}
        · v. {record.policyVersion} · {dayjs(record.decidedAt).format('DD MMM YYYY')}
      </span>
    </li>
  );
}
