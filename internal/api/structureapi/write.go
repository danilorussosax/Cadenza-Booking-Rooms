package structureapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Scritture della struttura e dei corsi, tutte riservate agli admin come
// nella 1.x (authenticate + requireRole('admin')):
//
//   - backend/routes/structure/{buildings,rooms,roomsAdmin,roomQr,equipment,
//     equipmentTemplates,institutes,instituteAdmin,moduleSettings,
//     checkInSettings}.js
//   - backend/routes/courses.js, backend/routes/courseLevels.js
//   - backend/services/removal.js (cascate del soft delete)
//
// Stessi validatori (express-validator con gli stessi "details"), stessa
// whitelist con coercizione (pickAllowed), stessi errori del modello
// Sequelize e del database (lib/dbErrors.js), stessi stati e corpi.
//
// Escluse per ora (restano alla 1.x): import ed export CSV/Excel della
// struttura, dei corsi e delle dotazioni (importExport.js, POST
// /courses/import, POST /equipment-templates/import), immagini e ZIP dei QR
// (GET /rooms/:id/qr, /rooms/qr/download-all) e l'upload della foto di
// un'aula (POST /rooms/:id/photo), che ridimensiona e converte in WEBP con
// sharp.
//
// Differenze volute rispetto alla 1.x:
//
//   - qrToken non esce mai, nemmeno dalla POST /rooms (la 1.x lo restituisce
//     null alla creazione, dal RETURNING di Sequelize); esce solo dentro
//     l'url della rigenerazione, che serve a stampare il QR.
//   - POST /api/courses accetta solo i campi del corso (code, name,
//     department, levels, description, isActive): la 1.x passava l'intero
//     corpo a Course.create, che permetteva di scegliere id, createdAt,
//     updatedAt e deletedAt (mass assignment).
//   - Logo dell'istituto: il file si scrive solo dopo aver trovato
//     l'istituto (la 1.x lo scriveva prima, lasciando un file orfano a ogni
//     404) e un formato non ammesso o un file oltre 2 MB rispondono 400
//     invece del 500 della 1.x (errore di multer senza stato).
//   - Le scritture "leggi, cambia, riscrivi" (PUT) girano in una transazione
//     con la riga bloccata (FOR UPDATE): due PUT concorrenti non si perdono
//     i campi a vicenda.
//   - PUT /institutes/:id non riconfigura un fuso di processo
//     (configureFromInstitute della 1.x): nella 2.0 ogni istituto ha il suo
//     database e il fuso si legge per richiesta.
//   - Un campo stringa dell'istituto o del corso mandato come numero o
//     booleano si salva come testo (come la 1.x) e la risposta lo riporta come
//     testo, cioè com'è nel database (la 1.x restituiva il valore del corpo).

// Messaggi d'errore identici alla 1.x.
const (
	msgRoomNotFound          = "Aula non trovata"
	msgEquipmentNotFound     = "Attrezzatura non trovata"
	msgTemplateNotFound      = "Dotazione non trovata"
	msgInstituteNotFound     = "Istituto non trovato"
	msgInstituteNotConfigure = "Istituto non configurato"
	msgLevelNotFound         = "Livello non trovato"
	msgFKBlocked             = "Eliminazione bloccata da vincoli di integrità."
)

