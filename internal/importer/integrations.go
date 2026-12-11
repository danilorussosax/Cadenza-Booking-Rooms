package importer

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/usersapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Import anagrafico da Isidata ed ESSE3 con anteprima e applicazione:
// services/integrations/importWorkflow.js della 1.x.
//
// Ogni utente si applica in un savepoint, come nella 1.x dalla correzione
// df7b1c1: un errore del database su un utente (email o matricola già usate
// da un utente cancellato, testo troppo lungo) annulla solo quell'utente e
// finisce fra gli errori per riga (rowErrors nella risposta, errorPayload
// nel run). Conteggi, diffSnapshot e createdUserIds riflettono solo ciò che
// è stato salvato. Un admin che corrisponde a una riga non si modifica mai
// (avviso IMPORT_ADMIN_SKIPPED, 12c8be0).
//
// Differenze volute rispetto alla 1.x:
//
//   - la transazione SERIALIZABLE si ripete (fino a 5 volte) su un
//     fallimento di serializzazione, invece di fallire alla prima;
//   - un errore fatale registra nel run { kind: "fatal", msg } senza lo
//     stack di Node.

// Profile è un provider dell'import (services/integrations/profiles.js).
type Profile struct {
	Source      string
	DisplayName string
}

// Profiles sono i provider ammessi.
var Profiles = map[string]Profile{
	"isidata": {Source: "isidata", DisplayName: "Isidata"},
	"esse3":   {Source: "esse3", DisplayName: "ESSE3 (CINECA)"},
}

// TxDB è la connessione dell'istituto che apre transazioni
// (*pgxpool.Conn nel core).
type TxDB interface {
	tenantdb.DBTX
	BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
}

// Integrations esegue anteprima e applicazione.
type Integrations struct {
	Temp   TempStore
	Logger *slog.Logger
	// Now è l'orologio (nil → time.Now).
	Now func() time.Time
}

func (in *Integrations) now() time.Time {
	if in.Now != nil {
		return in.Now().UTC().Truncate(time.Millisecond)
	}
	return nowMillis()
}

func (in *Integrations) log() *slog.Logger {
	if in.Logger != nil {
		return in.Logger
	}
	return slog.Default()
}

// UploadedFile è req.file di multer.
type UploadedFile struct {
	Data     []byte
	Name     string
	MimeType string
}

// built sono gli utenti del file (buildExternals).
type built struct {
	externals []*ExternalUser
	headers   []string
	headerMap *headerMap
	warnings  []MappingWarning
}

func buildExternals(data []byte, filename, mimeType string, overrides *Pairs) (built, error) {
	p, err := usersapi.ParseImportFile(data, filename, mimeType)
	var fe *usersapi.ImportFileError
	if errors.As(err, &fe) {
		code := fe.Code
		if code == "" {
			code = string(apierror.CodeParseFailed)
		}
		return built{}, apierror.New(apierror.Code(code), fe.Msg)
	}
	if err != nil {
		return built{}, err
	}
	headers := p.Headers
	if headers == nil {
		headers = []string{}
	}
	b := built{headers: headers, headerMap: buildHeaderMap(headers, overrides), externals: []*ExternalUser{}}
	// Chiavi delle righe nell'ordine di Object.keys (prima comparsa).
	var keys []string
	seen := map[string]bool{}
	for _, h := range headers {
		if !seen[h] {
			seen[h] = true
			keys = append(keys, h)
		}
	}
	for _, w := range p.Warnings {
		b.warnings = append(b.warnings, MappingWarning{Row: w.Row, Msg: w.Msg})
	}
	for i, row := range p.Rows {
		u, msg := applyMapping(row, keys, b.headerMap)
		if u == nil {
			n := i + 2
			b.warnings = append(b.warnings, MappingWarning{Row: &n, Msg: msg})
			continue
		}
		b.externals = append(b.externals, u)
	}
	if b.warnings == nil {
		b.warnings = []MappingWarning{}
	}
	return b, nil
}

