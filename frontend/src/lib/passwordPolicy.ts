import { z } from 'zod';

/**
 * Regola della password, unica fonte nel frontend. Specchio di
 * backend/routes/auth.js e backend/routes/users.js (PASSWORD_MIN_LEN,
 * PASSWORD_REGEX): almeno 10 caratteri, con almeno una maiuscola e una cifra.
 * Se il server cambia regola, va aggiornato qui e nei testi
 * `auth.validation.password_*` / `auth.fields.password_hint` delle 5 lingue.
 */
export const PASSWORD_MIN_LENGTH = 10;
export const PASSWORD_REGEX = /^(?=.*[A-Z])(?=.*\d).{10,}$/;

/**
 * Campo «nuova password» per zod. I messaggi sono chiavi di
 * `auth.validation.*`: il form le traduce con `translateValidation`.
 */
export function newPasswordField() {
  return z
    .string()
    .min(PASSWORD_MIN_LENGTH, 'password_min_length')
    .regex(PASSWORD_REGEX, 'password_complexity');
}

export function isValidPassword(value: string): boolean {
  return PASSWORD_REGEX.test(value);
}

/** Traduce un messaggio di validazione che è una chiave di `auth.validation.*`. */
export function translateValidation(
  t: (key: string) => string,
  message: string | undefined,
): string | undefined {
  if (!message) return undefined;
  return /^[a-z_]+$/.test(message) ? t(`auth.validation.${message}`) : message;
}
