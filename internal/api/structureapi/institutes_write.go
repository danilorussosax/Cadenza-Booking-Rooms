package structureapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Valori grezzi del corpo come li tratta Sequelize su una colonna della 1.x:
// le rotte degli istituti e dei corsi passano i campi al modello senza
// pickAllowed.

// errNotBool: un booleano che PostgreSQL non sa leggere (nella 1.x arriva
// al database e fallisce con 22P02: 500).
var errNotBool = errors.New("structureapi: valore booleano non valido per PostgreSQL")

// seqText è il valore di una colonna STRING/TEXT: null → nil, stringa così
// com'è, numeri e booleani come testo (il driver pg li converte), array e
// oggetti → string violation del modello.
func seqText(raw json.RawMessage) (val *string, notString bool) {
	switch kindOf(raw) {
	case kindNull:
		return nil, false
	case kindArray, kindObject:
		return nil, true
	}
	s := jsToString(raw)
	return &s, false
}

// seqBool è il valore di una colonna BOOLEAN: il sanitizer di Sequelize
// converte "true"/"false" e 1/0; il resto arriva a PostgreSQL, che accetta
// le sue forme testuali (t, yes, on, …) e rifiuta le altre.
func seqBool(raw json.RawMessage) (val *bool, err error) {
	switch kindOf(raw) {
	case kindNull:
		return nil, nil
	case kindBool:
		b, _ := boolOf(raw)
		return &b, nil
	case kindNumber:
		f, _ := numberOf(raw)
		switch f {
		case 1:
			return ptr(true), nil
		case 0:
			return ptr(false), nil
		}
		return nil, errNotBool
	case kindString:
		s, _ := stringOf(raw)
		if b, ok := pgBool(s); ok {
			return &b, nil
		}
	}
	return nil, errNotBool
}

// pgBool è boolin di PostgreSQL: spazi ai lati ignorati, maiuscole
// indifferenti, prefissi univoci di true/false/yes/no, on/off, 1/0.
func pgBool(s string) (bool, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return false, false
	}
	prefix := func(word string, min int) bool { return len(s) >= min && strings.HasPrefix(word, s) }
	switch {
	case prefix("true", 1), prefix("yes", 1), prefix("on", 2), s == "1":
		return true, true
	case prefix("false", 1), prefix("no", 1), prefix("off", 2), s == "0":
		return false, true
	}
	return false, false
}

// instituteFields è INSTITUTE_FIELDS di routes/structure/institutes.js,
// nell'ordine degli attributi del modello (quello degli errori di
// validazione).
var instituteFields = []string{
	"name", "code", "address", "city", "country", "timezone", "description",
	"logoUrl", "appIconUrl", "copyright", "legalName", "vatNumber", "fiscalCode",
	"pecEmail", "contactEmail", "dpoName", "dpoEmail", "jurisdictionCity",
	"subProcessors", "checkInRequireInstituteNetwork", "instituteNetworkCidrs",
	"moduleMonteOreEnabled", "moduleInstrumentLoansEnabled",
}

// instituteTextColumns sono le colonne testuali dell'istituto.
func instituteTextColumns(i *tenantdb.Institute) map[string]**string {
	return map[string]**string{
		"code": &i.Code, "address": &i.Address, "city": &i.City, "country": &i.Country,
		"timezone": &i.Timezone, "description": &i.Description, "logoUrl": &i.LogoUrl,
		"appIconUrl": &i.AppIconUrl, "copyright": &i.Copyright, "legalName": &i.LegalName,
		"vatNumber": &i.VatNumber, "fiscalCode": &i.FiscalCode, "pecEmail": &i.PecEmail,
		"contactEmail": &i.ContactEmail, "dpoName": &i.DpoName, "dpoEmail": &i.DpoEmail,
		"jurisdictionCity": &i.JurisdictionCity,
	}
}

