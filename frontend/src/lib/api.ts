import i18n from 'i18next';
import type { ApiError } from '@/types';

const TOKEN_KEY = 'conservatory_token';
const USER_KEY = 'conservatory_user';
let sessionVersion = 0;

export const tokenStore = {
  get: () => localStorage.getItem(TOKEN_KEY),
  version: () => sessionVersion,
  invalidateRequests: () => {
    sessionVersion++;
  },
  set: (token: string) => {
    sessionVersion++;
    localStorage.setItem(TOKEN_KEY, token);
  },
  clear: () => {
    sessionVersion++;
    localStorage.removeItem(TOKEN_KEY);
    localStorage.removeItem(USER_KEY);
  },
};

export const userCache = {
  clear: () => localStorage.removeItem(USER_KEY),
  get: (): unknown => {
    const raw = localStorage.getItem(USER_KEY);
    if (!raw) return null;
    try {
      return JSON.parse(raw) as unknown;
    } catch {
      return null;
    }
  },
  set: (user: unknown) => {
    localStorage.setItem(USER_KEY, JSON.stringify(user));
  },
};

export class HttpError extends Error {
  status: number;
  payload: ApiError;

  constructor(status: number, payload: ApiError) {
    super(payload.error || `Errore HTTP ${status}`);
    this.status = status;
    this.payload = payload;
  }
}

interface RequestOptions extends Omit<RequestInit, 'body'> {
  body?: unknown;
  query?: Record<string, unknown>;
  auth?: boolean;
}

function buildUrl(path: string, query?: RequestOptions['query']) {
  const url = new URL(path, window.location.origin);
  if (query) {
    for (const [k, v] of Object.entries(query)) {
      if (v === undefined || v === null || v === '') continue;
      if (typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean') {
        url.searchParams.set(k, String(v));
      }
    }
  }
  // strip origin so the dev proxy still works
  return url.pathname + (url.search ? url.search : '');
}

async function request(path: string, opts: RequestOptions): Promise<Response> {
  const { body, query, auth = true, headers, ...rest } = opts;
  const finalHeaders = new Headers(headers);
  const requestToken = auth ? tokenStore.get() : null;
  const requestVersion = tokenStore.version();

  if (body !== undefined && !(body instanceof FormData)) {
    finalHeaders.set('Content-Type', 'application/json');
  }
  if (auth) {
    if (requestToken) finalHeaders.set('Authorization', `Bearer ${requestToken}`);
  }

  const res = await fetch(buildUrl(path, query), {
    ...rest,
    headers: finalHeaders,
    body: body === undefined ? undefined : body instanceof FormData ? body : JSON.stringify(body),
  });

  if (!res.ok) {
    const text = await res.text();
    const data = text ? safeJson(text) : null;
    const payload: ApiError = (data as ApiError | null) ?? { error: `Errore HTTP ${res.status}` };
    const credentialFailure =
      payload.code === 'WRONG_PASSWORD' || payload.code?.startsWith('TWO_FA_');
    if (
      res.status === 401 &&
      auth &&
      !credentialFailure &&
      requestToken === tokenStore.get() &&
      requestVersion === tokenStore.version()
    ) {
      // Token assente, scaduto o revocato server-side (TOKEN_REVOKED).
      // Pulisci lo stato locale e segnala via evento custom: AuthProvider
      // ascolta l'evento e si occupa di forzare l'unmount + redirect a /login.
      // Solo se la richiesta era autenticata (auth=true): le call pubbliche
      // 401 — improbabili — non devono triggerare il logout globale.
      tokenStore.clear();
      window.dispatchEvent(new CustomEvent('auth:expired', { detail: { code: payload.code } }));
    }
    throw new HttpError(res.status, payload);
  }
  if (auth && (requestToken !== tokenStore.get() || requestVersion !== tokenStore.version())) {
    throw new HttpError(409, {
      code: 'SESSION_CHANGED',
      error: 'Sessione cambiata: risposta ignorata',
    });
  }
  return res;
}

export async function api<T = unknown>(path: string, opts: RequestOptions = {}): Promise<T> {
  const res = await request(path, opts);
  const text = await res.text();
  return (text ? safeJson(text) : null) as T;
}

/** Risorse binarie con la stessa autenticazione e gestione errori delle API JSON. */
export async function apiBlob(path: string, opts: RequestOptions = {}): Promise<Blob> {
  const res = await request(path, opts);
  return res.blob();
}

