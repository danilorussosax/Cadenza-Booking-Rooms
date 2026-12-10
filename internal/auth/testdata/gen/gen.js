'use strict';

/**
 * Genera le fixture incrociate di internal/auth con le librerie Node VERE del
 * backend 1.x (jsonwebtoken, bcryptjs): i test Go verificano che la 2.0
 * accetti e rifiuti esattamente ciò che accetta e rifiuta la 1.x.
 *
 * Uso (dalla radice del repo, con i node_modules del backend installati):
 *
 *   NODE_PATH=backend/node_modules node internal/auth/testdata/gen/gen.js
 *
 * Output: internal/auth/testdata/tokens.json e passwords.json. L'esito
 * atteso di ogni caso è quello calcolato da Node (jwt.verify con
 * algorithms: ['HS256'], bcrypt.compareSync), non scritto a mano.
 * Deterministico: orologio e sali bcrypt sono fissi.
 */

const crypto = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');

const jwt = require('jsonwebtoken');
const bcrypt = require('bcryptjs');

const OUT_DIR = path.resolve(__dirname, '..');
const SECRET = 'cadenza-fixture-secret';
const OTHER_SECRET = 'un-altro-segreto';
// 2025-12-06T05:46:40Z: istante fisso di firma.
const T = 1765000000;

/** Versione di un pacchetto risolto (bcryptjs non esporta package.json). */
function versionOf(name) {
  let dir = path.dirname(require.resolve(name));
  while (!fs.existsSync(path.join(dir, 'package.json')) || path.basename(dir) !== name) {
    dir = path.dirname(dir);
  }
  return JSON.parse(fs.readFileSync(path.join(dir, 'package.json'), 'utf8')).version;
}

const versions = {
  jsonwebtoken: versionOf('jsonwebtoken'),
  bcryptjs: versionOf('bcryptjs'),
  node: process.version,
};

// ---------------------------------------------------------------- JWT ----

/** Firma come signToken / signPre2faToken della 1.x, con Date.now fissato. */
function signAt(iat, payload, secret, options) {
  const realNow = Date.now;
  Date.now = () => iat * 1000;
  try {
    return jwt.sign(payload, secret, options);
  } finally {
    Date.now = realNow;
  }
}

const b64url = (buf) => Buffer.from(buf).toString('base64url');

/** Token costruito a mano (header arbitrario), firmato HMAC con `hmacAlg`. */
function craft(header, payload, { secret = SECRET, hmacAlg = 'sha256', signature } = {}) {
  const input = `${b64url(JSON.stringify(header))}.${b64url(JSON.stringify(payload))}`;
  const sig =
    signature !== undefined
      ? signature
      : crypto.createHmac(hmacAlg, secret).update(input).digest('base64url');
  return `${input}.${sig}`;
}

/** Esito di jwt.verify della 1.x all'istante `now` (secondi). */
function nodeVerify(token, now) {
  try {
    const payload = jwt.verify(token, SECRET, { algorithms: ['HS256'], clockTimestamp: now });
    return { ok: true, payload };
  } catch (err) {
    return { ok: false, error: `${err.name}: ${err.message}` };
  }
}

const docente = { id: 42, email: 'docente@test.local', role: 'docente', tokenVersion: 3 };
const studente = { id: 7, email: 'studente+è@test.local', role: 'studente', tokenVersion: 0 };
const sessionToken = signAt(T, docente, SECRET, { expiresIn: '2h' });

// Firme da riprodurre byte per byte in Go (Tokens.Sign / SignPre2FA).
const signCases = [
  { name: 'sessione 2h', user: docente, expiresIn: '2h' },
  { name: 'sessione 30m', user: studente, expiresIn: '30m' },
  {
    name: 'sessione 1d admin',
    user: { id: 1, email: 'admin@test.local', role: 'admin', tokenVersion: 12 },
    expiresIn: '1d',
  },
  { name: 'sessione 1.5h', user: docente, expiresIn: '1.5h' },
  // `ms` legge i numeri senza unità come millisecondi: 7200 → 7 secondi.
  { name: 'numero senza unità = millisecondi', user: docente, expiresIn: '7200' },
  {
    name: 'email con caratteri HTML',
    user: { id: 9, email: 'a<b>&c@test.local', role: 'docente', tokenVersion: 1 },
    expiresIn: '2h',
  },
].map((c) => ({
  ...c,
  iat: T,
  token: signAt(T, { ...c.user }, SECRET, { expiresIn: c.expiresIn }),
}));
signCases.push({
  name: 'pre-2FA',
  pre2fa: true,
  user: { id: 42, tokenVersion: 3 },
  iat: T,
  expiresIn: '5m',
  token: signAt(T, { id: 42, tokenVersion: 3, tfa: 'pre' }, SECRET, { expiresIn: '5m' }),
});

const hs = { alg: 'HS256', typ: 'JWT' };
const base = { ...docente, iat: T, exp: T + 7200 };
const [h0, p0] = sessionToken.split('.');