// applyInstitute scrive su row i campi presenti nel corpo, con i controlli
// del modello sui soli campi cambiati rispetto a old (tutti alla creazione:
// isNew).
func applyInstitute(b body, old tenantdb.Institute, row *tenantdb.Institute, isNew bool) error {
	var mv modelValidation
	texts := instituteTextColumns(row)
	bools := map[string]*bool{
		"checkInRequireInstituteNetwork": &row.CheckInRequireInstituteNetwork,
		"moduleMonteOreEnabled":          &row.ModuleMonteOreEnabled,
		"moduleInstrumentLoansEnabled":   &row.ModuleInstrumentLoansEnabled,
	}
	var dbErr error
	for _, f := range instituteFields {
		raw, ok := b[f]
		if !ok {
			continue
		}
		switch f {
		case "name":
			v, notString := seqText(raw)
			switch {
			case notString:
				mv.notString(f)
			case v == nil:
				mv.notNull("Institute", f)
			default:
				row.Name = *v
			}
		case "subProcessors", "instituteNetworkCidrs":
			dst := &row.SubProcessors
			oldVal := old.SubProcessors
			if f == "instituteNetworkCidrs" {
				dst, oldVal = &row.InstituteNetworkCidrs, old.InstituteNetworkCidrs
			}
			if kindOf(raw) == kindNull {
				if f == "instituteNetworkCidrs" {
					mv.notNull("Institute", f)
					continue
				}
				*dst = nil
				continue
			}
			js, err := jsonStringify(raw)
			if err != nil {
				return err
			}
			if !isNew && jsonEqual(js, oldVal) {
				*dst = oldVal
				continue
			}
			*dst = js
		case "checkInRequireInstituteNetwork", "moduleMonteOreEnabled", "moduleInstrumentLoansEnabled":
			v, err := seqBool(raw)
			if err != nil {
				dbErr = err
				continue
			}
			if v == nil {
				// La colonna è NOT NULL e null differisce sempre dal valore attuale.
				mv.notNull("Institute", f)
				continue
			}
			*bools[f] = *v
		default:
			v, notString := seqText(raw)
			if notString {
				mv.notString(f)
				continue
			}
			*texts[f] = v
		}
	}
	if err := mv.err(); err != nil {
		return err
	}
	return dbErr
}

// instituteDefaults sono i defaultValue del modello Institute.
func instituteDefaults() tenantdb.Institute {
	return tenantdb.Institute{
		Country:                      ptr("Italia"),
		Timezone:                     ptr("Europe/Rome"),
		InstituteNetworkCidrs:        []byte(`[]`),
		ModuleMonteOreEnabled:        true,
		ModuleInstrumentLoansEnabled: true,
		InitialSetupLinkTtlDays:      14,
	}
}

func instituteChanged(a, b tenantdb.Institute) bool {
	if !jsonEqual(a.SubProcessors, b.SubProcessors) || !jsonEqual(a.InstituteNetworkCidrs, b.InstituteNetworkCidrs) {
		return true
	}
	a.SubProcessors, b.SubProcessors = nil, nil
	a.InstituteNetworkCidrs, b.InstituteNetworkCidrs = nil, nil
	return !equalRows(a, b)
}

func updateInstituteParams(row tenantdb.Institute) tenantdb.UpdateInstituteParams {
	return tenantdb.UpdateInstituteParams{
		ID: row.ID, Name: row.Name, Code: row.Code, Address: row.Address, City: row.City,
		Country: row.Country, Timezone: row.Timezone, Description: row.Description,
		LogoUrl: row.LogoUrl, AppIconUrl: row.AppIconUrl, Copyright: row.Copyright,
		LegalName: row.LegalName, VatNumber: row.VatNumber, FiscalCode: row.FiscalCode,
		PecEmail: row.PecEmail, ContactEmail: row.ContactEmail, DpoName: row.DpoName,
		DpoEmail: row.DpoEmail, JurisdictionCity: row.JurisdictionCity,
		SubProcessors:                  row.SubProcessors,
		CheckInRequireInstituteNetwork: row.CheckInRequireInstituteNetwork,
		InstituteNetworkCidrs:          row.InstituteNetworkCidrs,
		ModuleMonteOreEnabled:          row.ModuleMonteOreEnabled,
		ModuleInstrumentLoansEnabled:   row.ModuleInstrumentLoansEnabled,
		Now:                            now(),
	}
}

