import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { api, apiBlob, HttpError, httpErrorMessage, tokenStore, userCache } from '@/lib/api';
// Side-effect import: inizializza i18n minimale per i test (httpErrorMessage
// usa `i18n.t(...)`. Senza init il fallback è undefined).
import '../test-utils';
import i18n from 'i18next';

describe('lib/api · tokenStore', () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it('get/set/clear ciclano sul token', () => {
    expect(tokenStore.get()).toBeNull();
    tokenStore.set('abc');
    expect(tokenStore.get()).toBe('abc');
    tokenStore.clear();
    expect(tokenStore.get()).toBeNull();
  });

  it('clear rimuove anche userCache', () => {
    tokenStore.set('t');
    userCache.set({ id: 1 });
    tokenStore.clear();
    expect(userCache.get()).toBeNull();
  });
});

describe('lib/api · userCache', () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it('get → null se nessun valore', () => {
    expect(userCache.get()).toBeNull();
  });

  it('set + get serializza e deserializza', () => {
    userCache.set({ id: 7, role: 'admin' });
    expect(userCache.get()).toEqual({ id: 7, role: 'admin' });
  });

  it('get tollera JSON corrotto restituendo null', () => {
    localStorage.setItem('conservatory_user', '{not-json');
    expect(userCache.get()).toBeNull();
  });
});

describe('lib/api · HttpError', () => {
  it('costruisce un Error con status + payload', () => {
    const e = new HttpError(404, { error: 'Not found', code: 'NOT_FOUND' });
    expect(e).toBeInstanceOf(Error);
    expect(e.status).toBe(404);
    expect(e.payload.code).toBe('NOT_FOUND');
    expect(e.message).toBe('Not found');
  });

  it('senza payload.error usa messaggio default', () => {
    const e = new HttpError(500, {} as never);
    expect(e.message).toMatch(/Errore HTTP 500/);
  });
});

