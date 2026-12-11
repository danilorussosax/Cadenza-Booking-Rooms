/**
 * Preparazione del Markdown dei manuali (docs/MANUALE_*.md) per la pagina
 * Aiuto. scripts/build-manuali.mjs applica le stesse regole prima di
 * generare il PDF, così ancore e link coincidono fra web e PDF; il test
 * tests/lib/manuali.test.ts verifica sui manuali veri che immagini e link
 * interni risolvano con queste regole.
 *
 *  - l'intestazione YAML (titolo e sottotitolo per la copertina del PDF) e
 *    i blocchi <style> non si mostrano;
 *  - dai titoli si tolgono emoji e simboli decorativi (⭐, 🎵, 🤖…) prima che
 *    rehype-slug calcoli l'id: nel TOC i link sono scritti senza emoji (es.
 *    `#6-regole-prenotazione` per `## 6. ⭐ Regole prenotazione`);
 *  - le immagini `screenshots/X.png` passano per `imageUrl`.
 */

// Misc Symbols, Dingbats, Misc Symbols+Pictographs, Emoticons, Transport+Map,
// Supplemental Symbols, Symbols & Pictographs Extended-A.
export const HEADING_SYMBOLS =
  /[☀-➿⬀-⯿\u{1F300}-\u{1F5FF}\u{1F600}-\u{1F64F}\u{1F680}-\u{1F6FF}\u{1F900}-\u{1F9FF}\u{1FA70}-\u{1FAFF}]/gu;

export function prepareManual(raw: string, imageUrl: (file: string) => string): string {
  let md = raw;
  if (md.startsWith('---')) {
    const end = md.indexOf('\n---', 3);
    if (end > 0) md = md.slice(end + 4).replace(/^\s*\n/, '');
  }
  md = md.replace(/<style>[\s\S]*?<\/style>/g, '');
  md = md.replace(/^(#{1,6}\s+)(.*)$/gm, (_m, hashes: string, rest: string) => {
    const cleaned = rest
      .replace(HEADING_SYMBOLS, '')
      .replace(/\s{2,}/g, ' ')
      .trim();
    return `${hashes}${cleaned}`;
  });
  return md.replace(
    /!\[([^\]]*)\]\(screenshots\/([^)]+)\)/g,
    (_m: string, alt: string, file: string) => `![${alt}](${imageUrl(file)})`,
  );
}
