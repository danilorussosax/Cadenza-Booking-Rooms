'use strict';

/**
 * Bot: un "giorno" che coincide con il nome di una proprietà di Object
 * (`constructor`, `__proto__`, `toString`, …) va trattato come una data non
 * valida, subito, in /agenda, /libere, /check e /book. Prima il nome era
 * cercato in un oggetto JS e alcuni valori tenevano il processo occupato per
 * secondi prima di fallire.
 */

const { parseDayQuery } = require('../../services/messaging/dateTimeParser');
const readCommands = require('../../services/messaging/readCommands');
const wizard = require('../../services/messaging/bookWizard');
const { createRoom } = require('../factories');

const NAMES = ['constructor', '__proto__', 'toString', 'hasOwnProperty', 'valueOf'];
const FAST_MS = 200;

async function timed(fn) {
  const t0 = performance.now();
  const value = await fn();
  return { value, ms: performance.now() - t0 };
}

describe('bot: nomi di proprietà di Object come giorno', () => {
  beforeEach(async () => {
    await globalThis.resetDatabase();
  });

  it.each(NAMES)('parseDayQuery(%s) → null, subito', async (name) => {
    const { value, ms } = await timed(() => parseDayQuery(name, '2026-05-13'));
    expect(value).toBeNull();
    expect(ms).toBeLessThan(FAST_MS);
  });

  it('i nomi giorno validi funzionano ancora', () => {
    expect(parseDayQuery('venerdì', '2026-05-13')).toBe('2026-05-15');
    expect(parseDayQuery('LUN', '2026-05-13')).toBe('2026-05-18');
  });

  it.each(NAMES)('/agenda %s → data non valida', async (name) => {
    const { value, ms } = await timed(() => readCommands.handleAgenda({ dayQuery: name }));
    expect(value.intent).toBe('agenda');
    expect(value.reply).toContain('non valida');
    expect(ms).toBeLessThan(FAST_MS);
  });

  it.each(NAMES)('/libere %s → data non valida', async (name) => {
    const { value, ms } = await timed(() => readCommands.handleFreeRooms({ argsLine: name }));
    expect(value.intent).toBe('free');
    expect(value.reply).toContain('non valida');
    expect(ms).toBeLessThan(FAST_MS);
  });

  it.each(NAMES)('/check <aula> %s → data non valida', async (name) => {
    const room = await createRoom({ name: 'Aula Prova', code: 'AP1' });
    const { value, ms } = await timed(() =>
      readCommands.handleCheck({ roomQuery: room.name, dayQuery: name }),
    );
    expect(value.intent).toBe('check');
    expect(value.reply).toContain('non valida');
    expect(ms).toBeLessThan(FAST_MS);
  });

  it.each(NAMES)('/book: quando = "%s 14-15" → data non riconosciuta', async (name) => {
    const deps = {
      listActiveBuildings: vi.fn(async () => [{ id: 1, name: 'Storica' }]),
      findRoomByQuery: vi.fn(async () => ({ id: 10, name: 'Aula 1' })),
      listActiveBookingTypes: vi.fn(async () => []),
      finalize: vi.fn(),
    };
    const { value, ms } = await timed(() =>
      wizard.step(
        {
          text: `${name} 14-15`,
          session: {
            state: 'book_room.when',
            slots: { buildingId: 1, buildingName: 'Storica', roomId: 10, roomName: 'Aula 1' },
          },
        },
        deps,
      ),
    );
    expect(value.reply).toContain('non riconosciuti');
    expect(value.session.state).toBe('book_room.when');
    expect(deps.finalize).not.toHaveBeenCalled();
    expect(ms).toBeLessThan(FAST_MS);
  });
});
