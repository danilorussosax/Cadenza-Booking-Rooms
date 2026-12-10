import { expect, type APIRequestContext, type APIResponse } from '@playwright/test';

/**
 * Helper dei test di contratto (fase 0 del piano 2.0, docs/v2/PIANO_V2.md).
 *
 * I test parlano solo HTTP: non importano nulla dal backend, così la stessa
 * suite gira contro la 1.x (Node) e contro il backend Go. I dati di partenza
 * sono quelli di e2e/fixtures/seed-e2e.js: il backend Go deve offrire un seed
 * equivalente.
 */

export const PASSWORD = 'Password1!';
export const USERS = {
  admin: 'admin@test.local',
  studente: 'studente@test.local',
  docente: 'docente@test.local',
  pending: 'pending@test.local',
} as const;
export type SeedUser = keyof typeof USERS;

/** Campi che nessuna risposta deve mai esporre (vedi User.toSafeJSON). */
export const SECRET_USER_FIELDS = [
  'passwordHash',
  'twoFaSecretEncrypted',
  'twoFaChallenge',
  'twoFaRecoveryCodes',
  'botBindingChallenge',
] as const;

const tokens = new Map<SeedUser, string>();

export async function login(request: APIRequestContext, who: SeedUser): Promise<string> {
  const cached = tokens.get(who);
  if (cached) return cached;
  const res = await request.post('/api/auth/login', {
    data: { email: USERS[who], password: PASSWORD },
  });
  expect(res.status(), `login ${who}`).toBe(200);
  const body = (await res.json()) as { token: string };
  tokens.set(who, body.token);
  return body.token;
}

export function bearer(token: string): Record<string, string> {
  return { Authorization: `Bearer ${token}` };
}

/** Corpo JSON della risposta, con messaggio chiaro se non è JSON. */
export async function json<T = Record<string, unknown>>(res: APIResponse): Promise<T> {
  const text = await res.text();
  try {
    return JSON.parse(text) as T;
  } catch {
    throw new Error(`risposta non JSON (${res.status()} ${res.url()}): ${text.slice(0, 200)}`);
  }
}

/**
 * Busta d'errore della 1.x: `{ error: string, code?: string, ... }`.
 * Se `code` è indicato deve coincidere: i codici sono il contratto stabile
 * su cui il frontend traduce i messaggi (errors.code.<CODE>).
 */
export async function expectError(
  res: APIResponse,
  status: number,
  code?: string,
): Promise<Record<string, unknown>> {
  expect(res.status(), `status di ${res.url()}`).toBe(status);
  const body = await json(res);
  expect(typeof body.error, 'campo error').toBe('string');
  expect((body.error as string).length).toBeGreaterThan(0);
  if (code) expect(body.code).toBe(code);
  return body;
}

/**
 * Fascia oraria futura e deterministica. Ogni test usa il proprio `dayOffset`
 * (≥ 20, lontano dai dati degli E2E) così i test non si pestano i piedi; chi
 * crea prenotazioni le cancella alla fine, per poter rieseguire la suite
 * sullo stesso server.
 */
export function slot(dayOffset: number, hour: number, minutes = 60) {
  const start = new Date();
  start.setDate(start.getDate() + dayOffset);
  start.setHours(hour, 0, 0, 0);
  const end = new Date(start.getTime() + minutes * 60_000);
  return { startTime: start.toISOString(), endTime: end.toISOString() };
}

export function expectKeys(obj: unknown, keys: readonly string[], label: string): void {
  expect(obj, label).toBeTruthy();
  const present = Object.keys(obj as object);
  const missing = keys.filter((k) => !present.includes(k));
  expect(missing, `${label}: campi mancanti`).toEqual([]);
}

export function expectNoSecrets(user: unknown, label: string): void {
  const present = Object.keys(user as object);
  const leaked = SECRET_USER_FIELDS.filter((k) => present.includes(k));
  expect(leaked, `${label}: campi segreti esposti`).toEqual([]);
}
