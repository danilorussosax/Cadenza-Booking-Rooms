#!/usr/bin/env node
'use strict';

/**
 * Inventario delle API della 1.x per la riscrittura 2.0 (fase 0).
 *
 * Carica l'app Express vera (buildApp) e registra ogni rotta mentre viene
 * definita: metodo, percorso completo, middleware nell'ordine, file e riga.
 * Per ogni file di route elenca anche servizi, modelli e lib che richiede.
 *
 * Uso (dalla root del monorepo):
 *   node scripts/v2/inventory-api.cjs            # scrive docs/v2/inventario-api.{md,json}
 *   node scripts/v2/inventory-api.cjs --check    # esce 1 se i file non sono aggiornati
 *
 * Non apre connessioni al database: usa SQLite in memoria e non fa sync.
 */

const fs = require('node:fs');
const path = require('node:path');

const ROOT = path.resolve(__dirname, '..', '..');
const BACKEND = path.join(ROOT, 'backend');
const OUT_MD = path.join(ROOT, 'docs', 'v2', 'inventario-api.md');
const OUT_JSON = path.join(ROOT, 'docs', 'v2', 'inventario-api.json');
const CHECK = process.argv.includes('--check');

Object.assign(process.env, {
  NODE_ENV: 'test',
  DB_DIALECT: 'sqlite',
  DB_STORAGE: ':memory:',
  DB_LOGGING: 'false',
  JWT_SECRET: process.env.JWT_SECRET || 'inventory-only',
  SESSION_SECRET: process.env.SESSION_SECRET || 'inventory-only',
  DISABLE_RATE_LIMIT: 'true',
});
process.chdir(BACKEND);

const backendRequire = (id) => require(require.resolve(id, { paths: [BACKEND] }));

// --- 1. Etichette leggibili per le factory di middleware -------------------
function label(fn, name) {
  Object.defineProperty(fn, 'name', { value: name });
  return fn;
}
const auth = require(path.join(BACKEND, 'middleware', 'auth'));
const origRequireRole = auth.requireRole;
auth.requireRole = (...roles) =>
  label(origRequireRole(...roles), `requireRole(${roles.join(',')})`);
const guard = require(path.join(BACKEND, 'middleware', 'moduleGuard'));
const origRequireModule = guard.requireModuleEnabled;
guard.requireModuleEnabled = (key) => label(origRequireModule(key), `requireModuleEnabled(${key})`);
const limiters = require(path.join(BACKEND, 'middleware', 'rateLimit'));
for (const [key, fn] of Object.entries(limiters)) if (typeof fn === 'function') label(fn, key);

// --- 2. Registrazione di mount e rotte nel router di Express 5 -------------
const Router = backendRequire('router');
const proto = Router.prototype || Router;

function callerSite() {
  const lines = new Error().stack.split('\n').slice(2);
  for (const line of lines) {
    const m = line.match(/\((.*):(\d+):\d+\)$/) || line.match(/at (.*):(\d+):\d+$/);
    if (!m) continue;
    const file = m[1];
    if (file.includes('node_modules') || file === __filename || file.startsWith('node:')) continue;
    return { file: path.relative(ROOT, file), line: Number(m[2]) };
  }
  return null;
}

const origUse = proto.use;
proto.use = function patchedUse(...args) {
  const before = this.stack.length;
  const out = origUse.apply(this, args);
  const mount = typeof args[0] === 'string' ? args[0] : '/';
  for (let i = before; i < this.stack.length; i++) this.stack[i].__mount = mount;
  return out;
};

const origRoute = proto.route;
proto.route = function patchedRoute(p) {
  const route = origRoute.call(this, p);
  if (!route.__site) route.__site = callerSite();
  return route;
};

// --- 3. Costruzione dell'app e visita ricorsiva ----------------------------
const { buildApp } = require(path.join(BACKEND, 'app'));
const app = buildApp({ serveFrontend: false });

const HIDDEN = new Set(['<anonymous>', 'anonymous', '']);
function fnName(fn) {
  return fn && fn.name && !HIDDEN.has(fn.name) ? fn.name : null;
}
function join(a, b) {
  const s = `${a}/${b}`.replace(/\/+/g, '/');
  return s.length > 1 ? s.replace(/\/$/, '') : s;
}

const endpoints = [];

