// Package tenancy risolve il tenant dall'host (sottodominio → UUID → stato → pool) e costruisce il contesto immutabile per richiesta: tenant ID, pool, fuso orario, identità. Un host sconosciuto viene rifiutato, senza istituto di default.
//
// Il flusso di una richiesta è:
//
//  1. [Resolve] legge r.Host (X-Forwarded-Host solo se esplicitamente fidato),
//     lo normalizza con [NormalizeHost] e scarta subito gli host riservati
//     (apex, admin, www, api) e quelli fuori dal dominio base ([Domain]);
//  2. il [Registry] traduce l'host canonico in un [Tenant] o risponde
//     [ErrUnknownHost]: nessun fallback a un istituto di default;
//  3. solo un tenant [StatusActive] passa; gli altri stati diventano 503
//     senza rivelare quale stato abbiano;
//  4. il [Tenant] finisce nel context ([NewContext], [FromContext]) e da lì lo
//     leggono gli handler. Nessuna configurazione d'istituto vive in variabili
//     globali.
//
// Il registro su Postgres (cadenza_platform) sta in internal/platform; qui c'è
// solo [StaticRegistry], in memoria, per test e sviluppo.
package tenancy
