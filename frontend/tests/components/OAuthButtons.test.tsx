import { describe, it, expect, vi, beforeEach } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithProviders } from '../test-utils';

const get = vi.fn();
vi.mock('@/api/authProviders', () => ({
  authProvidersApi: { get: () => get() as unknown },
}));

import { OAuthButtons } from '@/components/auth/OAuthButtons';

describe('OAuthButtons', () => {
  beforeEach(() => {
    get.mockReset();
  });

  it('mostra solo i provider attivi', async () => {
    get.mockResolvedValue({ google: true, microsoft: false });
    renderWithProviders(<OAuthButtons />);
    expect(await screen.findByRole('link', { name: /Google/ })).toHaveAttribute(
      'href',
      '/api/auth/google',
    );
    expect(screen.queryByRole('link', { name: /Microsoft/ })).toBeNull();
    expect(screen.getByText('common.or')).toBeInTheDocument();
  });

  it('nessun provider attivo: niente pulsanti né separatore', async () => {
    get.mockResolvedValue({ google: false, microsoft: false });
    const { container } = renderWithProviders(<OAuthButtons />);
    await vi.waitFor(() => {
      expect(get).toHaveBeenCalled();
    });
    expect(container).toBeEmptyDOMElement();
  });

  it('se la richiesta fallisce non mostra pulsanti', async () => {
    get.mockRejectedValue(new Error('rete'));
    const { container } = renderWithProviders(<OAuthButtons />);
    await vi.waitFor(() => {
      expect(get).toHaveBeenCalled();
    });
    expect(container).toBeEmptyDOMElement();
  });
});