// registerWrites monta le rotte di scrittura. Le rotte "statiche"
// (bulk-delete, qr/bulk-regenerate) non collidono con quelle per id: il
// ServeMux sceglie il pattern più specifico, come l'ordine di registrazione
// della 1.x.
func registerWrites(mux Mux, deps Deps) {
	w := newWriter(deps)
	if w.log == nil {
		w.log = slog.Default()
	}
	adminOnly := auth.RequireRole(auth.RoleAdmin)
	admin := func(pattern string, fn apierror.HandlerFunc) {
		mux.Handle(pattern, deps.Authenticate(adminOnly(requireIdentity(fn))))
	}

	admin("POST /api/structure/buildings", w.createBuilding)
	admin("POST /api/structure/buildings/bulk-delete", w.bulkDeleteBuildings)
	admin("PUT /api/structure/buildings/{id}", w.updateBuilding)
	admin("DELETE /api/structure/buildings/{id}", w.deleteBuilding)
	admin("PATCH /api/structure/buildings/{id}/checkin-default", w.setBuildingCheckInDefault)

	admin("POST /api/structure/rooms", w.createRoom)
	admin("POST /api/structure/rooms/bulk-delete", w.bulkDeleteRooms)
	admin("PUT /api/structure/rooms/{id}", w.updateRoom)
	admin("DELETE /api/structure/rooms/{id}", w.deleteRoom)
	admin("DELETE /api/structure/rooms/{id}/photo", w.deleteRoomPhoto)
	admin("POST /api/structure/rooms/{id}/qr/regenerate", w.regenerateRoomQr)
	admin("POST /api/structure/rooms/qr/bulk-regenerate", w.bulkRegenerateRoomQr)

	admin("POST /api/structure/equipment", w.createEquipment)
	admin("PUT /api/structure/equipment/{id}", w.updateEquipment)
	admin("DELETE /api/structure/equipment/{id}", w.deleteEquipment)

	admin("POST /api/structure/equipment-templates", w.createTemplate)
	admin("POST /api/structure/equipment-templates/bulk-delete", w.bulkDeleteTemplates)
	admin("PUT /api/structure/equipment-templates/{id}", w.updateTemplate)
	admin("DELETE /api/structure/equipment-templates/{id}", w.deleteTemplate)

	admin("POST /api/structure/institutes", w.createInstitute)
	admin("PUT /api/structure/institutes/{id}", w.updateInstitute)
	admin("DELETE /api/structure/institutes/{id}", w.deleteInstitute)
	admin("POST /api/structure/institutes/{id}/logo", w.uploadInstituteLogo)
	admin("DELETE /api/structure/institutes/{id}/logo", w.deleteInstituteLogo)

	admin("PUT /api/structure/module-settings", w.updateModuleSettings)
	admin("PUT /api/structure/checkin-settings", w.updateCheckInSettings)

	admin("POST /api/courses", w.createCourse)
	admin("POST /api/courses/bulk-delete", w.bulkDeleteCourses)
	admin("PUT /api/courses/{id}", w.updateCourse)
	admin("DELETE /api/courses/{id}", w.deleteCourse)

	admin("POST /api/course-levels", w.createCourseLevel)
	admin("POST /api/course-levels/bulk-delete", w.bulkDeleteCourseLevels)
	admin("PUT /api/course-levels/{id}", w.updateCourseLevel)
	admin("DELETE /api/course-levels/{id}", w.deleteCourseLevel)
}

// writer porta le dipendenze delle scritture.
type writer struct {
	uploads string
	files   *storage.Files // se impostato sostituisce uploads (images.go)
	log     *slog.Logger
	baseURL func(*http.Request) string
}

// now è l'orologio dell'applicazione al millisecondo, come le Date di
// JavaScript che Sequelize scrive in createdAt/updatedAt/deletedAt.
func now() time.Time {
	return time.Now().Truncate(time.Millisecond)
}

// txBeginner è la connessione del tenant (*pgxpool.Conn nel core, vedi
// internal/httpx) vista come capace di aprire transazioni.
type txBeginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// errNoTx: la connessione nel contesto non apre transazioni (errore di
// composizione, 500 generico).
var errNoTx = errors.New("structureapi: la connessione dell'istituto non apre transazioni")

// inTx esegue fn in una transazione READ COMMITTED (quella di
// sequelize.transaction della 1.x) sul database dell'istituto. Qualunque
// errore annulla tutto; gli errori dei vincoli si traducono come
// lib/dbErrors.js.
func inTx(ctx context.Context, fn func(q *tenantdb.Queries) error) error {
	db, ok := reqctx.TenantDB(ctx)
	if !ok {
		return errNoTenantDB
	}
	b, ok := db.(txBeginner)
	if !ok {
		return errNoTx
	}
	tx, err := b.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := fn(tenantdb.New(tx)); err != nil {
		return mapDBError(err)
	}
	return mapDBError(tx.Commit(ctx))
}

