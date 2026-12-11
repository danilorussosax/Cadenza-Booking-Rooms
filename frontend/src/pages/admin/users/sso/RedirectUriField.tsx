import { useTranslation } from 'react-i18next';
import { AlertTriangle, Copy } from 'lucide-react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { defaultRedirectUri, type SsoProvider } from './providers';

/**
 * Copia con il fallback per i contesti non sicuri (HTTP senza certificato),
 * dove navigator.clipboard non c'è.
 */
async function copyText(value: string): Promise<boolean> {
  const clipboard =
    typeof navigator === 'undefined' ? undefined : (navigator.clipboard as Clipboard | undefined);
  if (clipboard && window.isSecureContext) {
    await clipboard.writeText(value);
    return true;
  }
  const ta = document.createElement('textarea');
  ta.value = value;
  ta.setAttribute('readonly', '');
  ta.style.position = 'fixed';
  ta.style.opacity = '0';
  document.body.appendChild(ta);
  ta.select();
  // eslint-disable-next-line @typescript-eslint/no-deprecated -- unico fallback in non-secure-context
  const ok = document.execCommand('copy');
  document.body.removeChild(ta);
  return ok;
}

/**
 * URI di reindirizzamento in sola lettura, da copiare nella console del
 * provider. Cadenza lo ricava dall'indirizzo del sito; se nel database c'è
 * un indirizzo assoluto diverso (es. di un dominio precedente) lo segnala e
 * offre di tornare a quello automatico.
 */
export function RedirectUriField({
  provider,
  providerName,
  storedCallback,
  onReset,
  resetting,
}: {
  provider: SsoProvider;
  providerName: string;
  storedCallback: string;
  onReset: () => void;
  resetting: boolean;
}) {
  const { t } = useTranslation();
  const auto = defaultRedirectUri(provider);
  const stored = storedCallback.trim();
  const custom = /^https?:\/\//i.test(stored) && stored !== auto;
  const value = custom ? stored : auto;
  const id = `${provider}-redirect`;

  return (
    <div className="space-y-1.5">
      <Label htmlFor={id}>{t('admin.sso.redirect_label')}</Label>
      <div className="flex gap-2">
        <Input id={id} value={value} readOnly className="font-mono text-xs" />
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="h-9 shrink-0 gap-1.5"
          onClick={() => {
            void copyText(value).then((ok) => {
              if (ok) toast.success(t('admin.sso.copied'));
            });
          }}
        >
          <Copy className="h-3.5 w-3.5" />
          {t('admin.sso.copy')}
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">
        {t('admin.sso.redirect_help', { provider: providerName })}
      </p>
      {custom && (
        <div className="flex flex-wrap items-center gap-2 rounded-md border border-amber-200 bg-amber-50 p-2 text-xs text-amber-800 dark:border-amber-900 dark:bg-amber-950 dark:text-amber-300">
          <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
          <span className="flex-1">{t('admin.sso.redirect_custom', { url: stored })}</span>
          <Button type="button" size="sm" variant="outline" disabled={resetting} onClick={onReset}>
            {t('admin.sso.redirect_reset')}
          </Button>
        </div>
      )}
    </div>
  );
}
