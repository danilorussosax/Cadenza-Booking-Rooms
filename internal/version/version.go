// Package version tiene la versione dei binari della 2.0, iniettata al build:
//
//	go build -ldflags "-X github.com/danilorussosax/Cadenza-Booking-Rooms/internal/version.Version=2.0.0 \
//	  -X github.com/danilorussosax/Cadenza-Booking-Rooms/internal/version.Commit=abc1234"
//
// Senza ldflags vale "2.0.0-dev". Compare nel manifest dei backup e in
// «cadenza version».
package version

// Version è la versione del rilascio (tag dell'immagine Docker).
var Version = "2.0.0-dev"

// Commit è il commit git del build ("" se non iniettato).
var Commit = ""

// String restituisce "versione (commit)" o solo la versione.
func String() string {
	if Commit == "" {
		return Version
	}
	return Version + " (" + Commit + ")"
}
