'use strict';

/**
 * Genera il golden di internal/mail con il codice VERO della 1.x: modelli
 * predefiniti (services/mailTemplateDefaults.js), rendering
 * (services/templateRenderer.js) e formattazione delle date in italiano nel
 * fuso dell'istituto (dayjs come buildBookingContext, mailContext.buildContext
 * per now.*). I test Go confrontano il proprio output con questo file.
 *
 * Uso (dalla radice del repo, con i node_modules del backend installati):
 *
 *   node internal/mail/testdata/gen/gen.js
 *
 * Output: internal/mail/testdata/node_golden.json. Deterministico.
 */

const fs = require('node:fs');
const path = require('node:path');

const ROOT = path.resolve(__dirname, '..', '..', '..', '..');
const backend = (p) => path.join(ROOT, 'backend', p);
const req = (p) => require(backend(p));
const fromBackend = (m) => require(require.resolve(m, { paths: [backend('.')] }));

const { DEFAULTS } = req('services/mailTemplateDefaults');
const { render, renderText } = req('services/templateRenderer');
const institutionTime = req('lib/institutionTime');
const mailContext = req('services/mailContext');
const dayjs = fromBackend('dayjs');
dayjs.extend(fromBackend('dayjs/plugin/utc'));
dayjs.extend(fromBackend('dayjs/plugin/timezone'));
fromBackend('dayjs/locale/it');
dayjs.locale('it');

const KINDS = [
  'confirmation',
  'reminder',
  'cancellation',
  'ghost_cancellation',
  'booking_pending_admin',
  'booking_approved',
  'booking_rejected',
];
const templates = Object.fromEntries(KINDS.map((k) => [k, DEFAULTS[k]]));

const ctx = {
  a: `<b>"Ciao" & 'arrivederci'</b>`,
  vuoto: '',
  spazi: ' \t 　﻿ ',
  nel: '\u0085',
  oggetto: {},
  annidato: { b: { c: 'profondo' }, nullo: null },
  conGraffe: '{{a}}',
  emoji: 'Sala 🎻 Ü',
  user: { firstName: "D'Annunzio", lastName: 'Rossi' },
};

const renderTemplates = [
  '{{a}}',
  '{{!a}}',
  '{{  a  }} {{ ! a }} {{ a }} {{\na\t}}',
  '[{{manca}}][{{a.b.c}}][{{user.manca}}][{{annidato.nullo}}][{{annidato.b.c}}]',
  '{{user}} {{oggetto}} {{!annidato}}',
  '{{#if a}}sì{{/if}}|{{#if vuoto}}no{{/if}}|{{#if spazi}}no{{/if}}|{{#if nel}}sì{{/if}}|{{#if oggetto}}sì{{/if}}|{{#if manca}}no{{/if}}|{{#if annidato.nullo}}no{{/if}}',
  '{{ #if a }}A{{ /if }}{{#if a}}B{{/if }}',
  '{{#if a}}1{{/if}}2{{#if vuoto}}3{{/if}}4{{#if a}}5{{/if}}',
  '{{#if a}}x{{#if vuoto}}y{{/if}}z{{/if}}',
  '{{#if a}}\nriga {{a}}\n{{/if}}',
  '{{!conGraffe}} {{conGraffe}}',
  '{{emoji}} {{user.firstName}} {{a..b}} {{.a}} {{a.}} {{#if}} {{}} {{ }}',
  '{{#if a}}aperto senza chiusura {{a}}',
  'Nessun segnaposto & niente escape <qui>',
  '',
];
const renderCases = renderTemplates.map((template) => ({
  template,
  html: render(template, ctx),
  text: renderText(template, ctx),
}));

// Formattazione delle date: stesse espressioni di buildBookingContext.
const instants = [
  ['2026-01-05T08:00:00.000Z', '2026-01-05T09:30:00.000Z'],
  ['2026-03-29T00:30:00.000Z', '2026-03-29T01:30:00.000Z'],
  ['2026-10-25T00:15:00.000Z', '2026-10-25T01:59:59.999Z'],
  ['2026-12-31T23:30:00.000Z', '2027-01-01T00:15:00.000Z'],
  ['2026-06-07T10:00:00.000Z', '2026-06-07T10:59:59.000Z'],
  ['2026-06-07T10:00:00.000Z', '2026-06-07T10:00:00.000Z'],
  ['2026-06-07T10:00:00.000Z', '2026-06-07T09:00:00.000Z'],
  ['2026-02-14T13:05:00.000Z', '2026-02-14T15:10:00.000Z'],
];
const zones = ['Europe/Rome', 'UTC', 'America/New_York', 'Asia/Kolkata'];
const dates = [];
for (const tz of zones) {
  for (const [s, e] of instants) {
    const start = dayjs(new Date(s)).tz(tz);
    const end = dayjs(new Date(e)).tz(tz);
    const durMin = Math.max(0, end.diff(start, 'minute'));
    institutionTime.setClock(new Date(s));
    dates.push({
      tz,
      start: s,
      end: e,
      dateLong: start.format('dddd D MMMM YYYY'),
      dateShort: start.format('DD/MM/YYYY'),
      timeRange: `${start.format('HH:mm')} – ${end.format('HH:mm')}`,
      duration: durMin >= 60 ? `${Math.floor(durMin / 60)}h ${durMin % 60}m` : `${durMin} min`,
      now: null,
    });
  }
}

(async () => {
  // now.* di mailContext (orologio dell'istituto fissato su start).
  for (const d of dates) {
    institutionTime.setClock(new Date(d.start));
    const c = await mailContext.buildTemplateContext({ institute: null, timezone: d.tz });
    d.now = c.now;
  }
  institutionTime.resetClock();
  const out = { templates, ctx, render: renderCases, dates };
  const file = path.resolve(__dirname, '..', 'node_golden.json');
  fs.writeFileSync(file, JSON.stringify(out, null, 2) + '\n');
  console.log(`scritto ${path.relative(ROOT, file)}`);
})();
