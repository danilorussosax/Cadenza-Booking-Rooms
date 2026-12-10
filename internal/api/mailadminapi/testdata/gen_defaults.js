'use strict';

/**
 * Genera defaults_1x.json di internal/api/mailadminapi dai modelli
 * predefiniti della 1.x (backend/services/mailTemplateDefaults.js): elenco
 * dei kind nell'ordine di KINDS, etichette (KIND_LABELS) e modelli
 * (DEFAULTS). TestDefaultsComeLa1x lo rigenera e lo confronta col file.
 *
 * Uso: node gen_defaults.js <cartella backend>  > ../defaults_1x.json
 */

const path = require('node:path');

const backend = path.resolve(
  process.argv[2] || path.join(__dirname, '..', '..', '..', '..', 'backend'),
);
const { DEFAULTS, KINDS, KIND_LABELS } = require(
  path.join(backend, 'services/mailTemplateDefaults'),
);

const out = {
  kinds: KINDS,
  labels: KIND_LABELS,
  defaults: Object.fromEntries(
    KINDS.map((k) => [k, { subject: DEFAULTS[k].subject, bodyHtml: DEFAULTS[k].bodyHtml }]),
  ),
};
process.stdout.write(JSON.stringify(out, null, 2) + '\n');
