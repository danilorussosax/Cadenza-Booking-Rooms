import { describe, expect, it } from 'vitest';
import it_ from '@/i18n/locales/it.json';
import en from '@/i18n/locales/en.json';
import es from '@/i18n/locales/es.json';
import de from '@/i18n/locales/de.json';
import fr from '@/i18n/locales/fr.json';

/**
 * maxHoursPerDay è il totale delle ore del giorno (backend
 * monteOreDailyValidator, Z2): l'etichetta non deve parlare di ore consecutive.
 */
describe('etichetta «max ore in un giorno»', () => {
  it.each([
    ['it', it_],
    ['en', en],
    ['es', es],
    ['de', de],
    ['fr', fr],
  ])('%s: parla di totale, non di ore consecutive', (_lang, locale) => {
    const label = locale.admin.monte_ore_settings.daily.max_hours_per_day;
    expect(label).not.toMatch(/consecutiv|aufeinander|consécutiv/i);
    expect(label).toMatch(/total|gesamt/i);
  });
});
