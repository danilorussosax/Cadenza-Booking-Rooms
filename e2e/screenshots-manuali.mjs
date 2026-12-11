#!/usr/bin/env node
/**
 * Screenshot dei manuali che mostrano la vista di studente e docente (e
 * qualche pagina admin), presi su dati finti.
 *
 * Uso (dalla radice del repository, dopo `npm run build`):
 *   node e2e/screenshots-manuali.mjs
 *
 * Avvia da solo il backend E2E (SQLite in memoria + seed di
 * e2e/fixtures/seed-e2e.js, nessun dato reale), crea via API lo scenario che
 * serve agli scatti (aula con approvazione, prenotazione in attesa, lista
 * d'attesa con slot liberato, avvisi, strumenti), scatta e spegne il server.
 * Gli scatti dell'amministratore su dati reali restano in e2e/screenshots.mjs.
 *
 * Variabili: PORT (default 3277), OUT_DIR (default docs/screenshots).
 */
import { spawn } from 'node:child_process';
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { chromium } from 'playwright';

const __dirname = dirname(fileURLToPath(import.meta.url));
const PORT = Number(process.env.PORT || 3277);
const BASE = `http://localhost:${PORT}`;
const OUT_DIR = process.env.OUT_DIR || resolve(__dirname, '..', 'docs', 'screenshots');
const PASSWORD = 'Password1!';
const QR_TOKEN = 'e2e-room-101-qr-fixed-token-12345'; // fissato dal seed per l'Aula 101
// Consenso ai cookie già dato, così il banner non copre gli scatti: la
// versione è quella della Privacy Policy in vigore nel frontend.
const POLICY_VERSION = /PRIVACY_POLICY_VERSION = '([^']+)'/.exec(
  readFileSync(
    resolve(__dirname, '..', 'frontend', 'src', 'pages', 'legal', 'policyVersions.ts'),
    'utf8',
  ),
)[1];

function startServer() {
  const child = spawn('node', [resolve(__dirname, 'fixtures', 'start-e2e.js')], {
    env: {
      ...process.env,
      NODE_ENV: 'test',
      PORT: String(PORT),
      DB_DIALECT: 'sqlite',
      DB_STORAGE: ':memory:',
      DB_LOGGING: 'false',
      DB_SEED: 'false',
      DB_SYNC_MODE: 'force',
      JWT_SECRET: 'e2e-secret',
      SESSION_SECRET: 'e2e-session',
      BCRYPT_COST: '4',
      DISABLE_RATE_LIMIT: 'true',
    },
    stdio: ['ignore', 'pipe', 'inherit'],
  });
  return new Promise((ok, ko) => {
    const timer = setTimeout(() => ko(new Error('il backend E2E non è partito in 60 s')), 60_000);
    child.stdout.on('data', (d) => {
      if (String(d).includes('backend listening')) {
        clearTimeout(timer);
        ok(child);
      }
    });
    child.on('exit', (code) => ko(new Error(`backend E2E terminato (codice ${code})`)));
  });
}

async function api(method, path, token, body) {
  const res = await fetch(BASE + path, {
    method,
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  });
  const text = await res.text();
  if (!res.ok) throw new Error(`${method} ${path} → ${res.status} ${text.slice(0, 300)}`);
  return text ? JSON.parse(text) : null;
}

const login = async (email) =>
  (await api('POST', '/api/auth/login', null, { email, password: PASSWORD })).token;

/** Inizio di uno slot fra `giorni` giorni alle `ora` (ora di Roma ≈ UTC+1 in inverno). */
function slot(giorni, ora, durataMin = 60) {
  const start = new Date();
  start.setUTCDate(start.getUTCDate() + giorni);
  start.setUTCHours(ora - 1, 0, 0, 0);
  return {
    startTime: start.toISOString(),
    endTime: new Date(start.getTime() + durataMin * 60_000).toISOString(),
  };
}

