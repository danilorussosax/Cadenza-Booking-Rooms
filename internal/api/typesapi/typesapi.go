// Package typesapi espone i tipi di prenotazione e i tipi di contratto dei
// docenti con le stesse risposte della 1.x (backend/routes/bookingTypes.js e
// backend/routes/contractTypes.js):
//
//	GET    /api/booking-types                  tipi attivi (autenticato)
//	GET    /api/admin/booking-types            tutti i tipi (admin)
//	PUT    /api/admin/booking-types/{code}     personalizza un tipo (admin)
//	GET    /api/contract-types                 tipi di contratto (autenticato; ?includeInactive=true per gli admin)
//	POST   /api/contract-types                 crea un tipo (admin)
//	PUT    /api/contract-types/{id}            modifica (admin), con conferma d'impatto
//	DELETE /api/contract-types/{id}            cancellazione soft (admin)
//	GET    /api/contract-types/{id}/impact     docenti e proposte toccati da un cambio di ore (admin)
//
// "admin" è un admin approvato (configkit). Stessi stati HTTP, codici,
// messaggi e campi JSON della 1.x; le query sono in
// queries/tenant/types_admin.sql. Gli errori dei validatori del modello
// Sequelize (colore #RRGGBB, ore 0–1500, hoursMode, …) hanno la stessa
// busta della 1.x: 400 VALIDATION_FAILED con details [{ field, message }].
//
// Differenze volute rispetto alla 1.x:
//
//   - un id non numerico o fuori dall'intervallo di INTEGER risponde 404
//     come un id inesistente (la 1.x risponde 500 per l'errore di cast);
//   - hoursMode che non è una stringa risponde 400 come un valore fuori
//     elenco (la 1.x accetta un array come ["exact"] e salva '{"exact"}');
//   - a parità di ordine, etichetta o cognome l'ordine è per id.
package typesapi

import (
	"net/http"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
)

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto
	// (authenticate della 1.x). Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
}

// Mux è ciò su cui Register monta le rotte (vedi configkit.Mux).
type Mux = configkit.Mux

type handlers struct {
	now func() time.Time
}

// Register monta le rotte su mux. La connessione al database dell'istituto
// (reqctx) deve essere già nel contesto e saper aprire transazioni. Con
// dipendenze non valide va in panic, come le altre Register.
func Register(mux Mux, deps Deps) {
	rt := configkit.NewRoutes("typesapi", mux, deps.Authenticate)
	h := &handlers{now: deps.Now}
	if h.now == nil {
		h.now = time.Now
	}
	rt.Authed("GET /api/booking-types", h.listActiveBookingTypes)
	rt.Admin("GET /api/admin/booking-types", h.listBookingTypes)
	rt.Admin("PUT /api/admin/booking-types/{code}", h.updateBookingType)

	rt.Authed("GET /api/contract-types", h.listContractTypes)
	rt.Admin("POST /api/contract-types", h.createContractType)
	rt.Admin("GET /api/contract-types/{id}/impact", h.contractTypeImpact)
	rt.Admin("PUT /api/contract-types/{id}", h.updateContractType)
	rt.Admin("DELETE /api/contract-types/{id}", h.deleteContractType)
}

func (h *handlers) clock() time.Time { return configkit.JSMillis(h.now()) }

// fieldMessage è un elemento di details degli errori di validazione di
// Sequelize ({ field, message }).
type fieldMessage struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}
