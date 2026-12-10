import { describe, expect, it, vi } from 'vitest';
import { renderWithProviders, screen } from '../test-utils';
import { RestoreInstructionsDialog } from '@/components/admin/RestoreInstructionsDialog';

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

describe('<RestoreInstructionsDialog />', () => {
  it('chiuso senza file selezionato', () => {
    renderWithProviders(<RestoreInstructionsDialog file={null} onClose={vi.fn()} />);
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('mostra la procedura offline col comando per il file scelto, senza ripristinare', () => {
    renderWithProviders(
      <RestoreInstructionsDialog
        file="backup-2026-12-01.tar.gz"
        backupDir="/opt/cadenza/app/backups/"
        onClose={vi.fn()}
      />,
    );
    expect(screen.getByText('admin.backups.restore_help.step_stop')).toBeInTheDocument();
    expect(
      screen.getByText(
        'node backend/scripts/restore.js /opt/cadenza/app/backups/backup-2026-12-01.tar.gz --offline',
      ),
    ).toBeInTheDocument();
    // Nessun pulsante che lanci il ripristino: solo copia e chiusura.
    expect(screen.getByRole('button', { name: /admin.backups.restore_help.copy/ })).toBeVisible();
    expect(screen.queryByRole('button', { name: /restore_dialog.confirm/ })).toBeNull();
  });

  it('Chiudi chiama onClose', () => {
    const onClose = vi.fn();
    renderWithProviders(<RestoreInstructionsDialog file="b.tar.gz" onClose={onClose} />);
    screen.getAllByRole('button', { name: 'common.close' })[0].click();
    expect(onClose).toHaveBeenCalled();
  });
});
