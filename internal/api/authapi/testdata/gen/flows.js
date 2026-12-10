'use strict';

/**
 * Genera i golden dei flussi di autenticazione con il codice VERO della 1.x:
 *
 *   - normalizeEmail e isLength di validator.js (sanificatore e validatori
 *     di POST /register e /forgot-password);
 *   - parseAllowedDomains/isEmailAllowed (lib/emailDomainPolicy.js) e
 *     defaultRulesFromSettings/resolveCadenzaRole (lib/group-role-map.js);
 *   - decrypt di lib/crypto.js su valori cifrati con una chiave nota;
 *   - il modello predefinito password_reset (services/mailTemplateDefaults.js).
 *
 * Uso (dalla radice del repo, con i node_modules del backend installati):
 *
 *   node internal/api/authapi/testdata/gen/flows.js
 *
 * Output: internal/api/authapi/testdata/node_flows_golden.json e
 * internal/oauth/testdata/node_policy_golden.json e
 * internal/settingscrypt/testdata/node_crypto_golden.json. Deterministico
 * tranne i valori cifrati (IV casuale), che i test decifrano soltanto.
 */

const fs = require('node:fs');
const path = require('node:path');

const ROOT = path.resolve(__dirname, '..', '..', '..', '..', '..');
const backend = (p) => path.join(ROOT, 'backend', p);
const fromBackend = (m) => require(require.resolve(m, { paths: [backend('.')] }));

const validator = fromBackend('validator');
const { parseAllowedDomains, isEmailAllowed } = require(backend('lib/emailDomainPolicy'));
const { defaultRulesFromSettings, resolveCadenzaRole } = require(backend('lib/group-role-map'));
const { encrypt, deriveKey } = require(backend('lib/crypto'));
const { DEFAULTS } = require(backend('services/mailTemplateDefaults'));

const emails = [
  'Mario.Rossi@Example.IT',
  'm.a.r.i.o+tag@Gmail.com',
  'm..a.rio@googlemail.com',
  '+solo@gmail.com',
  '.@gmail.com',
  'Nome+X@iCloud.com',
  'a+b@me.com',
  'Pippo+Pluto@Hotmail.IT',
  'x+y@outlook.com',
  'Nome-Cognome-alias@yahoo.it',
  'solo-@ymail.com',
  'Ivan@Yandex.KZ',
  'Ivan@ya.ru',
  'üser@Example.com',
  'utente@studenti.conservatorio.it',
  'A@B@gmail.com',
];

const lengths = [
  '',
  'abc',
  'Password1!',
  'Pässwörd1!',
  '😀😀😀😀😀1Aaaa',
  'e️️x1Aaaaaaaa',
  'Aa1 aaaaaaaa',
];

const domainLists = [
  null,
  '',
  'studenti.unimi.it, docenti.unimi.it',
  ' @Conservatorio.IT ;; esempio.it\tesempio.it ',
  'a.it,,b.it',
];
const domainEmails = [
  'mario@conservatorio.it',
  'mario@CONSERVATORIO.IT',
  'mario@studenti.unimi.it',
  'mario@altro.it',
  'senza-chiocciola',
  'finale@',
  'a@b@a.it',
  'x@ esempio.it ',
];

const settingsVariants = [
  null,
  {},
  { groupDirezione: 'Consiglio', groupDocenti: '  ', groupStudenti: '' },
  { groupAmministrazione: 'Segreteria Didattica' },
];
const groupSets = [
  [],
  ['docenti'],
  ['Studenti', 'DOCENTI'],
  [' direzione ', 'studenti'],
  ['consiglio', 'docenti'],
  ['segreteria didattica'],
  ['sconosciuto'],
];
const customRules = [
  { groupDisplayName: ' docenti ', role: 'studente', priority: 3 },
  { groupDisplayName: 'Direzione', role: 'docente', priority: 10 },
  { groupDisplayName: '   ', role: 'admin', priority: 1 },
  { groupDisplayName: 'Studenti', role: 'docente', priority: 3 },
];

const key = 'chiave-di-test-per-le-impostazioni';
const plains = ['segreto-client-google', 'àèìòù € 😀', 'x'];

const flows = {
  normalizeEmail: emails.map((e) => [e, validator.isEmail(e), validator.normalizeEmail(e)]),
  isLength: lengths.map((s) => [
    s,
    validator.isLength(s, { min: 10 }),
    validator.isLength(s, { max: 10 }),
  ]),
  passwordResetTemplate: DEFAULTS.password_reset,
};
const policy = {
  domains: domainLists.flatMap((list) =>
    domainEmails.map((email) => ({
      list,
      parsed: parseAllowedDomains(list),
      email,
      allowed: isEmailAllowed(email, parseAllowedDomains(list)),
    })),
  ),
  roles: [
    ...settingsVariants.flatMap((settings) =>
      groupSets.map((groups) => ({
        settings,
        custom: false,
        groups,
        rules: defaultRulesFromSettings(settings),
        role: resolveCadenzaRole(groups, defaultRulesFromSettings(settings)),
      })),
    ),
    ...groupSets.map((groups) => ({
      settings: null,
      custom: true,
      groups,
      rules: customRules,
      role: resolveCadenzaRole(groups, customRules),
    })),
  ],
};
const crypto = { key, values: plains.map((p) => [p, encrypt(p, deriveKey(key))]) };

fs.writeFileSync(
  path.join(ROOT, 'internal/api/authapi/testdata/node_flows_golden.json'),
  JSON.stringify(flows, null, 2) + '\n',
);
fs.mkdirSync(path.join(ROOT, 'internal/oauth/testdata'), { recursive: true });
fs.writeFileSync(
  path.join(ROOT, 'internal/oauth/testdata/node_policy_golden.json'),
  JSON.stringify(policy, null, 2) + '\n',
);
fs.mkdirSync(path.join(ROOT, 'internal/settingscrypt/testdata'), { recursive: true });
fs.writeFileSync(
  path.join(ROOT, 'internal/settingscrypt/testdata/node_crypto_golden.json'),
  JSON.stringify(crypto, null, 2) + '\n',
);
console.log('golden scritti');
