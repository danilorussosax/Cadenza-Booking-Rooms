import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { AppIconImg } from '@/components/brand/AppIconImg';

describe('AppIconImg', () => {
  it("mostra l'icona configurata", () => {
    render(<AppIconImg src="/logo-app/nuovo-logo.png" alt="icona" />);
    expect(screen.getByAltText('icona').getAttribute('src')).toBe('/logo-app/nuovo-logo.png');
  });

  it("se l'icona non si carica ripiega sul marchio predefinito", () => {
    render(<AppIconImg src="/logo-app/logo3.png" alt="icona" />);
    const img = screen.getByAltText('icona');
    fireEvent.error(img);
    expect(img.getAttribute('src')).toBe('/logo3.png');
  });

  it('un errore anche sul predefinito non va in loop', () => {
    render(<AppIconImg src="/logo3.png" alt="icona" />);
    const img = screen.getByAltText('icona');
    fireEvent.error(img);
    fireEvent.error(img);
    expect(img.getAttribute('src')).toBe('/logo3.png');
  });
});