// notFound traduce "nessuna riga" nell'errore 404 della rotta.
func notFound(err error, notFoundErr error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return notFoundErr
	}
	return err
}

// SQLSTATE dei vincoli (lib/dbErrors.js).
const (
	sqlstateUnique     = "23505"
	sqlstateExclusion  = "23P01"
	sqlstateForeignKey = "23503"
	sqlstateCheck      = "23514"
)

// uniqueKeyRe è la regex di Sequelize sul dettaglio di PostgreSQL
// ("Key (code)=(X) already exists.").
var uniqueKeyRe = regexp.MustCompile(`Key \((.*?)\)=\((.*?)\)`)

// mapDBError è mapSequelizeError di lib/dbErrors.js: unique 409
// UNIQUE_VIOLATION con i campi, esclusione 409, chiave esterna 409
// FK_VIOLATION, check 400. Gli altri errori restano invariati (500).
func mapDBError(err error) error {
	var pg *pgconn.PgError
	if err == nil || !errors.As(err, &pg) {
		return err
	}
	switch pg.Code {
	case sqlstateUnique:
		var fields []string
		if m := uniqueKeyRe.FindStringSubmatch(pg.Detail); m != nil {
			fields = strings.Split(m[1], ", ")
		}
		msg := "Esiste già un record con questi valori"
		if len(fields) > 0 {
			msg = "Esiste già un record con valore duplicato in: " + strings.Join(fields, ", ")
		}
		return apierror.New(apierror.CodeUniqueViolation, msg, apierror.WithStatus(http.StatusConflict),
			apierror.WithFields(fields...), apierror.WithCause(err))
	case sqlstateExclusion:
		return apierror.New(apierror.CodeExclusionViolation,
			"Operazione in conflitto con un record esistente (sovrapposizione non permessa)",
			apierror.WithStatus(http.StatusConflict), apierror.WithCause(err))
	case sqlstateForeignKey:
		return apierror.New(apierror.CodeFKViolation,
			"Operazione bloccata: il record è ancora referenziato da altri dati",
			apierror.WithStatus(http.StatusConflict), apierror.WithCause(err))
	case sqlstateCheck:
		return apierror.New(apierror.CodeCheckViolation, "Dati non validi per i vincoli applicati", apierror.WithCause(err))
	}
	return err
}

// isUniqueViolation dice se err è una violazione di unicità (già tradotta o no).
func isUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return apierror.HasCode(err, apierror.CodeUniqueViolation) || (errors.As(err, &pg) && pg.Code == sqlstateUnique)
}

// modelError è un errore di validazione di Sequelize (notNull, string
// violation): 400 VALIDATION_FAILED con details [{field, message}].
type modelError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// modelValidation raccoglie gli errori di validazione del modello,
// nell'ordine degli attributi.
type modelValidation []modelError

func (m *modelValidation) notNull(model, field string) {
	*m = append(*m, modelError{Field: field, Message: fmt.Sprintf("%s.%s cannot be null", model, field)})
}

func (m *modelValidation) notString(field string) {
	*m = append(*m, modelError{Field: field, Message: field + " cannot be an array or an object"})
}

func (m modelValidation) err() error {
	if len(m) == 0 {
		return nil
	}
	return apierror.New(apierror.CodeValidationFailed, "Validazione fallita", apierror.WithDetails([]modelError(m)))
}

// writeStatusJSON risponde con lo stato dato (res.status(n).json).
func writeStatusJSON(w http.ResponseWriter, status int, v any) error {
	b, err := marshalJSON(v)
	if err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Content-Length", fmt.Sprint(len(b)))
	w.WriteHeader(status)
	_, _ = w.Write(b)
	return nil
}

// pathID legge l'id del percorso; un id non intero è "non trovato".
func pathID(r *http.Request, notFoundErr error) (int32, error) {
	id, ok := parseID(r.PathValue("id"))
	if !ok {
		return 0, notFoundErr
	}
	return id, nil
}

// rawOrNull restituisce raw se presente, altrimenti null JSON.
func rawOrNull(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage("null")
	}
	return raw
}
