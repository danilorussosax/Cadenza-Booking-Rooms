package usersapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Import "amministrativo" di utenti da CSV/XLSX: services/users/csvImport.js
// della 1.x. Upsert per email (anche sugli utenti cancellati, che tornano
// attivi); ai nuovi una password temporanea casuale; nessuna mail.

var (
	importMimeRE = regexp.MustCompile(`(?i)(spreadsheetml|excel|csv|text/plain|octet-stream)`)
	importExtRE  = regexp.MustCompile(`(?i)\.(xlsx|xls|csv|tsv|txt)$`)
)

// importResult è la risposta di POST /api/users/import.
type importResult struct {
	Parsed   int             `json:"parsed"`
	Created  int             `json:"created"`
	Updated  int             `json:"updated"`
	Skipped  int             `json:"skipped"`
	Errors   []importLineErr `json:"errors"`
	Warnings []importWarning `json:"warnings"`
}

type importLineErr struct {
	Line int    `json:"line"`
	Msg  string `json:"msg"`
}

// uploadedFile è req.file di multer.
type uploadedFile struct {
	data     []byte
	name     string
	mimeType string
}

// readUpload legge il campo "file" di un corpo multipart/form-data, come
// multer.single('file') con memoryStorage e il limite di 10 MB. Un corpo che
// non è multipart, o senza quel file, dà nil.
func readUpload(w http.ResponseWriter, r *http.Request) (*uploadedFile, error) {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "multipart/form-data" || r.Body == nil {
		return nil, nil
	}
	r.Body = http.MaxBytesReader(w, r.Body, importMaxBytes+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, apierror.HTTP(http.StatusBadRequest, "Corpo multipart non valido")
	}
	var file *uploadedFile
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return nil, fileTooLarge()
			}
			return nil, apierror.HTTP(http.StatusBadRequest, "Corpo multipart non valido")
		}
		if part.FormName() != "file" || part.FileName() == "" || file != nil {
			_, _ = io.Copy(io.Discard, part)
			continue
		}
		f := &uploadedFile{name: part.FileName(), mimeType: part.Header.Get("Content-Type")}
		if f.mimeType == "" {
			f.mimeType = "application/octet-stream"
		}
		if !importMimeRE.MatchString(f.mimeType) && !importExtRE.MatchString(f.name) {
			return nil, apierror.HTTP(http.StatusBadRequest, "Tipo file non supportato (atteso .xlsx o .csv)")
		}
		f.data, err = io.ReadAll(io.LimitReader(part, importMaxBytes+1))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return nil, fileTooLarge()
			}
			return nil, apierror.HTTP(http.StatusBadRequest, "Corpo multipart non valido")
		}
		if len(f.data) > importMaxBytes {
			return nil, fileTooLarge()
		}
		file = f
	}
	return file, nil
}

func fileTooLarge() error {
	return apierror.New(apierror.CodeFileTooLarge, fmt.Sprintf("File troppo grande (max %d byte)", importMaxBytes))
}

// importUsers è POST /api/users/import (campo "file").
func (h *handlers) importUsers(w http.ResponseWriter, r *http.Request) error {
	file, err := readUpload(w, r)
	if err != nil {
		return err
	}
	if file == nil {
		return apierror.New(apierror.CodeFileRequired, `File mancante (campo "file")`)
	}
	parsed, err := parseImportFile(file.data, file.name, file.mimeType)
	var ie *importError
	if errors.As(err, &ie) {
		return apierror.New(apierror.Code(ie.code), ie.msg)
	}
	if err != nil {
		return err
	}
	res := importResult{Errors: []importLineErr{}, Warnings: append([]importWarning{}, parsed.warnings...)}
	if len(parsed.rows) == 0 {
		return apierror.New(apierror.CodeEmptyFile, "CSV/XLSX deve contenere almeno una riga oltre all'intestazione")
	}
	res.Parsed = len(parsed.rows)

	q, err := queries(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	caller := identity(r)
	courses, err := q.UsersAdminCourseCodes(ctx)
	if err != nil {
		return err
	}
	courseByCode := map[string]int32{}
	for _, c := range courses {
		if k := strings.ToLower(jsTrim(c.Code)); k != "" {
			courseByCode[k] = c.ID
		}
	}
	headerMap := buildHeaderMap(parsed.headers)
	pick := func(row map[string]string, target string) *string {
		hd, ok := headerMap[target]
		if !ok {
			return nil
		}
		s := jsTrim(row[hd])
		if s == "" {
			return nil
		}
		return &s
	}

	for i, row := range parsed.rows {
		line := i + 2 // l'intestazione è la riga 1
		lineErr := func(msg string) { res.Errors = append(res.Errors, importLineErr{line, msg}) }
		email := pick(row, "email")
		if email == nil {
			lineErr("email mancante")
			res.Skipped++
			continue
		}
		firstName, lastName := pick(row, "firstName"), pick(row, "lastName")
		if firstName == nil || lastName == nil {
			lineErr("nome o cognome mancante")
			res.Skipped++
			continue
		}
		role := coerceRoleAdmin(pick(row, "role"))
		status := coerceUserStatus(pick(row, "userStatus"))
		isActive := coerceIsActive(pick(row, "isActive"))
		matricola := pick(row, "matricola")
		var courseID *int32
		if code := pick(row, "courseCode"); code != nil {
			if id, ok := courseByCode[strings.ToLower(*code)]; ok {
				courseID = &id
			} else {
				lineErr(fmt.Sprintf("codice corso \"%s\" non trovato (utente importato senza corso)", *code))
			}
		}
		created, err := h.importRow(ctx, q, caller, strings.ToLower(*email), *firstName, *lastName, role, status, isActive, matricola, courseID)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			lineErr(importErrorMessage(err))
			res.Skipped++
			continue
		}
		if created {
			res.Created++
		} else {
			res.Updated++
		}
	}
	return writeJSON(w, http.StatusOK, res)
}