// createInstitute è POST /api/structure/institutes.
func (wr *writer) createInstitute(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	v := validation{b: b}
	v.notEmptyTrim("name")
	if err := v.err(); err != nil {
		return err
	}
	row := instituteDefaults()
	if err := applyInstitute(b, row, &row, true); err != nil {
		return err
	}
	var created tenantdb.Institute
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		var err error
		created, err = q.InsertInstitute(r.Context(), tenantdb.InsertInstituteParams{
			Name: row.Name, Code: row.Code, Address: row.Address, City: row.City,
			Country: row.Country, Timezone: row.Timezone, Description: row.Description,
			LogoUrl: row.LogoUrl, AppIconUrl: row.AppIconUrl, Copyright: row.Copyright,
			LegalName: row.LegalName, VatNumber: row.VatNumber, FiscalCode: row.FiscalCode,
			PecEmail: row.PecEmail, ContactEmail: row.ContactEmail, DpoName: row.DpoName,
			DpoEmail: row.DpoEmail, JurisdictionCity: row.JurisdictionCity,
			SubProcessors:                  row.SubProcessors,
			CheckInRequireInstituteNetwork: row.CheckInRequireInstituteNetwork,
			InstituteNetworkCidrs:          row.InstituteNetworkCidrs,
			ModuleMonteOreEnabled:          row.ModuleMonteOreEnabled,
			ModuleInstrumentLoansEnabled:   row.ModuleInstrumentLoansEnabled,
			InitialSetupLinkTtlDays:        row.InitialSetupLinkTtlDays,
			Now:                            now(),
		})
		return err
	})
	if err != nil {
		return err
	}
	return writeStatusJSON(w, http.StatusCreated, map[string]any{"institute": newInstitute(created)})
}

// updateInstitute è PUT /api/structure/institutes/{id}.
func (wr *writer) updateInstitute(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.HTTP(http.StatusNotFound, msgInstituteNotFound)
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	var saved tenantdb.Institute
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		old, err := q.LockInstitute(r.Context(), id)
		if err != nil {
			return notFound(err, errNotFound)
		}
		row := old
		if err := applyInstitute(b, old, &row, false); err != nil {
			return err
		}
		if !instituteChanged(old, row) {
			saved = old
			return nil
		}
		saved, err = q.UpdateInstitute(r.Context(), updateInstituteParams(row))
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"institute": newInstitute(saved)})
}

// deleteInstitute è DELETE /api/structure/institutes/{id}: cascata su
// edifici, aule e prenotazioni; logo e foto si cancellano dopo il commit.
func (wr *writer) deleteInstitute(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.HTTP(http.StatusNotFound, msgInstituteNotFound)
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	var res removalResult
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		inst, err := q.LockInstitute(r.Context(), id)
		if err != nil {
			return notFound(err, errNotFound)
		}
		res, err = removeInstitute(r.Context(), q, inst)
		return err
	})
	if err != nil {
		return remapFK(err)
	}
	wr.cleanupFiles(r.Context(), res.files)
	return writeJSON(w, map[string]any{
		"message":         "Istituto eliminato (cascade su edifici/aule/attrezzature/prenotazioni)",
		"removedBookings": res.removedBookings,
	})
}

// ---------------------------------------------------------------------------
// Logo (multipart, campo "file")
// ---------------------------------------------------------------------------

// logoMaxBytes è PROFILES.logo.maxBytes della 1.x (2 MB).
const logoMaxBytes = 2 << 20

// allowedLogoMIME sono i formati ammessi (ALLOWED_LOGO_MIME).
var allowedLogoMIME = []string{"image/png", "image/jpeg", "image/webp", "image/svg+xml"}

// errNoUploadsDir: Deps.UploadsDir non configurata (errore di composizione).
var errNoUploadsDir = errors.New("structureapi: Deps.UploadsDir non configurata: upload non disponibile")

// logoFile è il file del campo "file" di una richiesta multipart, letto in
// memoria (al massimo logoMaxBytes).
type logoFile struct {
	name string
	data []byte
}