async function scenario() {
  const admin = await login('admin@test.local');
  const studente = await login('studente@test.local');
  const docente = await login('docente@test.local');

  const { rooms } = await api('GET', '/api/structure/rooms', admin);
  const aula101 = rooms.find((r) => r.name === 'Aula 101');
  const sala = rooms.find((r) => r.name === 'Sala concerti');

  // Aula che richiede l'approvazione della Direzione → prenotazione «in attesa».
  const { room: aulaCoda } = await api('POST', '/api/structure/rooms', admin, {
    buildingId: aula101.buildingId,
    name: 'Aula 205 · Pianoforte a coda',
    floor: 'Primo piano',
    capacity: 4,
    type: 'studio',
    isBookable: true,
    requiresApproval: true,
  });
  await api('POST', '/api/bookings', studente, {
    roomId: aulaCoda.id,
    ...slot(2, 10, 90),
    purpose: 'Studio Chopin',
  });
  await api('POST', '/api/bookings', studente, {
    roomId: aula101.id,
    ...slot(3, 15),
    purpose: 'Esercizio personale',
  });

  // Lista d'attesa: lo slot è occupato, lo studente si mette in coda, chi
  // l'aveva prenotato annulla e allo studente arriva la proposta.
  const occupa = await api('POST', '/api/bookings', admin, {
    roomId: sala.id,
    ...slot(4, 17, 120),
  });
  const { entry } = await api('POST', '/api/bookings/waitlist', studente, {
    roomId: sala.id,
    ...slot(4, 17, 120),
  });
  await api('DELETE', `/api/bookings/${occupa.booking.id}`, admin);
  for (let i = 0; i < 40; i++) {
    const { entries } = await api('GET', '/api/bookings/waitlist/me', studente);
    if (entries.find((e) => e.id === entry.id)?.notifiedAt) break;
    await new Promise((r) => setTimeout(r, 250));
  }

  for (const s of [
    {
      code: 'PF-012',
      name: 'Pianoforte digitale',
      family: 'tastiere',
      brand: 'Yamaha',
      condition: 'ottimo',
    },
    {
      code: 'FL-004',
      name: 'Flauto traverso',
      family: 'fiati_legni',
      brand: 'Pearl',
      condition: 'buono',
    },
    {
      code: 'CH-021',
      name: 'Chitarra classica',
      family: 'corde',
      brand: 'Ramirez',
      condition: 'buono',
    },
  ]) {
    await api('POST', '/api/instruments', admin, { ...s, isLoanable: true });
  }

  for (const a of [
    {
      title: 'Chiusura per le festività',
      body: 'Il Conservatorio resta chiuso dal **24 dicembre al 6 gennaio**: le aule non sono prenotabili in quei giorni.',
      isPinned: true,
    },
    {
      title: 'Nuove aule studio al primo piano',
      body: "Da lunedì è prenotabile l'**Aula 205** con pianoforte a coda: serve l'approvazione della Direzione.",
      isPinned: false,
    },
  ]) {
    await api('POST', '/api/admin/announcements', admin, { ...a, audience: 'all', isActive: true });
  }

  return { admin, studente, docente, aula101, entryId: entry.id };
}

async function main() {
  const server = await startServer();
  const browser = await chromium.launch();
  try {
    const s = await scenario();
    const page = async (token, viewport = { width: 1440, height: 900 }) => {
      const ctx = await browser.newContext({
        viewport,
        locale: 'it-IT',
        timezoneId: 'Europe/Rome',
      });
      await ctx.addInitScript(
        ([t, v]) => {
          localStorage.setItem('conservatory_token', t);
          localStorage.setItem(
            'conservatory_cookie_consent_v1',
            JSON.stringify({
              necessary: true,
              functional: false,
              analytics: false,
              policyVersion: v,
              decidedAt: new Date().toISOString(),
            }),
          );
        },
        [token, POLICY_VERSION],
      );
      return ctx.newPage();
    };
    const scatta = async (p, url, file, opts = {}) => {
      await p.goto(BASE + url, { waitUntil: 'networkidle' });
      await p.waitForTimeout(600);
      await p.screenshot({ path: resolve(OUT_DIR, file), fullPage: !!opts.fullPage });
      console.log(`  ✓ ${file}`);
    };

    const stud = await page(s.studente);
    await scatta(stud, '/my-bookings', 'booking-pending.png');
    await scatta(stud, `/waitlist/claim/${s.entryId}`, 'waitlist-offer.png');
    await scatta(stud, '/instruments', 'instruments-catalog.png');
    await scatta(stud, '/announcements', 'announcements.png');

    // Check-in dal telefono: la prenotazione del docente che il seed mette
    // nella finestra di check-in dell'Aula 101.
    const tel = await page(s.docente, { width: 390, height: 844 });
    await scatta(tel, `/check-in/room/${s.aula101.id}?t=${QR_TOKEN}`, 'checkin-page.png');

    // Il QR esposto in aula: è l'immagine che l'admin stampa.
    const qr = await fetch(`${BASE}/api/structure/rooms/${s.aula101.id}/qr`, {
      headers: { Authorization: `Bearer ${s.admin}` },
    });
    if (!qr.ok) throw new Error(`QR dell'aula: ${qr.status}`);
    writeFileSync(resolve(OUT_DIR, 'qr-code-aula.png'), Buffer.from(await qr.arrayBuffer()));
    console.log('  ✓ qr-code-aula.png');

    // Ruolo dai gruppi Microsoft 365: la card compare nella scheda «Accesso
    // esterno» solo con Microsoft acceso; la accendiamo con la funzione attiva.
    const oauth = await fetch(`${BASE}/api/admin/oauth-settings`, {
      method: 'PUT',
      headers: { Authorization: `Bearer ${s.admin}`, 'Content-Type': 'application/json' },
      body: JSON.stringify({ microsoftEnabled: true, groupGateEnabled: true }),
    });
    if (!oauth.ok) throw new Error(`Impostazioni di accesso: ${oauth.status}`);
    const adm = await page(s.admin);
    await adm.goto(`${BASE}/admin/users?tab=sso`, { waitUntil: 'networkidle' });
    // L'intestazione fissa dell'app coprirebbe il titolo della card.
    await adm.addStyleTag({ content: 'header { position: static !important; }' });
    const titolo = adm.getByText(/ruolo dai gruppi microsoft 365/i).first();
    await titolo.scrollIntoViewIfNeeded();
    await adm.waitForTimeout(600);
    const card = titolo.locator('xpath=ancestor::*[contains(@class,"rounded")][1]');
    await card.screenshot({ path: resolve(OUT_DIR, 'users-m365-group-gate.png') });
    console.log('  ✓ users-m365-group-gate.png');
  } finally {
    await browser.close();
    server.kill();
  }
}

main().catch((err) => {
  console.error(`✗ ${err.message}`);
  process.exit(1);
});
