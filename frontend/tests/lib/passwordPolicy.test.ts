import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import {
  PASSWORD_MIN_LENGTH,
  PASSWORD_REGEX,
  isValidPassword,
  newPasswordField,
  translateValidation,
} from '@/lib/passwordPolicy';
import { passwordSchema } from '@/pages/profile/schemas';

describe('regola della password', () => {
  it('chiede 10 caratteri, una maiuscola e un numero', () => {
    expect(isValidPassword('Abcdefgh1')).toBe(false); // 9 caratteri
    expect(isValidPassword('abcdefghi1')).toBe(false); // senza maiuscola
    expect(isValidPassword('Abcdefghij')).toBe(false); // senza numero
    expect(isValidPassword('Abcdefghi1')).toBe(true);
  });

  it('il campo zod restituisce le chiavi di auth.validation', () => {
    const short = newPasswordField().safeParse('Abc1');
    expect(short.success).toBe(false);
    expect(short.error?.issues.map((i) => i.message)).toContain('password_min_length');
    const weak = newPasswordField().safeParse('abcdefghijkl');
    expect(weak.error?.issues.map((i) => i.message)).toContain('password_complexity');
  });

  it('il cambio password del profilo non accetta più 8 caratteri', () => {
    const r = passwordSchema.safeParse({ newPassword: 'abcdefgh', confirmPassword: 'abcdefgh' });
    expect(r.success).toBe(false);
    const ok = passwordSchema.safeParse({
      newPassword: 'Abcdefghi1',
      confirmPassword: 'Abcdefghi1',
    });
    expect(ok.success).toBe(true);
  });

  it('translateValidation traduce solo le chiavi', () => {
    const t = (k: string) => `T:${k}`;
    expect(translateValidation(t, 'password_policy')).toBe('T:auth.validation.password_policy');
    expect(translateValidation(t, 'Testo libero.')).toBe('Testo libero.');
    expect(translateValidation(t, undefined)).toBeUndefined();
  });

  it('è la stessa regola del server (routes/auth.js e routes/users.js)', () => {
    for (const file of ['routes/auth.js', 'routes/users.js']) {
      const src = readFileSync(resolve(__dirname, '../../../backend', file), 'utf8');
      expect(src).toContain(`const PASSWORD_MIN_LEN = ${PASSWORD_MIN_LENGTH};`);
      expect(src).toContain(`const PASSWORD_REGEX = ${PASSWORD_REGEX.toString()};`);
    }
  });
});
