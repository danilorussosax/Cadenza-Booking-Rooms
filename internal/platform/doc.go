// Package platform accede al registro centrale cadenza_platform: istituti, slug, stato, moduli, piano, riferimento al segreto DB, shard e versione dello schema. Gestisce il provisioning con checkpoint.
//
// Contenuto:
//   - Institute e la validazione dei suoi campi (slug, host, fuso, moduli);
//   - la macchina a stati del ciclo di vita (state.go) e il motore di
//     provisioning con checkpoint (provision.go), logica pura testabile con fake;
//   - i nomi DDL sicuri derivati dall'UUID (ddl.go): mai dallo slug;
//   - il repository pgx (repository.go) e le migrazioni Goose (migrate.go);
//   - il gestore dei pool per tenant (pools.go): apertura su richiesta, tetto
//     globale, chiusura per inattività.
//
// Il pacchetto non importa internal/tenancy: l'adattatore da Institute a
// tenancy.Tenant vive nel punto di integrazione.
package platform