/**
 * Estrae il nome file da un header Content-Disposition (`filename*=UTF-8''...`
 * oppure `filename="..."`). Il valore viene sanificato (niente separatori di
 * path o caratteri speciali) e troncato a 100 caratteri. Null se assente.
 */
export function filenameFromContentDisposition(header: string | null): string | null {
  if (!header) return null;
  let name: string | null = null;
  const star = /filename\*\s*=\s*utf-8''([^;]+)/i.exec(header);
  if (star?.[1]) {
    try {
      name = decodeURIComponent(star[1].trim());
    } catch {
      name = null;
    }
  }
  if (!name) {
    const plain =
      /filename\s*=\s*"([^"]+)"/i.exec(header) ?? /filename\s*=\s*([^;]+)/i.exec(header);
    name = plain?.[1]?.trim() ?? null;
  }
  if (!name) return null;
  const clean = name.replace(/[/\\?%*:|"<>]/g, '_').slice(0, 100);
  return clean || null;
}

/** Come `apiBlob`, ma restituisce anche il nome file da Content-Disposition (o null). */
export async function apiDownload(
  path: string,
  opts: RequestOptions = {},
): Promise<{ blob: Blob; filename: string | null }> {
  const res = await request(path, opts);
  return {
    blob: await res.blob(),
    filename: filenameFromContentDisposition(res.headers.get('content-disposition')),
  };
}

function safeJson(text: string): unknown {
  try {
    return JSON.parse(text);
  } catch {
    return text;
  }
}

/**
 * Codici "generici" la cui traduzione i18n è un titolo riassuntivo: per questi
 * preferiamo SEMPRE il messaggio specifico del backend (`payload.issues` o
 * `payload.error`), così l'utente vede il motivo reale invece di un'etichetta
 * vaga tipo "Prenotazione non valida".
 *
 * Esempio: il validator booking ritorna code='BOOKING_INVALID' con
 *   error='Durata massima prenotazione: 120 minuti'
 *   issues=['Durata massima prenotazione: 120 minuti']
 * Senza questa lista il dialog mostrava solo la traduzione "Prenotazione non
 * valida" — informazione zero per lo studente.
 */
const GENERIC_CODES_WITH_DETAILS = new Set([
  'BOOKING_INVALID',
  'VALIDATION_FAILED',
  // Codici il cui messaggio server porta il dettaglio essenziale (campo, motivo
  // del canale/upload/invio): la frase i18n resta come fallback se manca `error`.
  'INVALID_FIELD',
  'INVALID_AUDIENCE_TARGET',
  'INVALID_SETTINGS',
  'SETTINGS_INCOMPLETE',
  'UPLOAD_FAILED',
  'SEND_FAILED',
  'AUTO_CONFIGURE_FAILED',
  // Validazione campi (lib/sanitize.js): il server nomina il campo e i valori ammessi.
  'INVALID_ENUM',
  'INVALID_TYPE',
  'OUT_OF_RANGE',
  // Il server riporta i minuti richiesti e le lezioni coinvolte.
  'MIN_INTERVAL_VIOLATED',
  'CALENDAR_IMPACT_CONFIRMATION',
]);

/**
 * Risolve un errore HTTP in una stringa localizzata.
 * Strategia:
 *   1) se il `code` è "generico con dettagli" (es. BOOKING_INVALID), prima
 *      tenta `issues[]` poi `payload.error` (entrambi specifici e già
 *      localizzati lato server);
 *   2) se il backend ha restituito un `code` univoco (es. 'BOOKING_CONFLICT'),
 *      lo si traduce via i18n (`errors.code.<CODE>`), interpolando `payload.params`
 *      ({{var}}) — fallback sul testo backend se la chiave non esiste;
 *   3) altrimenti usa i `details[].message` (validation errors) o `error`;
 *   4) se non è un HttpError, ricorre al `message` o a un fallback localizzato.
 */
export const httpErrorMessage = (err: unknown): string => {
  if (err instanceof HttpError) {
    const code = err.payload.code;
    if (code && GENERIC_CODES_WITH_DETAILS.has(code)) {
      if (err.payload.issues?.length) {
        return err.payload.issues.join(' · ');
      }
      if (err.payload.error) return err.payload.error;
    }
    if (code) {
      const key = `errors.code.${code}`;
      const translated = i18n.t(key, err.payload.params ?? {});
      if (translated && translated !== key) return translated;
    }
    if (err.payload.details?.length) {
      return err.payload.details.map((d) => d.message).join(' · ');
    }
    return err.payload.error || err.message;
  }
  if (err instanceof Error) return err.message;
  return i18n.t('errors.generic');
};
