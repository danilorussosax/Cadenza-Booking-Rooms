'use strict';

/**
 * Servizio email per Cadenza.
 * La configurazione SMTP viene letta da DB (tabella mail_settings)
 * gestita via UI admin. Fallback alle env SMTP_* se la tabella è vuota
 * o disabilitata (utile in sviluppo).
 */

const nodemailer = require('nodemailer');
const dayjs = require('dayjs');
const utc = require('dayjs/plugin/utc');
const timezone = require('dayjs/plugin/timezone');
require('dayjs/locale/it');
dayjs.extend(utc);
dayjs.extend(timezone);
dayjs.locale('it');
const institutionTz = () => require('../lib/institutionTime').getTimezone(); // lettura pigra: il fuso può essere configurato dopo il caricamento
const { decrypt } = require('../lib/crypto');
const { render, renderText } = require('./templateRenderer');
const { DEFAULTS: TEMPLATE_DEFAULTS } = require('./mailTemplateDefaults');
const { isCheckInRequired } = require('../lib/checkInPolicy');
const logger = require('../lib/logger');
const mailContext = require('./mailContext');

let cache = null; // { transporter, from, replyTo, expiresAt }
const CACHE_TTL_MS = 60_000;
let warned = false;

let loadingConfig = null;
async function loadConfig() {
  if (loadingConfig) return loadingConfig;
  loadingConfig = readConfig();
  try {
    return await loadingConfig;
  } finally {
    loadingConfig = null;
  }
}

async function readConfig() {
  if (cache && cache.expiresAt > Date.now()) return cache;
  invalidateCache();

  const { MailSettings } = require('../models');
  const row = await MailSettings.findByPk(1).catch(() => null);

  let host, port, secure, user, pass, from, replyTo;
  // Default 0 = throttle disabilitato (back-compat su DB pre-Fase 3).
  const throttlePerRecipientPerHour = Math.max(0, Number(row?.throttlePerRecipientPerHour) || 0);

  if (row && row.isEnabled && row.host) {
    host = row.host;
    port = row.port || 587;
    secure = !!row.secure;
    user = row.username || undefined;
    pass = row.passwordEncrypted ? decrypt(row.passwordEncrypted) : undefined;
    const fromAddr = row.fromAddress || user;
    from = fromAddr ? (row.fromName ? `${row.fromName} <${fromAddr}>` : fromAddr) : null;
    replyTo = row.replyTo || undefined;
  } else if (process.env.SMTP_HOST) {
    host = process.env.SMTP_HOST;
    port = Number(process.env.SMTP_PORT || 587);
    secure = process.env.SMTP_SECURE === 'true';
    user = process.env.SMTP_USER;
    pass = process.env.SMTP_PASS;
    from = process.env.SMTP_FROM || 'Cadenza <noreply@cadenza.local>';
  } else {
    if (!warned) {
      logger.warn(
        { scope: 'email.config' },
        'no SMTP configuration (DB or env) — email delivery disabled',
      );
      warned = true;
    }
    cache = {
      transporter: null,
      from: null,
      throttlePerRecipientPerHour,
      expiresAt: Date.now() + CACHE_TTL_MS,
    };
    return cache;
  }

  const transporter = nodemailer.createTransport({
    host,
    port,
    secure,
    auth: user ? { user, pass } : undefined,
    // Connection pool: il worker outbox processa più email per tick e
    // il send sincrono di sendSecurityEmail riusa la connessione invece
    // di handshake-are da capo. maxConnections=3 è conservativo per
    // provider con quote stringenti (Gmail ~20 connessioni concorrenti).
    pool: true,
    maxConnections: 3,
    maxMessages: 100,
    connectionTimeout: 5000,
    greetingTimeout: 5000,
    socketTimeout: 10000,
  });

  cache = {
    transporter,
    from: from || 'Cadenza <noreply@cadenza.local>',
    replyTo,
    throttlePerRecipientPerHour,
    expiresAt: Date.now() + CACHE_TTL_MS,
  };
  return cache;
}

function invalidateCache() {
  // Chiudere il pool prima di scartare la cache: nodemailer mantiene
  // connessioni TCP keep-alive che vanno droppate o restano "idle in
  // transaction" lato server SMTP fino al timeout (rischio quota Gmail).
  if (cache?.transporter && typeof cache.transporter.close === 'function') {
    try {
      cache.transporter.close();
    } catch {
      /* swallow: chiusura best-effort */
    }
  }
  cache = null;
}

