import { afterEach, describe, expect, it, vi } from 'vitest';
import { monteOreAdminApi } from '@/api/monteOre';
import { HttpError } from '@/lib/api';

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('monteOreAdminApi.importExcel', () => {
  it('conserva code, params e details dell’errore come gli altri client', async () => {
    const body = {
      error: 'Piano già generato',
      code: 'IMPORT_PLAN_GENERATED',
      params: { teacher: 'Rossi' },
      details: [{ field: 'file', message: 'x' }],
    };
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(new Response(JSON.stringify(body), { status: 400 })),
    );
    const err = await monteOreAdminApi
      .importExcel(new File(['x'], 'p.xlsx'))
      .catch((e: unknown) => e);
    expect(err).toBeInstanceOf(HttpError);
    const http = err as HttpError;
    expect(http.status).toBe(400);
    expect(http.payload).toEqual(body);
  });

  it('senza corpo JSON usa il messaggio generico', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('', { status: 502 })));
    const err = (await monteOreAdminApi
      .importExcel(new File(['x'], 'p.xlsx'))
      .catch((e: unknown) => e)) as HttpError;
    expect(err.payload.error).toBe('Errore HTTP 502');
  });
});