// Casi di verifica: `now` è l'istante (secondi) a cui valutare il token.
// `goDiffers` marca le differenze VOLUTE della 2.0 rispetto alla 1.x.
const verifyCases = [
  { name: 'sessione valida', token: sessionToken, now: T + 60 },
  { name: 'sessione valida un secondo prima di exp', token: sessionToken, now: T + 7199 },
  { name: 'scaduto esattamente a exp', token: sessionToken, now: T + 7200 },
  { name: 'scaduto da tempo', token: sessionToken, now: T + 86400 },
  {
    name: 'tokenVersion 0',
    token: signAt(T, { ...studente }, SECRET, { expiresIn: '30m' }),
    now: T + 1,
  },
  {
    name: 'legacy senza tokenVersion (firma valida)',
    token: signAt(T, { id: 42, email: docente.email, role: 'docente' }, SECRET, {
      expiresIn: '2h',
    }),
    now: T + 1,
  },
  {
    name: 'tokenVersion vecchia (firma valida, revoca nel middleware)',
    token: signAt(T, { ...docente, tokenVersion: 2 }, SECRET, { expiresIn: '2h' }),
    now: T + 1,
  },
  {
    name: 'pre-2FA (firma valida)',
    token: signAt(T, { id: 42, tokenVersion: 3, tfa: 'pre' }, SECRET, { expiresIn: '5m' }),
    now: T + 1,
  },
  {
    name: 'segreto sbagliato',
    token: signAt(T, { ...docente }, OTHER_SECRET, { expiresIn: '2h' }),
    now: T + 1,
  },
  {
    name: 'alg none senza firma',
    token: jwt.sign({ ...base }, null, { algorithm: 'none' }),
    now: T + 1,
  },
  {
    name: 'alg none con firma HS256 valida',
    token: craft({ alg: 'none', typ: 'JWT' }, base),
    now: T + 1,
  },
  {
    name: 'HS384 stesso segreto',
    token: signAt(T, { ...docente }, SECRET, { algorithm: 'HS384', expiresIn: '2h' }),
    now: T + 1,
  },
  {
    name: 'HS512 stesso segreto',
    token: signAt(T, { ...docente }, SECRET, { algorithm: 'HS512', expiresIn: '2h' }),
    now: T + 1,
  },
  {
    name: 'header RS256 con HMAC (alg confusion)',
    token: craft({ alg: 'RS256', typ: 'JWT' }, base),
    now: T + 1,
  },
  {
    name: 'payload manomesso (ruolo admin)',
    token: `${h0}.${b64url(JSON.stringify({ ...base, role: 'admin' }))}.${sessionToken.split('.')[2]}`,
    now: T + 1,
  },
  { name: 'firma vuota', token: `${h0}.${p0}.`, now: T + 1 },
  {
    name: 'nbf nel futuro',
    token: signAt(T, { ...docente }, SECRET, { expiresIn: '2h', notBefore: '10m' }),
    now: T + 60,
  },
  {
    name: 'nbf raggiunto',
    token: signAt(T, { ...docente }, SECRET, { expiresIn: '2h', notBefore: '10m' }),
    now: T + 600,
  },
  { name: 'exp non numerico', token: craft(hs, { ...docente, iat: T, exp: 'domani' }), now: T + 1 },
  {
    name: 'senza exp',
    token: signAt(T, { ...docente }, SECRET, {}),
    now: T + 1,
    goDiffers: 'la 2.0 richiede exp; la 1.x non ne emette mai senza',
  },
  { name: 'non un JWT', token: 'non-un-jwt', now: T + 1 },
  { name: 'due segmenti', token: `${h0}.${p0}`, now: T + 1 },
  {
    name: 'header non JSON',
    token: `${b64url('nope')}.${p0}.${sessionToken.split('.')[2]}`,
    now: T + 1,
  },
].map((c) => ({ ...c, node: nodeVerify(c.token, c.now) }));

// Un token firmato dal Go (Tokens.Sign, stessi iat/ttl) deve essere accettato
// da jsonwebtoken: se cambia la firma Go, rigenerare questo valore.
const GO_SIGNED =
  'eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJpZCI6NywiZW1haWwiOiJnb0B0ZXN0LmxvY2FsIiwicm9sZSI6ImFkbWluIiwidG9rZW5WZXJzaW9uIjoyLCJpYXQiOjE3NjUwMDAwMDAsImV4cCI6MTc2NTAwNzIwMH0.LpAfVY3vzO3Ay3nD8GeAcpndsBiEBBbFaYUvkXnFlvg';
const goSigned = nodeVerify(GO_SIGNED, T + 1);
if (!goSigned.ok)
  throw new Error(`jsonwebtoken rifiuta il token firmato dal Go: ${goSigned.error}`);

// ----------------------------------------------------------- bcrypt ------

/** Sale deterministico: 16 byte da SHA-256(label), codifica bcrypt. */
function salt(prefix, cost, label) {
  const bytes = crypto.createHash('sha256').update(label).digest().subarray(0, 16);
  return `$${prefix}$${String(cost).padStart(2, '0')}$${bcrypt.encodeBase64(Array.from(bytes), 16)}`;
}