// readLogo legge il campo "file" come multer della 1.x: nessun file → nil;
// formato non ammesso o oltre 2 MB → 400.
func readLogo(w http.ResponseWriter, r *http.Request) (*logoFile, error) {
	mediaType, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType != "multipart/form-data" || params["boundary"] == "" {
		return nil, nil // multer ignora le richieste non multipart
	}
	r.Body = http.MaxBytesReader(w, r.Body, logoMaxBytes+1<<20)
	mr := multipart.NewReader(r.Body, params["boundary"])
	var found *logoFile
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return found, nil
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return nil, apierror.HTTP(http.StatusBadRequest, "File troppo grande (massimo 2 MB)")
			}
			return nil, apierror.HTTP(http.StatusBadRequest, "Richiesta multipart non valida")
		}
		if part.FormName() != "file" || part.FileName() == "" {
			_ = part.Close()
			continue
		}
		if found != nil {
			_ = part.Close()
			return nil, apierror.HTTP(http.StatusBadRequest, "Un solo file ammesso nel campo \"file\"")
		}
		if !slices.Contains(allowedLogoMIME, part.Header.Get("Content-Type")) {
			_ = part.Close()
			return nil, apierror.HTTP(http.StatusBadRequest, "Formato non supportato (usa PNG, JPG, WEBP o SVG)")
		}
		data, err := io.ReadAll(io.LimitReader(part, logoMaxBytes+1))
		_ = part.Close()
		if err != nil {
			return nil, apierror.HTTP(http.StatusBadRequest, "Richiesta multipart non valida")
		}
		if len(data) > logoMaxBytes {
			return nil, apierror.HTTP(http.StatusBadRequest, "File troppo grande (massimo 2 MB)")
		}
		found = &logoFile{name: part.FileName(), data: data}
	}
}

// logoExt è path.extname(originalname).toLowerCase() || '.png'.
func logoExt(name string) string {
	base := name
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	i := strings.LastIndex(base, ".")
	if i <= 0 || i == len(base)-1 {
		// extname: nessun punto, punto iniziale (".bashrc") o finale → "".
		if i == len(base)-1 && i > 0 {
			return "."
		}
		return ".png"
	}
	return strings.ToLower(base[i:])
}

// uploadInstituteLogo è POST /api/structure/institutes/{id}/logo: salva il
// file in Deps.UploadsDir come institute-<id>-<ms><ext>, rimuove il logo
// precedente e aggiorna logoUrl.
func (wr *writer) uploadInstituteLogo(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.HTTP(http.StatusNotFound, msgInstituteNotFound)
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	if wr.uploads == "" {
		return errNoUploadsDir
	}
	file, err := readLogo(w, r)
	if err != nil {
		return err
	}
	var saved tenantdb.Institute
	var url string
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		old, err := q.LockInstitute(r.Context(), id)
		if err != nil {
			return notFound(err, errNotFound)
		}
		if file == nil {
			return apierror.HTTP(http.StatusBadRequest, "Nessun file caricato")
		}
		if err := os.MkdirAll(wr.uploads, 0o755); err != nil {
			return err
		}
		name := fmt.Sprintf("institute-%d-%s%s", id, strconv.FormatInt(time.Now().UnixMilli(), 10), logoExt(file.name))
		if err := os.WriteFile(filepath.Join(wr.uploads, name), file.data, 0o644); err != nil {
			return err
		}
		url = storagePrefix + name
		wr.removeStored(r.Context(), old.LogoUrl)
		row := old
		row.LogoUrl = &url
		saved, err = q.UpdateInstitute(r.Context(), updateInstituteParams(row))
		if err != nil {
			_ = os.Remove(filepath.Join(wr.uploads, name))
		}
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"institute": newInstitute(saved), "logoUrl": url})
}

// deleteInstituteLogo è DELETE /api/structure/institutes/{id}/logo.
func (wr *writer) deleteInstituteLogo(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.HTTP(http.StatusNotFound, msgInstituteNotFound)
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	var saved tenantdb.Institute
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		old, err := q.LockInstitute(r.Context(), id)
		if err != nil {
			return notFound(err, errNotFound)
		}
		wr.removeStored(r.Context(), old.LogoUrl)
		if old.LogoUrl == nil {
			saved = old
			return nil
		}
		row := old
		row.LogoUrl = nil
		saved, err = q.UpdateInstitute(r.Context(), updateInstituteParams(row))
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"institute": newInstitute(saved)})
}
