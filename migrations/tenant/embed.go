// Package tenant contiene le migrazioni Goose del database di ciascun istituto
// (cadenza_<id>), incorporate nel binario con embed.FS.
//
// La 00001 è lo schema della 1.x estratto da PostgreSQL; le successive sono le
// modifiche della 2.0. Importalo con un alias (es. tenantmigrations).
package tenant

import "embed"

// FS contiene i file *.sql delle migrazioni, alla radice del file system.
//
//go:embed *.sql
var FS embed.FS