const A72 = 'a'.repeat(72);
const passwordCases = [
  {
    name: 'ascii $2b$ costo 4',
    password: 'Test1234!',
    prefix: '2b',
    cost: 4,
    wrong: ['test1234!', 'Test1234', 'Test1234! ', ''],
  },
  {
    name: 'ascii $2a$ costo 4',
    password: 'Test1234!',
    prefix: '2a',
    cost: 4,
    wrong: ['Test1234?'],
  },
  {
    name: 'ascii $2y$ costo 4',
    password: 'Test1234!',
    prefix: '2y',
    cost: 4,
    wrong: ['Test1234?'],
  },
  { name: 'costo 10', password: 'Password1', prefix: '2b', cost: 10, wrong: ['Password2'] },
  {
    name: 'costo 12 (default produzione)',
    password: 'Password1',
    prefix: '2b',
    cost: 12,
    wrong: ['password1'],
  },
  {
    name: 'accenti ed euro',
    password: 'Pässwörd€1',
    prefix: '2b',
    cost: 4,
    wrong: ['Passwörd€1', 'Pässwörd€'],
  },
  {
    name: 'emoji (coppia surrogata)',
    password: '🎹Pianoforte1',
    prefix: '2b',
    cost: 4,
    wrong: ['Pianoforte1'],
  },
  { name: 'vuota', password: '', prefix: '2b', cost: 4, wrong: ['a', '\u0000'] },
  // bcrypt usa solo i primi 72 byte: le password più lunghe coincidono.
  {
    name: '72 byte',
    password: A72,
    prefix: '2b',
    cost: 4,
    wrong: ['a'.repeat(71)],
    alsoRight: [`${A72}b`, `${A72}${'x'.repeat(50)}`],
  },
  {
    name: '100 byte',
    password: 'P1' + 'x'.repeat(98),
    prefix: '2b',
    cost: 4,
    wrong: ['P1' + 'x'.repeat(69)],
    alsoRight: ['P1' + 'x'.repeat(70) + 'diverso'],
  },
  // Taglio a metà di un carattere multibyte (71 'a' + 'é' = 73 byte).
  {
    name: 'taglio dentro un carattere UTF-8',
    password: 'a'.repeat(71) + 'é',
    prefix: '2b',
    cost: 4,
    wrong: ['a'.repeat(71)],
    alsoRight: ['a'.repeat(71) + 'è'],
  },
].map((c) => {
  const hash = bcrypt.hashSync(c.password, salt(c.prefix, c.cost, c.name));
  const checks = [c.password, ...(c.alsoRight || []), ...c.wrong].map((p) => ({
    password: p,
    match: bcrypt.compareSync(p, hash),
  }));
  return { name: c.name, hash, checks };
});

// Hash prodotti dal Go (HashPassword, costo 4): bcryptjs deve accettarli.
const goHashes = [
  { password: 'Test1234!', hash: '$2a$04$sQrBFJXPGX.yNC4p/Tt.g.4//exx6D7cjhG.78NlE4JPJuacXMyVO' },
  {
    password: 'Pässwörd€1 🎹',
    hash: '$2a$04$oS1voG616RNAb8D89O38Hu3LiItEsF79wjxjB2WWa0OYJRlRE.XnK',
  },
];
for (const g of goHashes) {
  if (!bcrypt.compareSync(g.password, g.hash)) {
    throw new Error(`bcryptjs rifiuta l'hash prodotto dal Go per ${JSON.stringify(g.password)}`);
  }
}
passwordCases.push(
  ...goHashes.map((g) => ({
    name: `hash Go ${JSON.stringify(g.password)}`,
    hash: g.hash,
    checks: [
      { password: g.password, match: true },
      { password: g.password + '!', match: bcrypt.compareSync(g.password + '!', g.hash) },
    ],
  })),
);

// Hash non validi: la 1.x risponde false (o lancia, trattato come rifiuto).
const invalidHashes = [
  '',
  'non-un-hash',
  passwordCases[0].hash.slice(0, 59),
  '$3b$04$' + 'a'.repeat(53),
].map((hash) => {
  let match;
  try {
    match = bcrypt.compareSync('Test1234!', hash);
  } catch {
    match = false;
  }
  return { hash, password: 'Test1234!', match };
});

// ------------------------------------------------------------ output -----

function write(name, data) {
  fs.writeFileSync(path.join(OUT_DIR, name), JSON.stringify(data, null, 2) + '\n');
  console.log(`scritto testdata/${name}`);
}

write('tokens.json', {
  generatedBy: 'internal/auth/testdata/gen/gen.js',
  versions,
  secret: SECRET,
  signCases,
  verifyCases,
  goSigned: { token: GO_SIGNED, node: goSigned },
});
write('passwords.json', {
  generatedBy: 'internal/auth/testdata/gen/gen.js',
  versions,
  cases: passwordCases,
  invalidHashes,
});