describe('lib/api · api()', () => {
  let fetchSpy: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    localStorage.clear();
    fetchSpy = vi.spyOn(globalThis, 'fetch');
  });

  afterEach(() => {
    fetchSpy.mockRestore();
  });

  function mockOk(body: unknown, status = 200) {
    fetchSpy.mockResolvedValueOnce(
      new Response(body == null ? '' : JSON.stringify(body), { status }),
    );
  }

  function mockErr(payload: unknown, status = 400) {
    fetchSpy.mockResolvedValueOnce(new Response(JSON.stringify(payload), { status }));
  }

  it('scarta anche risposte riuscite appartenenti a una sessione precedente', async () => {
    tokenStore.set('old');
    let complete!: (response: Response) => void;
    fetchSpy.mockReturnValueOnce(
      new Promise<Response>((resolve) => {
        complete = resolve;
      }),
    );
    const pending = api('/api/private');
    const assertion = expect(pending).rejects.toMatchObject({
      payload: { code: 'SESSION_CHANGED' },
    });
    tokenStore.set('new');
    complete(new Response(JSON.stringify({ privateData: 'old account' }), { status: 200 }));
    await assertion;
  });

  it('un 401 tardivo non cancella la nuova sessione', async () => {
    tokenStore.set('old');
    let complete!: (response: Response) => void;
    fetchSpy.mockReturnValueOnce(
      new Promise<Response>((resolve) => {
        complete = resolve;
      }),
    );
    const pending = api('/api/private');
    const assertion = expect(pending).rejects.toBeInstanceOf(HttpError);
    tokenStore.set('new');
    complete(new Response(JSON.stringify({ code: 'TOKEN_REVOKED' }), { status: 401 }));
    await assertion;
    expect(tokenStore.get()).toBe('new');
  });

  it.each(['WRONG_PASSWORD', 'TWO_FA_INVALID_CODE'])(
    'un errore %s non termina la sessione',
    async (code) => {
      tokenStore.set('current');
      mockErr({ code }, 401);
      await expect(api('/api/auth/change-password')).rejects.toBeInstanceOf(HttpError);
      expect(tokenStore.get()).toBe('current');
    },
  );

  it('GET semplice ritorna il JSON parsato', async () => {
    mockOk({ ok: true, items: [1, 2] });
    const out = await api<{ ok: boolean; items: number[] }>('/api/x', { auth: false });
    expect(out).toEqual({ ok: true, items: [1, 2] });
  });

  it('aggiunge Authorization se auth=true e token presente', async () => {
    tokenStore.set('abc');
    mockOk({ ok: true });
    await api('/api/me');
    const [, init] = fetchSpy.mock.calls[0]!;
    const headers = (init as RequestInit).headers as Headers;
    expect(headers.get('Authorization')).toBe('Bearer abc');
  });

  it('NON aggiunge Authorization se auth=false', async () => {
    tokenStore.set('abc');
    mockOk({ ok: true });
    await api('/api/public', { auth: false });
    const [, init] = fetchSpy.mock.calls[0]!;
    const headers = (init as RequestInit).headers as Headers;
    expect(headers.get('Authorization')).toBeNull();
  });

  it('POST con body JSON setta Content-Type e serializza', async () => {
    mockOk({ id: 1 });
    await api('/api/x', { method: 'POST', body: { a: 1 }, auth: false });
    const [, init] = fetchSpy.mock.calls[0]!;
    const headers = (init as RequestInit).headers as Headers;
    expect(headers.get('Content-Type')).toBe('application/json');
    expect(init?.body).toBe(JSON.stringify({ a: 1 }));
  });

  it('FormData: non setta Content-Type (browser fa boundary)', async () => {
    mockOk({});
    const fd = new FormData();
    fd.append('x', '1');
    await api('/api/upload', { method: 'POST', body: fd, auth: false });
    const [, init] = fetchSpy.mock.calls[0]!;
    const headers = (init as RequestInit).headers as Headers;
    expect(headers.get('Content-Type')).toBeNull();
    expect(init?.body).toBe(fd);
  });

  it('query string costruita escludendo undefined/null/empty', async () => {
    mockOk([]);
    await api('/api/list', {
      query: { a: 1, b: 'x', c: undefined, d: null, e: '', f: true },
      auth: false,
    });
    const [url] = fetchSpy.mock.calls[0]!;
    expect(url).toMatch(/a=1/);
    expect(url).toMatch(/b=x/);
    expect(url).toMatch(/f=true/);
    expect(url).not.toMatch(/[?&]c=/);
    expect(url).not.toMatch(/[?&]d=/);
    expect(url).not.toMatch(/[?&]e=/);
  });

  it('risposta empty body → null', async () => {
    fetchSpy.mockResolvedValueOnce(new Response('', { status: 200 }));
    const out = await api('/api/x', { auth: false });
    expect(out).toBeNull();
  });

  it('errore HTTP → throw HttpError con status e payload', async () => {
    mockErr({ error: 'Boom', code: 'BAD' }, 400);
    await expect(api('/api/x', { auth: false })).rejects.toMatchObject({
      status: 400,
      payload: { error: 'Boom', code: 'BAD' },
    });
  });

  it('401 con auth=true: pulisce token + dispatcha auth:expired', async () => {
    tokenStore.set('xxx');
    const listener = vi.fn();
    window.addEventListener('auth:expired', listener);
    mockErr({ error: 'No', code: 'TOKEN_REVOKED' }, 401);
    await expect(api('/api/me')).rejects.toBeInstanceOf(HttpError);
    expect(tokenStore.get()).toBeNull();
    expect(listener).toHaveBeenCalled();
    window.removeEventListener('auth:expired', listener);
  });

  it('401 con auth=false: NON pulisce il token né dispatcha evento', async () => {
    tokenStore.set('xxx');
    const listener = vi.fn();
    window.addEventListener('auth:expired', listener);
    mockErr({ error: 'No' }, 401);
    await expect(api('/api/public', { auth: false })).rejects.toBeInstanceOf(HttpError);
    expect(tokenStore.get()).toBe('xxx');
    expect(listener).not.toHaveBeenCalled();
    window.removeEventListener('auth:expired', listener);
  });

  it('risposta non-JSON viene restituita come stringa', async () => {
    fetchSpy.mockResolvedValueOnce(new Response('not-json-just-text', { status: 200 }));
    const out = await api<unknown>('/api/raw', { auth: false });
    expect(out).toBe('not-json-just-text');
  });

  it('errore senza payload JSON → fallback {error: Errore HTTP N}', async () => {
    fetchSpy.mockResolvedValueOnce(new Response('', { status: 500 }));
    await expect(api('/api/x', { auth: false })).rejects.toMatchObject({
      status: 500,
      payload: { error: expect.stringMatching(/Errore HTTP 500/) },
    });
  });
});