// Un middleware montato con router.use('/x', mw) vale solo per i percorsi sotto /x
// e solo per le rotte registrate dopo di lui: lo stesso comportamento di Express.
function scopeRegex(absMount) {
  if (absMount === '/' || absMount === '') return /^/;
  const body = absMount
    .split('/')
    .map((seg) => (seg.startsWith(':') ? '[^/]+' : seg.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')))
    .join('/');
  return new RegExp(`^${body}(?:/|$)`);
}
function displayName(fn) {
  const n = fnName(fn);
  if (n === 'middleware') return 'validator'; // catene di express-validator
  return n || 'λ';
}
function compress(names) {
  const out = [];
  for (const n of names) {
    const last = out[out.length - 1];
    if (last && last.name === n) last.count++;
    else out.push({ name: n, count: 1 });
  }
  return out.map((x) => (x.count > 1 ? `${x.name}×${x.count}` : x.name));
}

function walk(stack, prefix, inherited) {
  const chain = [...inherited];
  for (const layer of stack) {
    if (layer.route) {
      const r = layer.route;
      const full = join(prefix, r.path);
      const scoped = chain.filter((c) => c.scope.test(full)).map((c) => c.name);
      const methods = Object.keys(r.methods).filter((m) => m !== '_all');
      for (const method of methods.length ? methods : ['all']) {
        const mws = r.stack.filter((l) => l.method === method || !l.method);
        const names = mws.slice(0, -1).map((l) => displayName(l.handle));
        endpoints.push({
          method: method.toUpperCase(),
          path: full,
          middleware: compress([...scoped, ...names]),
          site: r.__site,
        });
      }
      continue;
    }
    const handle = layer.handle;
    const absMount = join(prefix, layer.__mount ?? '/');
    if (handle && Array.isArray(handle.stack)) {
      walk(handle.stack, absMount, chain);
    } else if (prefix !== '' || absMount !== '/') {
      const n = fnName(handle);
      if (n) chain.push({ name: n, scope: scopeRegex(absMount) });
    }
  }
}
walk(app.router.stack, '', []);

// middleware montati su /api: valgono per tutti, si elencano una volta sola
const GLOBAL_API = new Set(
  app.router.stack
    .filter(
      (l) => !l.route && !Array.isArray(l.handle?.stack) && /^\/api\/?$/.test(l.__mount ?? ''),
    )
    .map((l) => fnName(l.handle))
    .filter(Boolean),
);
const api = endpoints
  .filter((e) => e.path.startsWith('/api'))
  .map((e) => ({
    ...e,
    // i middleware globali su /api (rate limit, origin guard, audit…) sono uguali per tutti
    middleware: e.middleware.filter((m) => !GLOBAL_API.has(m)),
  }));

// --- 4. Dipendenze statiche per file di route ------------------------------
function depsOf(relFile) {
  const src = fs.readFileSync(path.join(ROOT, relFile), 'utf8');
  const out = { services: new Set(), models: new Set(), lib: new Set() };
  for (const m of src.matchAll(/require\(\s*['"]([^'"]+)['"]\s*\)/g)) {
    const spec = m[1];
    if (!spec.startsWith('.')) continue;
    const abs = path.resolve(path.dirname(path.join(ROOT, relFile)), spec);
    const rel = path.relative(BACKEND, abs);
    if (rel.startsWith('services')) out.services.add(rel.replace(/^services\//, ''));
    else if (rel.startsWith('lib')) out.lib.add(rel.replace(/^lib\//, ''));
  }
  // modelli: destrutturazione da require('…/models')
  for (const m of src.matchAll(/const\s*\{([^}]+)\}\s*=\s*require\(\s*['"][./]+models['"]\s*\)/g)) {
    for (const name of m[1].split(',')) {
      const n = name.trim().split(':')[0].trim();
      if (n && n !== 'sequelize' && n !== 'Op') out.models.add(n);
    }
  }
  return {
    services: [...out.services].sort(),
    models: [...out.models].sort(),
    lib: [...out.lib].sort(),
  };
}

const files = [...new Set(api.map((e) => e.site?.file).filter(Boolean))].sort();
const deps = Object.fromEntries(files.map((f) => [f, depsOf(f)]));

// --- 5. Classificazione dell'accesso ---------------------------------------
function access(mws) {
  const role = mws.find((m) => m.startsWith('requireRole('));
  if (role) return role.slice('requireRole('.length, -1);
  if (mws.includes('authenticate')) return 'autenticato';
  if (mws.some((m) => /optional/i.test(m))) return 'opzionale';
  return 'pubblico';
}
function moduleOf(mws) {
  const g = mws.find((m) => m.startsWith('requireModuleEnabled('));
  return g ? g.slice('requireModuleEnabled('.length, -1).replace(/\).*$/, '') : '';
}

api.sort((a, b) => a.path.localeCompare(b.path) || a.method.localeCompare(b.method));

// --- 6. Output -------------------------------------------------------------
const json = {
  generatedBy: 'scripts/v2/inventory-api.cjs',
  total: api.length,
  endpoints: api.map((e) => ({
    method: e.method,
    path: e.path,
    access: access(e.middleware),
    module: moduleOf(e.middleware) || null,
    middleware: e.middleware,
    file: e.site?.file ?? null,
    line: e.site?.line ?? null,
  })),
  files: deps,
};

const byMethod = api.reduce((acc, e) => ((acc[e.method] = (acc[e.method] || 0) + 1), acc), {});
const byAccess = json.endpoints.reduce(
  (acc, e) => ((acc[e.access] = (acc[e.access] || 0) + 1), acc),
  {},
);
const groupOf = (p) =>
  p
    .split('/')
    .slice(0, p.startsWith('/api/admin/') ? 4 : 3)
    .join('/');
const groups = {};
for (const e of json.endpoints) (groups[groupOf(e.path)] ||= []).push(e);

const esc = (s) => String(s).replace(/\|/g, '\\|');
const md = [];
md.push('# Inventario API 1.x');
md.push('');
md.push(
  "File generato da `node scripts/v2/inventory-api.cjs`: non modificarlo a mano. Viene dall'app Express caricata davvero, quindi conta le rotte registrate (anche quelle composte da più file), non le righe `router.<verbo>` nel sorgente.",
);
md.push('');
md.push(
  'Serve alla fase 0 del [piano 2.0](PIANO_V2.md): ogni riga è un contratto che il backend Go deve rispettare o dismettere esplicitamente. La versione per macchina è [`inventario-api.json`](inventario-api.json).',
);
md.push('');
md.push('## Riepilogo');
md.push('');
md.push(`- Endpoint sotto \`/api\`: **${api.length}**`);
md.push(
  `- Per metodo: ${Object.entries(byMethod)
    .sort()
    .map(([k, v]) => `${k} ${v}`)
    .join(', ')}`,
);
md.push(
  `- Per accesso: ${Object.entries(byAccess)
    .sort((a, b) => b[1] - a[1])
    .map(([k, v]) => `${k} ${v}`)
    .join(', ')}`,
);
md.push(`- File di route: ${files.length}`);
md.push('');
md.push(
  "La colonna _Accesso_ vale `pubblico` quando la rotta non ha `authenticate`: può comunque verificare token o firme dentro l'handler (webhook, kiosk, iCal). I middleware globali su `/api` (rate limit, origin guard, contesto richiesta, audit) non sono ripetuti.",
);
md.push('');
md.push('## Endpoint per area');
for (const g of Object.keys(groups).sort()) {
  md.push('');
  md.push(`### \`${g}\` (${groups[g].length})`);
  md.push('');
  md.push('| Metodo | Percorso | Accesso | Middleware | Sorgente |');
  md.push('| ------ | -------- | ------- | ---------- | -------- |');
  for (const e of groups[g]) {
    const mw = e.middleware
      .filter((m) => m !== 'authenticate' && !m.startsWith('requireRole('))
      .join(', ');
    const src = e.file ? `\`${e.file.replace(/^backend\//, '')}:${e.line}\`` : '';
    md.push(
      `| ${e.method} | \`${esc(e.path)}\` | ${esc(e.access)}${e.module ? ` · modulo ${e.module}` : ''} | ${esc(mw)} | ${src} |`,
    );
  }
}
md.push('');
md.push('## Dipendenze per file di route');
md.push('');
md.push('| File | Servizi | Modelli | Lib |');
md.push('| ---- | ------- | ------- | --- |');
for (const f of files) {
  const d = deps[f];
  md.push(
    `| \`${f.replace(/^backend\//, '')}\` | ${d.services.join(', ')} | ${d.models.join(', ')} | ${d.lib.join(', ')} |`,
  );
}
md.push('');

async function main() {
  // stesso formato di `npm run format`, così rigenerare non produce diff spuri
  const prettier = require(require.resolve('prettier', { paths: [ROOT] }));
  const fmt = async (text, file) =>
    prettier.format(text, { ...(await prettier.resolveConfig(file)), filepath: file });
  const outMd = await fmt(md.join('\n'), OUT_MD);
  const outJson = await fmt(JSON.stringify(json), OUT_JSON);

  if (CHECK) {
    const read = (f) => (fs.existsSync(f) ? fs.readFileSync(f, 'utf8') : null);
    if (read(OUT_MD) !== outMd || read(OUT_JSON) !== outJson) {
      console.error('inventario-api non aggiornato: esegui node scripts/v2/inventory-api.cjs');
      process.exit(1);
    }
    console.log(`inventario-api aggiornato (${api.length} endpoint)`);
  } else {
    fs.mkdirSync(path.dirname(OUT_MD), { recursive: true });
    fs.writeFileSync(OUT_MD, outMd);
    fs.writeFileSync(OUT_JSON, outJson);
    console.log(
      `scritti ${path.relative(ROOT, OUT_MD)} e ${path.relative(ROOT, OUT_JSON)} (${api.length} endpoint)`,
    );
  }
  process.exit(0);
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