// Nelle funzioni esposte usiamo `module.exports.loadConfig()` invece della
// chiamata locale a `loadConfig()` così i test possono sostituire il
// transporter via `vi.spyOn(emailService, 'loadConfig').mockResolvedValue(...)`.
// Stesso pattern di reminderScheduler (vedi commento all'inizio di quel file).
async function emailEnabled() {
  const cfg = await module.exports.loadConfig();
  return !!cfg?.transporter;
}

async function getTransporter() {
  const cfg = await module.exports.loadConfig();
  return cfg?.transporter ?? null;
}

async function senderFrom() {
  const cfg = await module.exports.loadConfig();
  return cfg?.from || 'Cadenza <noreply@cadenza.local>';
}

const TYPE_LABEL = {
  studio_individuale: 'Studio individuale',
  lezione: 'Lezione',
  prova: 'Prova',
  concerto: 'Concerto',
  altro: 'Altro',
};

/**
 * Costruisce il contesto da passare al template renderer.
 * Le date sono pre-formattate (locale italiano) per semplicità degli admin.
 */
async function buildBookingContext({ user, booking, extra }) {
  const { Institute } = require('../models');
  const inst = await Institute.findOne({
    attributes: ['name', 'copyright', 'timezone'],
    order: [['id', 'ASC']],
  }).catch(() => null);

  // Timezone dell'istituto (default Europe/Rome): senza questa conversione
  // i timestamp UTC salvati a DB venivano formattati nella TZ del processo
  // Node (UTC sul VPS), risultando sfasati di 1-2h rispetto al frontend che
  // formatta nella TZ del browser dell'utente.
  const tz = inst?.timezone || institutionTz();
  const room = booking.room || {};
  const building = room.building || {};
  const start = dayjs(booking.startTime).tz(tz);
  const end = dayjs(booking.endTime).tz(tz);
  const durMin = Math.max(0, end.diff(start, 'minute'));

  return {
    user: {
      firstName: user.firstName,
      lastName: user.lastName,
      email: user.email,
      matricola: user.matricola || '',
    },
    booking: {
      type: TYPE_LABEL[booking.type] || booking.type,
      purpose: booking.purpose || '',
      cancelReason: booking.cancelReason || '',
      dateLong: start.format('dddd D MMMM YYYY'),
      dateShort: start.format('DD/MM/YYYY'),
      timeRange: `${start.format('HH:mm')} – ${end.format('HH:mm')}`,
      startTime: start.format('HH:mm'),
      endTime: end.format('HH:mm'),
      duration: durMin >= 60 ? `${Math.floor(durMin / 60)}h ${durMin % 60}m` : `${durMin} min`,
    },
    room: {
      name: room.name || '',
      floor: room.floor || '',
      capacity: room.capacity || '',
    },
    building: { name: building.name || '' },
    ...(await mailContext.buildTemplateContext({ institute: inst, timezone: tz })),
    // Campo libero per dati specifici del kind (es. claim_waitlist passa
    // claimUrl + expiresAt). Reso assoluto per i link cliccabili dalle
    // email: prependiamo FRONTEND_URL se i path arrivano relativi.
    extra: normalizeExtra(extra, tz),
  };
}

function normalizeExtra(extra, tz = institutionTz()) {
  if (!extra || typeof extra !== 'object') return {};
  const out = { ...extra };
  const base = (process.env.FRONTEND_URL || process.env.APP_URL || '').replace(/\/$/, '');
  if (out.claimUrl && typeof out.claimUrl === 'string' && out.claimUrl.startsWith('/') && base) {
    out.claimUrl = `${base}${out.claimUrl}`;
  }
  if (out.expiresAt instanceof Date) {
    out.expiresAt = dayjs(out.expiresAt).tz(tz).format('DD MMM YYYY · HH:mm');
  }
  return out;
}

/**
 * Carica il template per il kind, fallback ai defaults se non presente / disabilitato.
 */
async function getTemplate(kind) {
  if (!TEMPLATE_DEFAULTS[kind]) return null;
  const { MailTemplate } = require('../models');
  const row = await MailTemplate.findOne({ where: { kind } }).catch(() => null);
  if (row && row.isEnabled) {
    return { subject: row.subject, bodyHtml: row.bodyHtml };
  }
  return TEMPLATE_DEFAULTS[kind];
}