describe('lib/api · httpErrorMessage', () => {
  it('HttpError con code traducibile → testo localizzato (fallback al testo)', () => {
    const err = new HttpError(409, { error: 'Slot occupato', code: 'BOOKING_CONFLICT' });
    const msg = httpErrorMessage(err);
    // In test i18n usa parseMissingKeyHandler → ritorna la chiave letterale,
    // quindi fallback all'error testuale del backend.
    expect(msg).toBe('Slot occupato');
  });

  it('interpola payload.params nella frase i18n del code', () => {
    i18n.addResourceBundle(
      'it',
      'translation',
      { errors: { code: { HOURS_ABOVE_LIMIT: 'Al massimo {{hours}} ore annuali.' } } },
      true,
      true,
    );
    const err = new HttpError(400, {
      error: 'Il contratto consente al massimo 162 ore annuali',
      code: 'HOURS_ABOVE_LIMIT',
      params: { hours: 162 },
    });
    expect(httpErrorMessage(err)).toBe('Al massimo 162 ore annuali.');
  });

  it('code con dettagli essenziali nel messaggio server → vince il server anche se tradotto', () => {
    i18n.addResourceBundle(
      'it',
      'translation',
      { errors: { code: { MIN_INTERVAL_VIOLATED: 'Serve un intervallo minimo.' } } },
      true,
      true,
    );
    const err = new HttpError(400, {
      error: 'Devono passare almeno 30 minuti tra una prenotazione e l’altra (gap attuale: 10 min)',
      code: 'MIN_INTERVAL_VIOLATED',
    });
    expect(httpErrorMessage(err)).toBe(
      'Devono passare almeno 30 minuti tra una prenotazione e l’altra (gap attuale: 10 min)',
    );
    // senza messaggio server resta la frase tradotta come riserva
    expect(httpErrorMessage(new HttpError(400, { error: '', code: 'MIN_INTERVAL_VIOLATED' }))).toBe(
      'Serve un intervallo minimo.',
    );
  });

  it('code senza chiave i18n → fallback al messaggio del server (params ignorati)', () => {
    const err = new HttpError(400, {
      error: 'Messaggio server',
      code: 'CODE_SENZA_TRADUZIONE',
      params: { hours: 1 },
    });
    expect(httpErrorMessage(err)).toBe('Messaggio server');
  });

  it('HttpError con details[] → unisce i message', () => {
    const err = new HttpError(422, {
      error: 'val',
      details: [
        { path: 'a', message: 'manca a' },
        { path: 'b', message: 'manca b' },
      ],
    });
    expect(httpErrorMessage(err)).toContain('manca a');
    expect(httpErrorMessage(err)).toContain('manca b');
  });

  it('HttpError senza code né details: usa payload.error', () => {
    const err = new HttpError(500, { error: 'BOOM' });
    expect(httpErrorMessage(err)).toBe('BOOM');
  });

  it('Error generico: usa message', () => {
    expect(httpErrorMessage(new Error('net down'))).toBe('net down');
  });

  it('input non-Error: ricorre al fallback i18n', () => {
    expect(httpErrorMessage('plain string')).toBeTypeOf('string');
    expect(httpErrorMessage(null)).toBeTypeOf('string');
  });
});

describe('lib/api · apiBlob()', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    localStorage.clear();
  });

  it('scarica il PNG inviando il JWT senza esporlo nella URL', async () => {
    tokenStore.set('qr-session');
    const bytes = new Uint8Array([137, 80, 78, 71]);
    const fetchSpy = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValue(new Response(bytes, { headers: { 'Content-Type': 'image/png' } }));
    const png = await apiBlob('/api/structure/rooms/1/qr', { query: { v: 'updated' } });
    expect(png.type).toBe('image/png');
    expect(new Uint8Array(await png.arrayBuffer())).toEqual(bytes);
    const [url, init] = fetchSpy.mock.calls[0]!;
    expect(url).toBe('/api/structure/rooms/1/qr?v=updated');
    expect(new Headers(init?.headers).get('Authorization')).toBe('Bearer qr-session');
  });

  it('401 invalida la sessione anziché scaricare un JSON come immagine', async () => {
    tokenStore.set('expired');
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ error: 'Sessione scaduta', code: 'TOKEN_REVOKED' }), {
        status: 401,
      }),
    );
    const expired = vi.fn();
    window.addEventListener('auth:expired', expired);
    try {
      await expect(apiBlob('/api/structure/rooms/1/qr')).rejects.toMatchObject({
        status: 401,
        payload: { code: 'TOKEN_REVOKED' },
      });
      expect(tokenStore.get()).toBeNull();
      expect(expired).toHaveBeenCalledOnce();
    } finally {
      window.removeEventListener('auth:expired', expired);
    }
  });
});
