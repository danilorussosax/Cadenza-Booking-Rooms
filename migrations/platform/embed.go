// Package platform contiene le migrazioni Goose del registro centrale
// cadenza_platform, incorporate nel binario con embed.FS.
//
// Le applica internal/platform.Migrate; per evitare il conflitto di nome con
// quel pacchetto, importalo con un alias (es. platformmigrations).
package platform

import "embed"

// FS contiene i file *.sql delle migrazioni, alla radice del file system.
//
//go:embed *.sql
var FS embed.FS