// matchingUsers è loadMatchingLocalUsers.
func matchingUsers(ctx context.Context, q *tenantdb.Queries, externals []*ExternalUser, source string) ([]tenantdb.User, error) {
	var matricole, emails, ids []string
	for _, e := range externals {
		if e.Matricola != nil && *e.Matricola != "" {
			matricole = append(matricole, *e.Matricola)
		}
		if e.Email != nil && *e.Email != "" {
			emails = append(emails, *e.Email)
		}
		if e.ExternalID != "" {
			ids = append(ids, e.ExternalID)
		}
	}
	return q.ImpMatchingUsers(ctx, tenantdb.ImpMatchingUsersParams{
		Source: source, Matricole: nonNil(matricole), Emails: nonNil(emails), ExternalIds: nonNil(ids),
	})
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// courseCodeMap è loadCourseCodeToIdMap: codice (senza spazi ai bordi) →
// id dei corsi attivi.
func courseCodeMap(ctx context.Context, q *tenantdb.Queries) (map[string]int32, error) {
	rows, err := q.ImpActiveCourseCodes(ctx)
	if err != nil {
		return nil, err
	}
	m := map[string]int32{}
	for _, r := range rows {
		if r.Code != "" {
			m[configkit.JSTrim(r.Code)] = r.ID
		}
	}
	return m, nil
}

// ---------------------------------------------------------------------------
// Anteprima
// ---------------------------------------------------------------------------

// PreviewInput è la richiesta di anteprima.
type PreviewInput struct {
	Tenant           string // id dell'istituto (cartella dei file temporanei)
	Source           string
	File             *UploadedFile // nil = nessun file
	MappingOverrides json.RawMessage
	ActorID          int32
}

type previewSummary struct {
	Fetched  int              `json:"fetched"`
	Warnings []MappingWarning `json:"warnings"`
	ToCreate int              `json:"toCreate"`
	ToUpdate int              `json:"toUpdate"`
	ToOrphan int              `json:"toOrphan"`
}

type previewLocal struct {
	ID             int32   `json:"id"`
	Email          string  `json:"email"`
	FirstName      string  `json:"firstName"`
	LastName       string  `json:"lastName"`
	Role           string  `json:"role"`
	Matricola      *string `json:"matricola"`
	ExternalSource *string `json:"externalSource"`
	ExternalID     *string `json:"externalId"`
	IsActive       *bool   `json:"isActive"`
	Status         string  `json:"status"`
	ContractType   *string `json:"contractType"`
	CourseID       *int32  `json:"courseId"`
}

type previewUpdate struct {
	Local         previewLocal  `json:"local"`
	External      *ExternalUser `json:"external"`
	FieldsChanged []string      `json:"fieldsChanged"`
	LinkChanged   bool          `json:"linkChanged"`
}

type previewOrphan struct {
	ID        int32   `json:"id"`
	Email     string  `json:"email"`
	FirstName string  `json:"firstName"`
	LastName  string  `json:"lastName"`
	Role      string  `json:"role"`
	Matricola *string `json:"matricola"`
	IsActive  *bool   `json:"isActive"`
}

type previewDiff struct {
	ToCreate []*ExternalUser `json:"toCreate"`
	ToUpdate []previewUpdate `json:"toUpdate"`
	ToOrphan []previewOrphan `json:"toOrphan"`
}

// PreviewResponse è la risposta dell'anteprima.
type PreviewResponse struct {
	Token            string         `json:"token"`
	Hash             string         `json:"hash"`
	Headers          []string       `json:"headers"`
	HeaderMap        *Pairs         `json:"headerMap"`
	DetectedHeaders  []string       `json:"detectedHeaders"`
	EffectiveMapping *Pairs         `json:"effectiveMapping"`
	AutoDetected     *Pairs         `json:"autoDetected"`
	Summary          previewSummary `json:"summary"`
	SoftWarnings     []SoftWarning  `json:"softWarnings"`
	SafetyChecks     SafetyChecks   `json:"safetyChecks"`
	Diff             previewDiff    `json:"diff"`
}

// Preview calcola il diff senza toccare il database e conserva il file per
// l'applicazione.
func (in *Integrations) Preview(ctx context.Context, db tenantdb.DBTX, p PreviewInput) (*PreviewResponse, error) {
	if p.File == nil {
		return nil, apierror.New(apierror.CodeFileRequired, `File mancante (campo "file")`)
	}
	overrides, err := parseOverridesInput(p.MappingOverrides)
	if err != nil {
		return nil, validationFailed(err)
	}
	b, err := buildExternals(p.File.Data, p.File.Name, p.File.MimeType, overrides)
	if err != nil {
		return nil, err
	}
	q := tenantdb.New(db)
	locals, err := matchingUsers(ctx, q, b.externals, p.Source)
	if err != nil {
		return nil, err
	}
	codes, err := courseCodeMap(ctx, q)
	if err != nil {
		return nil, err
	}
	d := computeDiff(b.externals, locals, p.Source, codes)
	total, err := q.ImpCountActiveExternal(ctx, &p.Source)
	if err != nil {
		return nil, err
	}
	safety := computeSafetyChecks(d, total)
	token, hash, err := in.Temp.Persist(p.Tenant, p.ActorID, p.File.Data, p.File.Name)
	if err != nil {
		return nil, err
	}
	in.log().InfoContext(ctx, "anteprima dell'import generata", "source", p.Source, "actorId", p.ActorID,
		"rows", len(b.externals), "toCreate", len(d.ToCreate), "toUpdate", len(d.ToUpdate),
		"toOrphan", len(d.ToOrphan), "warnings", len(b.warnings))

	res := &PreviewResponse{
		Token: token, Hash: hash, Headers: b.headers, HeaderMap: b.headerMap, DetectedHeaders: b.headers,
		EffectiveMapping: effectiveMapping(b.headers, b.headerMap),
		AutoDetected:     effectiveMapping(b.headers, buildHeaderMap(b.headers, nil)),
		Summary: previewSummary{Fetched: len(b.externals), Warnings: b.warnings, ToCreate: len(d.ToCreate),
			ToUpdate: len(d.ToUpdate), ToOrphan: len(d.ToOrphan)},
		SoftWarnings: d.Warnings, SafetyChecks: safety,
		Diff: previewDiff{ToCreate: d.ToCreate, ToUpdate: []previewUpdate{}, ToOrphan: []previewOrphan{}},
	}
	for _, u := range d.ToUpdate {
		l := u.Local
		res.Diff.ToUpdate = append(res.Diff.ToUpdate, previewUpdate{
			Local: previewLocal{ID: l.ID, Email: l.Email, FirstName: l.FirstName, LastName: l.LastName,
				Role: string(l.Role), Matricola: l.Matricola, ExternalSource: l.ExternalSource, ExternalID: l.ExternalId,
				IsActive: l.IsActive, Status: string(l.Status), ContractType: l.ContractType, CourseID: l.CourseId},
			External: u.External, FieldsChanged: u.FieldsChanged, LinkChanged: u.LinkChanged,
		})
	}
	for _, l := range d.ToOrphan {
		res.Diff.ToOrphan = append(res.Diff.ToOrphan, previewOrphan{ID: l.ID, Email: l.Email, FirstName: l.FirstName,
			LastName: l.LastName, Role: string(l.Role), Matricola: l.Matricola, IsActive: l.IsActive})
	}
	return res, nil
}

func validationFailed(err error) error {
	var oe *OverridesError
	if errors.As(err, &oe) {
		return apierror.New(apierror.CodeValidationFailed, oe.Msg)
	}
	return err
}

// ---------------------------------------------------------------------------
// Applicazione
// ---------------------------------------------------------------------------

// ApplyInput è il corpo JSON dell'applicazione.
type ApplyInput struct {
	Tenant  string
	Source  string
	ActorID int32
	// Body sono i campi del corpo (token, confirmedDiffHash,
	// mappingOverrides, confirmCriticalWarnings).
	Body configkit.Body
}

// ApplySummary è summary della risposta.
type ApplySummary struct {
	Fetched  int              `json:"fetched"`
	Created  int              `json:"created"`
	Updated  int              `json:"updated"`
	Orphaned int              `json:"orphaned"`
	Errors   int              `json:"errors"`
	Warnings []MappingWarning `json:"warnings"`
}

// ApplyResponse è la risposta 201.
type ApplyResponse struct {
	RunID   int32        `json:"runId"`
	Status  string       `json:"status"`
	Summary ApplySummary `json:"summary"`
	// RowErrors sono gli utenti scartati (gli altri sono stati salvati).
	RowErrors []any `json:"rowErrors"`
	// SoftWarnings sono gli avvisi non bloccanti del diff applicato.
	SoftWarnings   []SoftWarning `json:"softWarnings"`
	CreatedUserIDs []int32       `json:"createdUserIds"`
}

var hashRE = regexp.MustCompile(`(?i)^[a-f0-9]{64}$`)

// Apply rilegge il file dell'anteprima, ne verifica l'hash e applica il
// diff ricalcolato in una transazione SERIALIZABLE, registrando sempre un
// run in integration_sync_runs.
func (in *Integrations) Apply(ctx context.Context, db TxDB, a ApplyInput) (*ApplyResponse, error) {
	token, hash, err := checkTokenRequest(a)
	if err != nil {
		return nil, err
	}
	overrides, err := sanitizeOverrides(a.Body["mappingOverrides"])
	if err != nil {
		return nil, validationFailed(err)
	}
	data := in.Temp.Read(a.Tenant, token)
	if data == nil {
		return nil, apierror.New(apierror.CodeTokenExpired, "File scaduto o non trovato — ricarica e riavvia la procedura",
			apierror.WithStatus(http.StatusGone))
	}
	sum := sha256.Sum256(data)
	want, _ := hex.DecodeString(strings.ToLower(hash))
	if subtle.ConstantTimeCompare(sum[:], want) != 1 {
		return nil, apierror.New(apierror.CodeHashMismatch, "Hash file non coincide — ricarica la preview",
			apierror.WithStatus(http.StatusConflict))
	}
	b, err := buildExternals(data, token, "", overrides)
	if err != nil {
		return nil, err
	}

	// Controllo di sicurezza sul diff prospettico, fuori transazione.
	q := tenantdb.New(db)
	locals, err := matchingUsers(ctx, q, b.externals, a.Source)
	if err != nil {
		return nil, err
	}
	total, err := q.ImpCountActiveExternal(ctx, &a.Source)
	if err != nil {
		return nil, err
	}
	safety := computeSafetyChecks(computeDiff(b.externals, locals, a.Source, nil), total)
	var critical []string
	for _, w := range safety.Warnings {
		if w.Level == "critical" {
			critical = append(critical, w.Code)
		}
	}
	confirmed := bytes.Equal(bytes.TrimSpace(a.Body["confirmCriticalWarnings"]), []byte("true"))
	if len(critical) > 0 && !confirmed {
		return nil, apierror.New(apierror.CodeCriticalWarningsPresent, "Sono presenti warning critici: richiesta conferma esplicita",
			apierror.WithStatus(http.StatusConflict), apierror.WithExtra("criticalCodes", critical),
			apierror.WithExtra("safetyChecks", safety))
	}

	cfg, err := q.ImpConfigByProvider(ctx, a.Source)
	var config *tenantdb.IntegrationConfig
	switch {
	case err == nil:
		config = &cfg
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	runParams := tenantdb.ImpInsertRunParams{Provider: a.Source, ActorID: &a.ActorID, Now: in.now(),
		Fetched: int32(len(b.externals))}
	if config != nil {
		runParams.ConfigID, runParams.InstituteID = &config.ID, &config.InstituteId
	}
	runID, err := q.ImpInsertRun(ctx, runParams)
	if err != nil {
		return nil, err
	}

	res, err := in.applyWithRetry(ctx, db, b.externals, a.Source)
	if err != nil {
		now := in.now()
		payload, _ := marshalJS([]map[string]string{{"kind": "fatal", "msg": err.Error()}})
		_ = q.ImpFailRun(context.WithoutCancel(ctx), tenantdb.ImpFailRunParams{Now: &now, ErrorPayload: payload, ID: runID})
		in.log().ErrorContext(ctx, "applicazione dell'import fallita", "source", a.Source, "err", err)
		return nil, err
	}
	status := "success"
	if res.errors > 0 {
		status = "failed"
		if res.created+res.updated+res.orphaned > 0 {
			status = "partial"
		}
	}
	snapshot, err := diffSnapshot(res.diff, b.warnings)
	if err != nil {
		return nil, err
	}
	var errorPayload []byte
	if len(res.errorPayload) > 0 {
		if errorPayload, err = marshalJS(res.errorPayload); err != nil {
			return nil, err
		}
	}
	now := in.now()
	if err := q.ImpFinishRun(ctx, tenantdb.ImpFinishRunParams{
		Now: &now, Status: status, Created: int32(res.created), Updated: int32(res.updated),
		Orphaned: int32(res.orphaned), Errors: int32(res.errors), ErrorPayload: errorPayload,
		DiffSnapshot: snapshot, ID: runID,
	}); err != nil {
		return nil, err
	}
	if config != nil {
		summary, _ := marshalJS(struct {
			Fetched  int `json:"fetched"`
			Created  int `json:"created"`
			Updated  int `json:"updated"`
			Orphaned int `json:"orphaned"`
			Errors   int `json:"errors"`
		}{len(b.externals), res.created, res.updated, res.orphaned, res.errors})
		var lastErr *string
		if res.errors > 0 {
			s := fmt.Sprintf("%d errori; vedi run #%d", res.errors, runID)
			lastErr = &s
		}
		if err := q.ImpUpdateConfigLastRun(ctx, tenantdb.ImpUpdateConfigLastRunParams{
			Now: &now, Status: &status, Summary: summary, LastErrorMessage: lastErr, ID: config.ID,
		}); err != nil {
			return nil, err
		}
	}
	in.Temp.Remove(a.Tenant, token)
	in.log().InfoContext(ctx, "import applicato", "source", a.Source, "runId", runID, "actorId", a.ActorID,
		"created", res.created, "updated", res.updated, "orphaned", res.orphaned, "errors", res.errors, "status", status)
	ids := res.createdIDs
	if ids == nil {
		ids = []int32{}
	}
	rowErrors := res.errorPayload
	if rowErrors == nil {
		rowErrors = []any{}
	}
	return &ApplyResponse{RunID: runID, Status: status, CreatedUserIDs: ids, Summary: ApplySummary{
		Fetched: len(b.externals), Created: res.created, Updated: res.updated, Orphaned: res.orphaned,
		Errors: res.errors, Warnings: b.warnings,
	}, RowErrors: rowErrors, SoftWarnings: res.diff.Warnings}, nil
}

// checkTokenRequest è assertTokenRequest: token e hash presenti e ben
// formati, token dell'admin che chiama.
func checkTokenRequest(a ApplyInput) (token, hash string, err error) {
	rawToken, rawHash := a.Body["token"], a.Body["confirmedDiffHash"]
	if !configkit.Truthy(rawToken) || !configkit.Truthy(rawHash) {
		return "", "", apierror.New(apierror.CodeValidationFailed, "token e confirmedDiffHash sono obbligatori")
	}
	token, ok := configkit.StringOf(rawToken)
	if !ok || !tokenRE.MatchString(token) {
		return "", "", apierror.New(apierror.CodeTokenInvalid, "token non valido")
	}
	hash, ok = configkit.StringOf(rawHash)
	if !ok || !hashRE.MatchString(hash) {
		return "", "", apierror.New(apierror.CodeValidationFailed, "hash non valido")
	}
	owner, _, _ := strings.Cut(token, "-")
	if owner != strconv.Itoa(int(a.ActorID)) {
		return "", "", apierror.New(apierror.CodeTokenForeign, "token non appartenente all'admin corrente",
			apierror.WithStatus(http.StatusForbidden))
	}
	return token, hash, nil
}

// applyResult è l'esito di applyDiffInTransaction. diff contiene solo le
// operazioni salvate (le righe scartate stanno in errorPayload).
type applyResult struct {
	created, updated, orphaned, errors int
	errorPayload                       []any
	diff                               Diff
	createdIDs                         []int32
}

// rowWho identifica l'utente di un errore per riga (rowError della 1.x):
// userId solo per un utente esistente.
type rowWho struct {
	userID     *int32
	externalID *string
	matricola  *string
	email      *string
}

// applyWithRetry ripete la transazione SERIALIZABLE sui fallimenti di
// serializzazione (la 1.x fallisce al primo).
func (in *Integrations) applyWithRetry(ctx context.Context, db TxDB, externals []*ExternalUser, source string) (applyResult, error) {
	for attempt := 0; ; attempt++ {
		res, err := in.applyOnce(ctx, db, externals, source)
		var pg *pgconn.PgError
		if err == nil || !errors.As(err, &pg) || (pg.Code != "40001" && pg.Code != "40P01") || attempt >= 4 {
			return res, err
		}
		for _, e := range externals {
			e.CourseID = nil // il diff si ricalcola da capo
		}
	}
}

func (in *Integrations) applyOnce(ctx context.Context, db TxDB, externals []*ExternalUser, source string) (res applyResult, err error) {
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return res, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(context.WithoutCancel(ctx))
		}
	}()
	q := tenantdb.New(tx)
	locals, err := matchingUsers(ctx, q, externals, source)
	if err != nil {
		return res, err
	}
	// Il catalogo dei corsi si rilegge nella transazione.
	codes, err := courseCodeMap(ctx, q)
	if err != nil {
		return res, err
	}
	diff := computeDiff(externals, locals, source, codes)
	res.diff = Diff{ToCreate: []*ExternalUser{}, ToUpdate: []UpdateItem{}, ToOrphan: []tenantdb.User{}, Warnings: diff.Warnings}
	now := in.now()
	label := source
	if p, ok := Profiles[source]; ok {
		label = p.DisplayName
	}
	record := func(kind string, who func() rowWho, fn func() error) (bool, error) {
		ok, err := savepoint(ctx, tx, fn)
		if err != nil {
			return false, err
		}
		if !ok.ok {
			res.errors++
			w := who()
			p := NewPairs()
			p.Set("kind", kind)
			if w.userID != nil {
				p.Set("userId", *w.userID)
			}
			p.Set("externalId", w.externalID)
			p.Set("matricola", w.matricola)
			p.Set("email", w.email)
			p.Set("msg", ok.msg)
			res.errorPayload = append(res.errorPayload, p)
			in.log().WarnContext(ctx, "import: utente non applicato", "source", source, "kind", kind, "err", ok.msg)
		}
		return ok.ok, nil
	}
	// existing è l'identità di un utente locale; Sequelize assegna i valori
	// all'istanza prima di salvarla, quindi un errore di update riporta
	// quelli nuovi.
	existing := func(u *tenantdb.User) func() rowWho {
		return func() rowWho {
			id := u.ID
			return rowWho{userID: &id, externalID: u.ExternalId, matricola: u.Matricola, email: &u.Email}
		}
	}

	for _, ext := range diff.ToCreate {
		var newID int32
		ok, err := record("create", func() rowWho {
			id := ext.ExternalID
			return rowWho{externalID: &id, matricola: ext.Matricola, email: ext.Email}
		}, func() error {
			courseID := ext.CourseID
			if courseID == nil && (ext.CourseCode != nil || ext.CourseName != nil) {
				id, err := resolveCourse(ctx, q, ext.CourseCode, ext.CourseName, now)
				if err != nil {
					return err
				}
				courseID = id
			}
			email := ""
			if ext.Email != nil {
				email = *ext.Email
			} else {
				email = "import-" + safeLocalPart(ext.ExternalID) + "@imported.local"
			}
			if !configkit.IsEmail(email) {
				return errInvalidEmail
			}
			isActive := ext.Status == "active"
			id, err := q.ImpInsertExternalUser(ctx, tenantdb.ImpInsertExternalUserParams{
				Email: email, FirstName: ext.FirstName, LastName: ext.LastName, Role: tenantdb.EnumUsersRole(ext.Role),
				Matricola: ext.Matricola, CourseID: courseID, IsActive: &isActive, ExternalSource: &source,
				ExternalID: &ext.ExternalID, Now: &now, ContractType: ext.ContractType,
			})
			newID = id
			return err
		})
		if err != nil {
			return res, err
		}
		if ok {
			res.created++
			res.createdIDs = append(res.createdIDs, newID)
			res.diff.ToCreate = append(res.diff.ToCreate, ext)
		}
	}

	for _, item := range diff.ToUpdate {
		u, ext := item.Local, item.External
		reported := u
		ok, err := record("update", existing(&reported), func() error {
			next := u
			next.ExternalSource = &source
			if ext.ExternalID != "" {
				next.ExternalId = &ext.ExternalID
			}
			emailChanged := false
			for _, f := range item.FieldsChanged {
				switch f {
				case "isActive":
					v := ext.Status == "active"
					next.IsActive = &v
				case "contractType":
					next.ContractType = ext.ContractType
				case "email":
					if ext.Email != nil {
						next.Email = *ext.Email
					}
					emailChanged = next.Email != u.Email
				case "firstName":
					next.FirstName = ext.FirstName
				case "lastName":
					next.LastName = ext.LastName
				case "role":
					next.Role = tenantdb.EnumUsersRole(ext.Role)
				case "matricola":
					if ext.Matricola != nil {
						next.Matricola = ext.Matricola
					}
				}
			}
			if ext.CourseID != nil && !eqInt32Ptr(ext.CourseID, u.CourseId) {
				next.CourseId = ext.CourseID
			} else if ext.CourseID == nil && (ext.CourseCode != nil || ext.CourseName != nil) {
				id, err := resolveCourse(ctx, q, ext.CourseCode, ext.CourseName, now)
				if err != nil {
					return err
				}
				if id != nil && !eqInt32Ptr(id, u.CourseId) {
					next.CourseId = id
				}
			}
			reported = next
			// Sequelize valida solo i campi cambiati.
			if emailChanged && !configkit.IsEmail(next.Email) {
				return errInvalidEmail
			}
			return q.ImpUpdateExternalUser(ctx, tenantdb.ImpUpdateExternalUserParams{
				ExternalSource: next.ExternalSource, ExternalID: next.ExternalId, Now: &now, Email: next.Email,
				FirstName: next.FirstName, LastName: next.LastName, Role: next.Role, Matricola: next.Matricola,
				IsActive: next.IsActive, ContractType: next.ContractType, CourseID: next.CourseId, ID: u.ID,
			})
		})
		if err != nil {
			return res, err
		}
		if ok {
			res.updated++
			// Come l'istanza di Sequelize dopo update: i valori salvati.
			item.Local = reported
			res.diff.ToUpdate = append(res.diff.ToUpdate, item)
		}
	}

	note := fmt.Sprintf("Non più presente nell'export %s del %s", label, now.UTC().Format(time.DateOnly))
	for _, u := range diff.ToOrphan {
		ok, err := record("orphan", existing(&u), func() error {
			return q.ImpOrphanUser(ctx, tenantdb.ImpOrphanUserParams{Note: &note, Now: &now, ID: u.ID})
		})
		if err != nil {
			return res, err
		}
		if ok {
			res.orphaned++
			res.diff.ToOrphan = append(res.diff.ToOrphan, u)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return res, err
	}
	return res, nil
}

// errInvalidEmail è il SequelizeValidationError del validatore isEmail.
var errInvalidEmail = errors.New("Validation error: Validation isEmail on email failed")

// msgInvalidEmail è errInvalidEmail come lo descrive describeDbError
// ("path: message" degli errori di validazione).
const msgInvalidEmail = "email: Validation isEmail on email failed"

type recordOutcome struct {
	ok  bool
	msg string
}

// savepoint esegue fn in un savepoint: un errore di validazione o del
// database annulla solo fn (outcome.ok=false con il messaggio di riga);
// gli altri errori (contesto, connessione) interrompono l'applicazione.
func savepoint(ctx context.Context, tx pgx.Tx, fn func() error) (recordOutcome, error) {
	if _, err := tx.Exec(ctx, "SAVEPOINT import_record"); err != nil {
		return recordOutcome{}, err
	}
	err := fn()
	if err == nil {
		_, err := tx.Exec(ctx, "RELEASE SAVEPOINT import_record")
		return recordOutcome{ok: true}, err
	}
	var pg *pgconn.PgError
	switch {
	case errors.Is(err, errInvalidEmail):
	case errors.As(err, &pg):
		if pg.Code == "40001" || pg.Code == "40P01" {
			return recordOutcome{}, err // la transazione va ripetuta
		}
	default:
		return recordOutcome{}, err
	}
	if _, rbErr := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT import_record"); rbErr != nil {
		return recordOutcome{}, rbErr
	}
	return recordOutcome{msg: recordErrorMessage(err)}, nil
}