function escapeHtml(s) {
  return String(s)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

// Mappa kind → flag granulare sull'utente.
// Se l'utente ha disattivato lo specifico tipo, l'email NON parte.
// emailNotifications resta master-switch globale (false = blocca tutto).
const KIND_PREF_FIELD = {
  confirmation: 'notifyOnConfirmation',
  reminder: 'notifyOnReminder',
  cancellation: 'notifyOnCancellation',
  // Ghost cancel è una variante di cancellazione: rispetta lo stesso flag.
  ghost_cancellation: 'notifyOnCancellation',
  // Claim waitlist = "buona notizia, c'è posto" → riusa flag conferma.
  claim_waitlist: 'notifyOnConfirmation',
  // Approvazione: l'utente vede l'esito della richiesta. Mappiamo l'esito
  // positivo su 'notifyOnConfirmation' e quello negativo su
  // 'notifyOnCancellation' per coerenza con i flag esistenti.
  // booking_pending_admin viene inviata all'admin (non all'utente che ha
  // richiesto): nessun mapping qui — l'invio avviene solo se admin ha
  // emailNotifications=true.
  booking_approved: 'notifyOnConfirmation',
  booking_rejected: 'notifyOnCancellation',
};

/**
 * Accoda un'email nell'outbox. INSERT idempotente quando idempotencyKey
 * è valorizzato (vincolo UNIQUE → enqueue duplicato = no-op silenzioso).
 *
 * Il rendering subject/bodyHtml è snapshot al momento dell'enqueue: il
 * worker non rifà template lookup, così retry e idempotency sono
 * deterministici anche se l'admin modifica il template a metà.
 *
 * Restituisce { ok, queued, deduped, id? } per consentire ai chiamanti
 * di sapere se è stata davvero accodata o saltata per dedup.
 */
async function enqueueMail({
  kind,
  to,
  subject,
  html,
  replyTo,
  priority,
  idempotencyKey,
  transaction,
}) {
  if (!to) return { ok: false, queued: false, error: 'missing recipient' };
  if (!subject || !html) return { ok: false, queued: false, error: 'missing subject/html' };

  const finalPriority = typeof priority === 'number' ? priority : 5;
  const { MailOutbox, User } = require('../models');
  const { Op } = require('sequelize');
  const cfg = await module.exports.loadConfig();
  const finalReplyTo = replyTo ?? cfg?.replyTo ?? null;

  // Bounce gate: se il destinatario è un utente con hard-bounce permanente
  // registrato, skippiamo. Le email security (priority=0) bypassano: in caso
  // di typo persistente l'admin vedrà comunque il dead nella coda.
  // Con `transaction` (scrittura atomica col chiamante) i gate sono saltati e
  // gli errori propagano: la mail è parte della transazione di dominio.
  if (finalPriority > 0 && !transaction) {
    try {
      const bounced = await User.findOne({
        where: { email: to, emailBouncedAt: { [Op.ne]: null } },
        attributes: ['id'],
      });
      if (bounced) {
        return { ok: true, queued: false, skipped: 'bounced' };
      }
    } catch {
      /* DB error qui non deve bloccare l'enqueue: best-effort */
    }
  }

  // Throttle gate: priority >= 5 (transactional + bulk) limitata a N invii/h
  // verso lo stesso destinatario. Conta sia 'sent' nell'ultima ora che
  // 'pending' in coda (per evitare di accodarne 50 mentre l'invio reale
  // è ancora a 0). Email security/2FA (priority=0) bypassano sempre.
  const throttle = cfg?.throttlePerRecipientPerHour || 0;
  if (throttle > 0 && finalPriority >= 5 && !transaction) {
    const oneHourAgo = new Date(Date.now() - 60 * 60 * 1000);
    const count = await MailOutbox.count({
      where: {
        to,
        [Op.or]: [{ status: 'pending' }, { status: 'sent', sentAt: { [Op.gte]: oneHourAgo } }],
      },
    });
    if (count >= throttle) {
      logger.info(
        { to, kind, count, throttle, scope: 'email.throttle' },
        'mail enqueue throttled (rate limit per recipient)',
      );
      return { ok: true, queued: false, skipped: 'throttled' };
    }
  }

  try {
    const row = await MailOutbox.create(
      {
        kind,
        to,
        subject,
        bodyHtml: html,
        replyTo: finalReplyTo,
        priority: finalPriority,
        idempotencyKey: idempotencyKey || null,
      },
      transaction ? { transaction } : undefined,
    );
    return { ok: true, queued: true, deduped: false, id: row.id };
  } catch (err) {
    if (transaction) throw err;
    // SequelizeUniqueConstraintError → idempotencyKey già presente: dedup.
    if (err?.name === 'SequelizeUniqueConstraintError') {
      return { ok: true, queued: false, deduped: true };
    }
    logger.error({ err: err.message, to, kind, scope: 'email.enqueue' }, 'enqueue mail failed');
    return { ok: false, queued: false, error: err.message };
  }
}

/**
 * Accoda la notifica di una prenotazione.
 * @param {object} p.user       destinatario: indirizzo e preferenze di notifica
 * @param {object} [p.aboutUser] persona di cui parla la mail ({{user.*}} nel
 *   modello); default = destinatario. Gli avvisi agli admin passano qui il
 *   richiedente, mentre la mail va all'admin.
 */
async function sendBookingEmail({ user, booking, kind, extra, aboutUser }) {
  if (!user?.email || user.emailNotifications === false) return;
  // Preferenza granulare per tipologia (default true se mai impostata)
  const prefField = KIND_PREF_FIELD[kind];
  if (prefField && user[prefField] === false) return;
  // Hard guard: ghost_cancellation parla esplicitamente di check-in mancato
  // ("ricordati di scansionare il QR..."). Non deve mai partire per aule
  // dove il check-in non è effettivamente richiesto (room.requireCheckIn=false
  // o eredita da building.checkInDefault=false), anche se un caller la
  // invocasse per errore.
  if (kind === 'ghost_cancellation' && booking?.room && !isCheckInRequired(booking.room)) return;
  // Idempotency key naturale: stesso booking + stesso kind = stessa email.
  // Per gli announcement bulk il caller passa idempotencyKey custom.
  // Le notifiche al proprietario hanno un solo destinatario; quando la stessa
  // prenotazione avvisa più persone (gli admin) la chiave include il
  // destinatario, altrimenti la dedup ne lascerebbe passare uno solo.
  // aboutUser passato (anche null) = mail per un destinatario diverso dal soggetto.
  const perRecipient = aboutUser !== undefined && user.id != null;
  const idempotencyKey = booking?.id
    ? `booking:${booking.id}:${kind}${perRecipient ? `:to:${user.id}` : ''}`
    : null;
  // buildBookingContext porta già institute/now (nel fuso dell'istituto);
  // institute:null evita di rileggerlo in renderAndQueue.
  const vars = await buildBookingContext({ user: aboutUser || user, booking, extra });
  await mailContext.renderAndQueue(kind, vars, {
    to: user.email,
    institute: null,
    priority: 5,
    idempotencyKey,
  });
}

/**
 * Invia un'email di test arbitraria (usato dalla pagina admin mail-settings).
 * Restituisce { ok: bool, error?: string }.
 */
function smtpHumanError(err) {
  const msg = String(err?.message || err || '');
  // Mismatch porta/protocollo (caso più comune)
  if (
    /wrong version number/i.test(msg) ||
    /SSL routines/i.test(msg) ||
    /unsupported protocol/i.test(msg)
  ) {
    return 'Mismatch porta/protocollo SMTP. Tipicamente: porta 465 richiede TLS implicito (secure ON); porta 587 richiede STARTTLS (secure OFF). Verifica la combinazione.';
  }
  if (/getaddrinfo|ENOTFOUND/i.test(msg)) {
    // Estrai l'host dal messaggio nodemailer ("getaddrinfo ENOTFOUND <host>")
    // per rilevare typo comuni (smpt → smtp) e dare un suggerimento mirato.
    const m = msg.match(/ENOTFOUND\s+(\S+)/i);
    const failedHost = m?.[1];
    if (failedHost && /^smpt\./i.test(failedHost)) {
      const suggested = 'smtp.' + failedHost.slice(5);
      return `Host SMTP non raggiungibile (DNS): "${failedHost}". Sembra un typo: forse intendevi "${suggested}"?`;
    }
    return `Host SMTP non raggiungibile (DNS)${failedHost ? `: "${failedHost}"` : ''}. Controlla il nome del server.`;
  }
  if (/ECONNREFUSED|ETIMEDOUT|ECONNRESET/i.test(msg)) {
    return 'Connessione rifiutata o scaduta. Verifica host, porta e firewall.';
  }
  if (/535|EAUTH|auth/i.test(msg)) {
    return 'Autenticazione SMTP fallita: username o password errati (per Google/Microsoft serve una "App password").';
  }
  if (/self.signed|unable to verify/i.test(msg)) {
    return 'Certificato TLS non verificabile (self-signed). Contatta il provider SMTP.';
  }
  return msg;
}

/**
 * Invia un'email di test arbitraria. Due modalità:
 *   - { to, subject, message }: subject default + body wrappato in HTML semplice
 *     (usato dalla sezione "Test invio" generica)
 *   - { to, subject, html }: invia esattamente subject+html passati (usato per
 *     test dei template renderizzati con sample context)
 *
 * `html` ha precedenza su `message`. Se nessuno dei due, fallback al body
 * generico "Cadenza · email di test".
 */
async function sendTestEmail({ to, subject, message, html }) {
  invalidateCache(); // forza ricarica delle nuove credenziali appena salvate
  const cfg = await module.exports.loadConfig();
  if (!cfg?.transporter) {
    return { ok: false, error: 'Configurazione SMTP mancante o disabilitata' };
  }
  const finalHtml =
    html ||
    `<!doctype html><html><body style="font-family:-apple-system,sans-serif;padding:24px">
        <h2 style="color:#3762aa">Cadenza · email di test</h2>
        <p>${escapeHtml(
          message ||
            'Questo è un messaggio di test inviato dalla pagina amministrazione del server di posta. Se lo ricevi, la configurazione SMTP è corretta.',
        )}</p>
        <p style="color:#9aa5b4;font-size:11px;margin-top:32px">Inviato il ${dayjs().format(
          'DD MMM YYYY · HH:mm:ss',
        )}</p>
      </body></html>`;
  try {
    await cfg.transporter.sendMail({
      from: cfg.from,
      to,
      replyTo: cfg.replyTo,
      subject: subject || 'Test invio email · Cadenza',
      html: finalHtml,
    });
    return { ok: true };
  } catch (err) {
    return {
      ok: false,
      error: smtpHumanError(err),
      raw: err.message || String(err),
    };
  }
}

/**
 * Email "di sicurezza" che NON rispetta le preferenze granulari di notifica
 * (un codice 2FA deve sempre arrivare). Restituisce { ok, error?, queued? }.
 * Usata per: codice 2FA via email, alert sicurezza, recovery flow.
 *
 * Strategia ibrida: tentiamo invio SINCRONO (l'utente sta aspettando il
 * codice OTP in login) e in caso di errore SMTP cadiamo in outbox per
 * non lasciare l'utente a piedi se SMTP fa flap. Il caller riceve
 * comunque ok=true con queued=true.
 */
async function sendSecurityEmail({ to, subject, html }) {
  const cfg = await module.exports.loadConfig();
  if (!cfg?.transporter) {
    // Niente SMTP configurato: enqueue per quando lo sarà.
    const r = await enqueueMail({ kind: 'security', to, subject, html, priority: 0 });
    if (r.queued) return { ok: true, queued: true };
    return { ok: false, error: 'SMTP non configurato' };
  }
  try {
    await cfg.transporter.sendMail({
      from: cfg.from,
      to,
      replyTo: cfg.replyTo,
      subject,
      html,
    });
    return { ok: true };
  } catch (err) {
    logger.warn(
      { err: err.message, to, scope: 'email.security' },
      'security email sync send failed, falling back to outbox',
    );
    const r = await enqueueMail({ kind: 'security', to, subject, html, priority: 0 });
    if (r.queued) return { ok: true, queued: true };
    return { ok: false, error: smtpHumanError(err) };
  }
}

module.exports = {
  emailEnabled,
  sendBookingEmail,
  sendSecurityEmail,
  sendTestEmail,
  enqueueMail,
  invalidateCache,
  getTemplate,
  buildBookingContext,
  // Esposti per altri servizi (es. announcementEmail) che condividono il
  // transporter + il template renderer. Non considerare API pubblica.
  loadConfig,
  render,
  renderText,
  // Esposto per altri servizi che condividono SMTP/cache/from
  // (es. instrumentLoanEmail). Non considerare API pubblica.
  _internal: { loadConfig, getTransporter, senderFrom },
};
