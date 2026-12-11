import { describe, expect, it, vi } from 'vitest';
import userEvent from '@testing-library/user-event';
import { renderWithProviders, screen } from '../../test-utils';
import { RejectAmendmentDialog } from '@/components/monteOre/admin/AmendmentActions';

describe('<RejectAmendmentDialog />', () => {
  it('il motivo è obbligatorio: senza testo non invia', async () => {
    const onSubmit = vi.fn();
    renderWithProviders(
      <RejectAmendmentDialog onClose={vi.fn()} onSubmit={onSubmit} isPending={false} />,
    );
    expect(screen.getByLabelText(/monteWorkflow.rejectAmendment.label/)).toBeRequired();
    expect(screen.queryByText(/opzionale/i)).toBeNull();
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'monteWorkflow.rejectAmendment.confirm' }));
    expect(onSubmit).not.toHaveBeenCalled();
    expect(screen.getByText('monteWorkflow.rejectAmendment.required')).toBeInTheDocument();
  });

  it('con il motivo invia il testo ripulito', async () => {
    const onSubmit = vi.fn();
    renderWithProviders(
      <RejectAmendmentDialog onClose={vi.fn()} onSubmit={onSubmit} isPending={false} />,
    );
    const user = userEvent.setup();
    await user.type(screen.getByLabelText(/monteWorkflow.rejectAmendment.label/), '  Aula chiusa ');
    await user.click(screen.getByRole('button', { name: 'monteWorkflow.rejectAmendment.confirm' }));
    expect(onSubmit).toHaveBeenCalledWith('Aula chiusa');
  });
});