// importRow crea o aggiorna l'utente di una riga; created=true se nuovo.
func (h *handlers) importRow(ctx context.Context, q *tenantdb.Queries, caller auth.User, email, firstName, lastName, role, status string,
	isActive bool, matricola *string, courseID *int32) (created bool, err error) {
	if err := mayAssignRole(caller, role); err != nil {
		return false, err
	}
	existing, err := q.UsersAdminByEmailAnyState(ctx, email)
	switch {
	case err == nil:
		if err := mayManage(ctx, q, caller, existing); err != nil {
			return false, err
		}
		next := existing
		next.FirstName, next.LastName = firstName, lastName
		next.Role, next.Status = tenantdb.EnumUsersRole(role), tenantdb.EnumUsersStatus(status)
		if matricola != nil {
			next.Matricola = matricola
		}
		next.CourseId = courseID
		next.IsActive = &isActive
		// restore() scrive sempre; update() solo se qualcosa cambia.
		if existing.DeletedAt == nil && !userChanged(existing, next) {
			return false, nil
		}
		return false, q.UsersAdminImportUpdate(ctx, tenantdb.UsersAdminImportUpdateParams{
			FirstName: firstName, LastName: lastName, Role: next.Role, Matricola: next.Matricola,
			CourseID: courseID, Status: next.Status, IsActive: &isActive, Now: h.clock(), ID: existing.ID,
		})
	case !errors.Is(err, pgx.ErrNoRows):
		return false, err
	}
	if !isEmail(email) {
		return false, errImportInvalidEmail
	}
	// Password temporanea casuale: l'admin manda poi il link di primo accesso.
	var tmp [16]byte
	if _, err := rand.Read(tmp[:]); err != nil {
		return false, err
	}
	hash, err := hashPassword(hex.EncodeToString(tmp[:]), importBcryptCost)
	if err != nil {
		return false, err
	}
	_, err = q.UsersAdminInsert(ctx, tenantdb.UsersAdminInsertParams{
		Email: email, PasswordHash: &hash, FirstName: firstName, LastName: lastName,
		Role: tenantdb.EnumUsersRole(role), Status: tenantdb.EnumUsersStatus(status),
		Matricola: matricola, CourseID: courseID, IsActive: &isActive, Now: h.clock(),
	})
	return err == nil, err
}

var errImportInvalidEmail = errors.New("email: Validation isEmail on email failed")

// importErrorMessage è il messaggio della riga scartata, come lo compone la
// 1.x dagli errori di Sequelize.
func importErrorMessage(err error) string {
	if errors.Is(err, errImportInvalidEmail) {
		return err.Error()
	}
	var ae *apierror.Error
	if errors.As(err, &ae) && ae.Status == http.StatusForbidden {
		return msgLevel
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if pgErr.Code == "23505" {
			f := strings.Join(uniqueFields(pgErr), ", ")
			if f == "" {
				f = "?"
			}
			return "Vincolo unique violato (" + f + ")"
		}
		return pgErr.Message
	}
	return "Errore creazione/aggiornamento"
}
