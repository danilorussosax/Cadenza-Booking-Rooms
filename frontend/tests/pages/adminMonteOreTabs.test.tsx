import { describe, expect, it, vi } from 'vitest';
import { renderWithProviders, screen } from '../test-utils';

vi.mock('@/api/monteOre', () => ({
  monteOreAdminApi: { pendingAmendmentsCount: vi.fn().mockResolvedValue({ count: 0 }) },
}));
vi.mock('@/components/monteOre/admin/ProposalsTab', () => ({
  ProposalsTab: () => <p>scheda-proposte</p>,
}));
vi.mock('@/components/monteOre/admin/AmendmentsRequestsTab', () => ({
  AmendmentsRequestsTab: () => <p>scheda-variazioni</p>,
}));
vi.mock('@/components/admin/ContractTypesPanel', () => ({
  ContractTypesPanel: () => <p>scheda-tipologie</p>,
}));
vi.mock('@/components/monteOre/AcademicYearSelector', () => ({
  AdminAcademicYearSelector: () => null,
}));
vi.mock('@/components/monteOre/ImportExcelDialog', () => ({ ImportExcelDialog: () => null }));

import AdminMonteOre from '@/pages/admin/MonteOre';

describe('Gestione Monte Ore: deep link ?tab=', () => {
  it('?tab=amendments apre «Richieste variazioni»', () => {
    renderWithProviders(<AdminMonteOre />, { initialRoute: '/admin/monte-ore?tab=amendments' });
    expect(screen.getByText('scheda-variazioni')).toBeInTheDocument();
    expect(screen.queryByText('scheda-proposte')).toBeNull();
  });

  it('senza tab (o con un valore ignoto) apre le Proposte', () => {
    renderWithProviders(<AdminMonteOre />, { initialRoute: '/admin/monte-ore?tab=boh' });
    expect(screen.getByText('scheda-proposte')).toBeInTheDocument();
  });
});
