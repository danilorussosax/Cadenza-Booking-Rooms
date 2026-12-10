'use strict';

/**
 * Unit test per lib/checkInPolicy.isCheckInRequired.
 *
 * Cascata da verificare:
 *   1. room.requireCheckIn esplicito (true/false) → vince sempre
 *   2. fallback: building.checkInDefault
 *   3. fallback ultimo: false
 */

const { isCheckInRequired, qrProofError } = require('../../lib/checkInPolicy');

describe('isCheckInRequired — cascata Building → Room', () => {
  it('room.requireCheckIn=true vince anche se building.checkInDefault=false', () => {
    const room = { requireCheckIn: true, building: { checkInDefault: false } };
    expect(isCheckInRequired(room)).toBe(true);
  });

  it('room.requireCheckIn=false vince anche se building.checkInDefault=true', () => {
    const room = { requireCheckIn: false, building: { checkInDefault: true } };
    expect(isCheckInRequired(room)).toBe(false);
  });

  it('room.requireCheckIn=null eredita building.checkInDefault=true', () => {
    const room = { requireCheckIn: null, building: { checkInDefault: true } };
    expect(isCheckInRequired(room)).toBe(true);
  });

  it('room.requireCheckIn=null eredita building.checkInDefault=false', () => {
    const room = { requireCheckIn: null, building: { checkInDefault: false } };
    expect(isCheckInRequired(room)).toBe(false);
  });

  it('room.requireCheckIn=null + building null → false (safer default)', () => {
    const room = { requireCheckIn: null, building: null };
    expect(isCheckInRequired(room)).toBe(false);
  });

  it('room=null → false (safer default)', () => {
    expect(isCheckInRequired(null)).toBe(false);
    expect(isCheckInRequired(undefined)).toBe(false);
  });

  it('parametro building (override) ha precedenza su room.building', () => {
    const room = { requireCheckIn: null, building: { checkInDefault: false } };
    // Caller passa esplicitamente un building diverso → vince quello passato.
    expect(isCheckInRequired(room, { checkInDefault: true })).toBe(true);
  });

  it('room.requireCheckIn=undefined si comporta come null (eredita)', () => {
    const room = { building: { checkInDefault: true } };
    expect(isCheckInRequired(room)).toBe(true);
  });
});

describe('qrProofError — prova di presenza con il QR dell’aula', () => {
  const room = { qrToken: 'a1b2c3d4e5f60718293a4b5c6d7e8f90' };

  it('token corretto → nessun errore', () => {
    expect(qrProofError(room, room.qrToken)).toBeNull();
    expect(qrProofError(room, `  ${room.qrToken}  `)).toBeNull();
  });

  it.each([undefined, null, '', '   ', 42, {}])('token assente (%p) → CHECKIN_QR_REQUIRED', (t) => {
    expect(qrProofError(room, t)).toBe('CHECKIN_QR_REQUIRED');
  });

  it('token assente ammesso solo con allowWithoutQr (admin approvato)', () => {
    expect(qrProofError(room, undefined, { allowWithoutQr: true })).toBeNull();
  });

  it('token sbagliato → CHECKIN_INVALID_QR_TOKEN, anche con allowWithoutQr', () => {
    expect(qrProofError(room, 'x'.repeat(32))).toBe('CHECKIN_INVALID_QR_TOKEN');
    expect(qrProofError(room, 'corto', { allowWithoutQr: true })).toBe('CHECKIN_INVALID_QR_TOKEN');
    expect(qrProofError({ qrToken: null }, 'qualcosa')).toBe('CHECKIN_INVALID_QR_TOKEN');
    expect(qrProofError(null, 'qualcosa')).toBe('CHECKIN_INVALID_QR_TOKEN');
  });
});
