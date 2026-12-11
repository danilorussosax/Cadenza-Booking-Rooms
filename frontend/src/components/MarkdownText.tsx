import ReactMarkdown, { type Components } from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { cn } from '@/lib/utils';

/**
 * Markdown scritto dall'amministrazione (corpo degli avvisi), reso in modo
 * sicuro: niente HTML grezzo (`skipHtml`, nessun rehype-raw), solo un insieme
 * ristretto di elementi di testo (niente immagini né tabelle), link limitati a
 * http(s), mailto e percorsi interni. Le singole interruzioni di riga restano
 * a capo, come prometteva il campo del form prima del Markdown.
 */
const ALLOWED = [
  'p',
  'br',
  'strong',
  'em',
  'del',
  'a',
  'ul',
  'ol',
  'li',
  'blockquote',
  'code',
  'pre',
  'hr',
  'h1',
  'h2',
  'h3',
  'h4',
];

function safeHref(href: unknown): string | null {
  if (typeof href !== 'string') return null;
  if (/^(https?:|mailto:)/i.test(href)) return href;
  if (/^\/(?![/\\])/.test(href)) return href;
  return null;
}

function components(links: boolean): Components {
  return {
    p: ({ children }) => <p className="whitespace-pre-line">{children}</p>,
    li: ({ children }) => <li className="whitespace-pre-line">{children}</li>,
    a: ({ href, children }) => {
      const safe = links ? safeHref(href) : null;
      if (!safe) return <span>{children}</span>;
      const external = !safe.startsWith('/');
      return (
        <a
          href={safe}
          target={external ? '_blank' : undefined}
          rel={external ? 'noopener noreferrer' : undefined}
          className="underline underline-offset-2"
        >
          {children}
        </a>
      );
    },
  };
}

interface Props {
  children: string;
  className?: string;
  /** false sul kiosk: nessuno può cliccare, i link restano testo. */
  links?: boolean;
}

export function MarkdownText({ children, className, links = true }: Props) {
  return (
    <div
      className={cn(
        // Stili minimi che ereditano colore e corpo del contenitore (card, kiosk).
        'space-y-2 wrap-break-word [&_blockquote]:border-l-2 [&_blockquote]:border-current/30 [&_blockquote]:pl-3 [&_code]:rounded [&_code]:bg-black/5 [&_code]:px-1 [&_code]:font-mono [&_h1]:font-semibold [&_h2]:font-semibold [&_h3]:font-semibold [&_h4]:font-semibold [&_ol]:list-decimal [&_ol]:pl-5 [&_strong]:font-semibold [&_ul]:list-disc [&_ul]:pl-5',
        className,
      )}
    >
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        skipHtml
        allowedElements={ALLOWED}
        unwrapDisallowed
        components={components(links)}
      >
        {children}
      </ReactMarkdown>
    </div>
  );
}
