import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { MarkdownText } from '@/components/MarkdownText';
import { AnnouncementSlide } from '@/pages/display/AnnouncementSlide';
import '../test-utils';

describe('<MarkdownText />', () => {
  it('rende il grassetto invece degli asterischi', () => {
    const { container } = render(<MarkdownText>{'Aule **chiuse** sabato'}</MarkdownText>);
    expect(container.querySelector('strong')?.textContent).toBe('chiuse');
    expect(container.textContent).not.toContain('**');
  });

  it('rende elenchi e corsivo', () => {
    const { container } = render(<MarkdownText>{'*Nota*\n\n- uno\n- due'}</MarkdownText>);
    expect(container.querySelector('em')?.textContent).toBe('Nota');
    expect(container.querySelectorAll('li')).toHaveLength(2);
  });

  it('non rende HTML grezzo né immagini', () => {
    const { container } = render(
      <MarkdownText>
        {'Ciao <script>alert(1)</script><img src=x onerror="alert(1)"> ![x](https://e.it/a.png)'}
      </MarkdownText>,
    );
    expect(container.querySelector('script')).toBeNull();
    expect(container.querySelector('img')).toBeNull();
    expect(container.innerHTML).not.toContain('onerror');
  });

  it('ammette solo link http(s), mailto e interni', () => {
    render(
      <MarkdownText>
        {'[sito](https://example.org) [male](javascript:alert(1)) [aule](/rooms)'}
      </MarkdownText>,
    );
    const site = screen.getByRole('link', { name: 'sito' });
    expect(site).toHaveAttribute('href', 'https://example.org');
    expect(site).toHaveAttribute('rel', 'noopener noreferrer');
    expect(screen.getByRole('link', { name: 'aule' })).toHaveAttribute('href', '/rooms');
    expect(screen.queryByRole('link', { name: 'male' })).toBeNull();
    expect(screen.getByText('male')).toBeInTheDocument();
  });

  it('senza link (kiosk) i collegamenti restano testo', () => {
    render(<MarkdownText links={false}>{'[sito](https://example.org)'}</MarkdownText>);
    expect(screen.queryByRole('link')).toBeNull();
    expect(screen.getByText('sito')).toBeInTheDocument();
  });
});

describe('<AnnouncementSlide />', () => {
  it('il kiosk mostra il grassetto e al massimo sei righe', () => {
    const body = ['**Avviso** importante', '', 'r2', 'r3', 'r4', 'r5', 'r6', 'r7'].join('\n');
    const { container } = render(
      <AnnouncementSlide
        announcement={
          {
            id: 1,
            title: 'Titolo',
            body,
            isPinned: false,
            publishedAt: '2026-12-01T10:00:00Z',
          } as never
        }
      />,
    );
    expect(container.querySelector('strong')?.textContent).toBe('Avviso');
    expect(container.textContent).toContain('r6');
    expect(container.textContent).not.toContain('r7');
  });
});