// recordErrorMessage è describeDbError della 1.x: per un vincolo UNIQUE i
// campi coinvolti, per la validazione "campo: messaggio", altrimenti il
// messaggio di PostgreSQL.
func recordErrorMessage(err error) string {
	if errors.Is(err, errInvalidEmail) {
		return msgInvalidEmail
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		if pg.Code == "23505" {
			var fields []string
			if m := uniqueKeyRE.FindStringSubmatch(strings.ReplaceAll(pg.Detail, `"`, "")); m != nil {
				seen := map[string]bool{}
				for _, f := range strings.Split(m[1], ", ") {
					if f != "" && !seen[f] {
						seen[f] = true
						fields = append(fields, f)
					}
				}
			}
			list := strings.Join(fields, ", ")
			if list == "" {
				list = "vincolo unico"
			}
			return "Valore già usato da un altro utente (anche cancellato): " + list
		}
		return pg.Message
	}
	return err.Error()
}

func eqInt32Ptr(a, b *int32) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

var (
	localPartRE = regexp.MustCompile(`[^a-z0-9._-]+`)
	edgeDashRE  = regexp.MustCompile(`^-+|-+$`)
)

// safeLocalPart è la parte locale dell'email segnaposto degli utenti senza
// email: l'externalId ridotto a [a-z0-9._-], al più 60 caratteri.
func safeLocalPart(externalID string) string {
	s := externalID
	if s == "" {
		s = randomHex(4)
	}
	s = edgeDashRE.ReplaceAllString(localPartRE.ReplaceAllString(strings.ToLower(s), "-"), "")
	s = configkit.SliceUTF16(s, 60)
	if s == "" {
		s = randomHex(4)
	}
	return s
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// resolveCourse è resolveCourse: il corso per codice, poi per nome (anche
// inattivi, non cancellati); altrimenti lo crea.
func resolveCourse(ctx context.Context, q *tenantdb.Queries, code, name *string, now time.Time) (*int32, error) {
	if code != nil && *code != "" {
		c, err := q.ImpCourseByCode(ctx, *code)
		if err == nil {
			return &c.ID, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}
	if name != nil && *name != "" {
		c, err := q.ImpCourseByName(ctx, *name)
		if err == nil {
			return &c.ID, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}
	var newCode, newName string
	switch {
	case code != nil && *code != "":
		newCode = *code
	default:
		newCode = configkit.SliceUTF16(configkit.JSTrim(*name), 32)
	}
	if name != nil && *name != "" {
		newName = *name
	} else {
		newName = *code
	}
	id, err := q.ImpInsertCourseOnDemand(ctx, tenantdb.ImpInsertCourseOnDemandParams{Code: newCode, Name: newName, Now: now})
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// diffSnapshot è lo snapshot "leggero" del run (senza raw), con la
// matricola per il confronto fra run.
func diffSnapshot(d Diff, warnings []MappingWarning) ([]byte, error) {
	type create struct {
		Matricola  *string `json:"matricola"`
		ExternalID string  `json:"externalId"`
		Email      *string `json:"email"`
		Role       string  `json:"role"`
	}
	type update struct {
		UserID        int32    `json:"userId"`
		Matricola     *string  `json:"matricola"`
		ExternalID    string   `json:"externalId"`
		FieldsChanged []string `json:"fieldsChanged"`
	}
	type orphan struct {
		UserID     int32   `json:"userId"`
		Matricola  *string `json:"matricola"`
		ExternalID *string `json:"externalId"`
	}
	soft := d.Warnings
	if soft == nil {
		soft = []SoftWarning{}
	}
	snap := struct {
		ToCreate     []create         `json:"toCreate"`
		ToUpdate     []update         `json:"toUpdate"`
		ToOrphan     []orphan         `json:"toOrphan"`
		Warnings     []MappingWarning `json:"warnings"`
		SoftWarnings []SoftWarning    `json:"softWarnings"`
	}{[]create{}, []update{}, []orphan{}, warnings, soft}
	for _, e := range d.ToCreate {
		snap.ToCreate = append(snap.ToCreate, create{e.Matricola, e.ExternalID, e.Email, e.Role})
	}
	for _, u := range d.ToUpdate {
		m := u.Local.Matricola
		if m == nil {
			m = u.External.Matricola
		}
		snap.ToUpdate = append(snap.ToUpdate, update{u.Local.ID, m, u.External.ExternalID, u.FieldsChanged})
	}
	for _, u := range d.ToOrphan {
		snap.ToOrphan = append(snap.ToOrphan, orphan{u.ID, u.Matricola, u.ExternalId})
	}
	return marshalJS(snap)
}
