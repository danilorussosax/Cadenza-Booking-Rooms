import { Copy } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';

/** Comando di ripristino offline (backend/scripts/restore.js). */
function restoreCommand(backupDir: string | undefined, file: string): string {
  const dir = (backupDir ?? '').replace(/\/+$/, '');
  return `node backend/scripts/restore.js ${dir ? `${dir}/` : ''}${file} --offline`;
}

/**
 * Il server rifiuta sempre il ripristino via API (409 RESTORE_OFFLINE_REQUIRED):
 * la sostituzione di database e foto non è sicura con le istanze attive. Il
 * pulsante «Ripristina» apre quindi le istruzioni per la procedura offline
 * (docs/ESITO_DEBUG_RELEASE_1.20.md § «Procedura di ripristino»).
 */
export function RestoreInstructionsDialog({
  file,
  backupDir,
  onClose,
}: {
  file: string | null;
  backupDir?: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const command = file ? restoreCommand(backupDir, file) : '';

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(command);
      toast.success(t('admin.backups.restore_help.copied'));
    } catch {
      // Appunti non disponibili: il comando resta selezionabile a mano.
    }
  };

  return (
    <Dialog open={!!file} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t('admin.backups.restore_help.title', { file: file ?? '' })}</DialogTitle>
          <DialogDescription>{t('admin.backups.restore_help.intro')}</DialogDescription>
        </DialogHeader>
        <ol className="list-decimal space-y-2 pl-5 text-sm">
          <li>{t('admin.backups.restore_help.step_stop')}</li>
          <li className="space-y-1.5">
            <p>{t('admin.backups.restore_help.step_run')}</p>
            <pre className="overflow-x-auto rounded-md bg-muted px-3 py-2 font-mono text-xs select-all">
              {command}
            </pre>
          </li>
          <li>{t('admin.backups.restore_help.step_snapshot')}</li>
          <li>{t('admin.backups.restore_help.step_restart')}</li>
        </ol>
        <DialogFooter>
          <Button variant="outline" onClick={() => void copy()}>
            <Copy className="h-4 w-4" />
            {t('admin.backups.restore_help.copy')}
          </Button>
          <Button onClick={onClose}>{t('common.close')}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
