// Package backupsapi espone le rotte dei backup dell'istituto con le
// risposte della 1.x (routes/backups.js), sopra internal/backup:
//
//	GET    /api/admin/backups                       elenco, cartella e stato della pianificazione
//	GET    /api/admin/backups/scheduler-status      stato della pianificazione
//	PUT    /api/admin/backups/settings              impostazioni (orario, rotazione, …)
//	POST   /api/admin/backups/now                   backup immediato
//	POST   /api/admin/backups/upload                caricamento di un archivio (multipart, campo "file")
//	GET    /api/admin/backups/{filename}/download   scarica un backup
//	DELETE /api/admin/backups/{filename}            elimina un backup
//	POST   /api/admin/backups/{filename}/restore    sempre 409 RESTORE_OFFLINE_REQUIRED
//	POST   /api/admin/backups/restart               sempre 503 AUTO_RESTART_DISABLED
//
// Ogni rotta lavora solo sulla cartella dell'istituto della richiesta
// (<BACKUP_DIR>/<id istituto>/, id dal tenant risolto dall'host): un admin
// non vede né tocca i backup di un altro istituto, e i nomi dei file passano
// dall'espressione regolare della 1.x (nessun separatore, nessun traversal).
//
// Permessi: authenticate + requireRole('admin') con l'admin approvato
// (decisione del 10/12).
//
// Differenze volute rispetto alla 1.x:
//
//   - restore: il ripristino non avviene mai dal core su un database in uso.
//     Dopo gli stessi controlli della 1.x (nome, conferma, esistenza) la
//     risposta è 409 RESTORE_OFFLINE_REQUIRED con le istruzioni della 2.0:
//     lo esegue il gestore della piattaforma con «control-plane ripristina».
//   - restart: un istituto non può riavviare un servizio condiviso con gli
//     altri; risponde sempre 503 AUTO_RESTART_DISABLED (autoRestartEnabled
//     resta un'impostazione salvata, senza effetto).
//   - upload: l'archivio si controlla subito (nessun link o percorso non
//     sicuro, manifest PostgreSQL, dump senza meta-comandi di psql: 400 con
//     i codici BACKUP_* della 1.x) ed è marcato come caricato, perché il
//     ripristino lo accetti solo su richiesta esplicita. Un'estensione
//     diversa da .tar.gz è 400 UPLOAD_FAILED e un file oltre il limite 413
//     LIMIT_FILE_SIZE (nella 1.x gli errori di multer arrivano al gestore
//     centrale). Il messaggio di successo non rimanda più al pulsante
//     «Ripristina».
//   - now: la rotazione usa le soglie dell'istituto (la 1.x quelle delle
//     variabili d'ambiente, ignorando le impostazioni salvate dall'admin);
//     un backup già in corso si aspetta invece di scrivere lo stesso file
//     due volte; un errore risponde 500 senza il messaggio di pg_dump.
//   - settings: una riga nuova parte dai valori effettivi (variabili
//     d'ambiente), non dai default del modello.
//   - scheduler-status: enabled e nextRunAt vengono dalle impostazioni (il
//     job gira nel worker); lastRun è l'ultimo backup pianificato, con in più
//     l'esito della verifica d'integrità (verify).
package backupsapi

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"strings"
	"uuid"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/backup"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto.
	// Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// Service esegue i backup (config.LoadBackup, DSN dal registro).
	// Obbligatorio.
	Service *backup.Service
	Logger  *slog.Logger
}

// Mux è ciò su cui Register monta le rotte.
type Mux = configkit.Mux

type handlers struct {
	svc *backup.Service
	log *slog.Logger
}

// Register monta le rotte su mux. Tenant e connessione al suo database
// devono essere nel contesto (catena del tenant del core).
func Register(mux Mux, deps Deps) {
	if deps.Service == nil {
		panic("backupsapi: Deps.Service obbligatorio")
	}
	rt := configkit.NewRoutes("backupsapi", mux, deps.Authenticate)
	log := deps.Logger
	if log == nil {
		log = slog.Default()
	}
	h := &handlers{svc: deps.Service, log: log}
	rt.Admin("GET /api/admin/backups", h.list)
	rt.Admin("GET /api/admin/backups/scheduler-status", h.schedulerStatus)
	rt.Admin("PUT /api/admin/backups/settings", h.settings)
	rt.Admin("POST /api/admin/backups/now", h.now)
	rt.Admin("POST /api/admin/backups/upload", h.upload)
	rt.Admin("POST /api/admin/backups/restart", h.restart)
	rt.Admin("GET /api/admin/backups/{filename}/download", h.download)
	rt.Admin("DELETE /api/admin/backups/{filename}", h.delete)
	rt.Admin("POST /api/admin/backups/{filename}/restore", h.restore)
}

// Messaggi della 1.x.
const (
	msgInvalidName   = "Nome file non valido"
	msgNotFound      = "Backup non trovato"
	msgFileNotFound  = "File non trovato"
	msgNoFile        = "Nessun file caricato"
	msgBadExt        = "Estensione non valida (atteso .tar.gz)"
	msgUploadPattern = "Nome file non valido. Atteso pattern backup-YYYY-MM-DD-HHmm.tar.gz"
	msgUploadExists  = "Esiste già un backup con questo nome. Rimuovilo prima di ricaricare."
	msgConfirm       = `Conferma richiesta: il body deve contenere {"confirm":"RESTORE"}`
	msgNoUpdates     = "Nessun campo da aggiornare"
	msgBackupFailed  = "Errore esecuzione backup"
	msgFileTooLarge  = "File too large"
)

// Messaggi della 2.0 (differenze volute).
const (
	// MsgRestoreOffline è la risposta di POST .../restore.
	MsgRestoreOffline = "Il ripristino richiede manutenzione e non si esegue dall'applicazione: " +
		"lo esegue il gestore della piattaforma, che sospende l'istituto durante l'operazione " +
		"(control-plane ripristina). Comunica il nome del backup da ripristinare."
	// MsgRestartDisabled è la risposta di POST .../restart.
	MsgRestartDisabled = "Riavvio non disponibile: il servizio è condiviso fra più istituti ed è gestito dalla piattaforma."
	// MsgUploaded è la risposta di un caricamento riuscito.
	MsgUploaded = "Backup caricato. Il ripristino lo esegue il gestore della piattaforma (ripristino offline)."
)

// tenant è l'istituto della richiesta.
func tenant(r *http.Request) (backup.Tenant, error) {
	t, ok := tenancy.FromContext(r.Context())
	if !ok {
		return backup.Tenant{}, errors.New("backupsapi: nessun istituto nel contesto")
	}
	id, err := uuid.Parse(t.ID())
	if err != nil {
		return backup.Tenant{}, fmt.Errorf("backupsapi: id istituto %q: %w", t.ID(), err)
	}
	return backup.Tenant{ID: id, Loc: t.TimeZone()}, nil
}

// list è GET /api/admin/backups.
func (h *handlers) list(w http.ResponseWriter, r *http.Request) error {
	t, err := tenant(r)
	if err != nil {
		return err
	}
	db, err := configkit.DB(r)
	if err != nil {
		return err
	}
	dir := h.svc.Dir(t)
	items, err := backup.List(dir, t.Loc)
	if err != nil {
		return err
	}
	st, err := h.svc.Status(r.Context(), db, t)
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, struct {
		Backups   []backup.Item `json:"backups"`
		BackupDir string        `json:"backupDir"`
		Scheduler backup.Status `json:"scheduler"`
	}{items, dir, st})
}

// schedulerStatus è GET /api/admin/backups/scheduler-status.
func (h *handlers) schedulerStatus(w http.ResponseWriter, r *http.Request) error {
	t, err := tenant(r)
	if err != nil {
		return err
	}
	db, err := configkit.DB(r)
	if err != nil {
		return err
	}
	st, err := h.svc.Status(r.Context(), db, t)
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, st)
}

// settingsField è una riga di SETTINGS_FIELDS.
type settingsField struct {
	name     string
	isBool   bool
	min, max int
}

var settingsFields = []settingsField{
	{"autoEnabled", true, 0, 0},
	{"scheduledHour", false, 0, 23},
	{"scheduledMinute", false, 0, 59},
	{"keepDaily", false, 1, 365},
	{"keepWeekly", false, 1, 104},
	{"keepMonthly", false, 1, 60},
	{"autoRestartEnabled", true, 0, 0},
}

// settings è PUT /api/admin/backups/settings.
func (h *handlers) settings(w http.ResponseWriter, r *http.Request) error {
	body, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	bools := map[string]bool{}
	ints := map[string]int{}
	for _, f := range settingsFields {
		if !body.Has(f.name) {
			continue
		}
		raw := body[f.name]
		if f.isBool {
			v, ok := configkit.BoolOf(raw)
			if !ok {
				return apierror.New(apierror.CodeInvalidField, f.name+" deve essere booleano")
			}
			bools[f.name] = v
			continue
		}
		n, ok := configkit.Number(raw)
		if !ok || n < float64(f.min) || n > float64(f.max) || !configkit.IsIntegerNumber(n) {
			return apierror.New(apierror.CodeInvalidField, fmt.Sprintf("%s deve essere un intero tra %d e %d", f.name, f.min, f.max))
		}
		ints[f.name] = int(n)
	}
	if len(bools)+len(ints) == 0 {
		return apierror.New(apierror.CodeNoUpdates, msgNoUpdates)
	}
	t, err := tenant(r)
	if err != nil {
		return err
	}
	db, err := configkit.DB(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	cur, exists, err := h.svc.Settings(ctx, db)
	if err != nil {
		return err
	}
	next := cur
	setB := func(name string, dst *bool) {
		if v, ok := bools[name]; ok {
			*dst = v
		}
	}
	setI := func(name string, dst *int) {
		if v, ok := ints[name]; ok {
			*dst = v
		}
	}
	setB("autoEnabled", &next.AutoEnabled)
	setI("scheduledHour", &next.Hour)
	setI("scheduledMinute", &next.Minute)
	setI("keepDaily", &next.KeepDaily)
	setI("keepWeekly", &next.KeepWeekly)
	setI("keepMonthly", &next.KeepMonthly)
	setB("autoRestartEnabled", &next.AutoRestartEnabled)
	next.Source = cur.Source
	if err := h.svc.SaveSettings(ctx, db, next, exists, next != cur); err != nil {
		return err
	}
	st, err := h.svc.Status(ctx, db, t)
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, struct {
		OK        bool          `json:"ok"`
		Scheduler backup.Status `json:"scheduler"`
	}{true, st})
}

// now è POST /api/admin/backups/now.
func (h *handlers) now(w http.ResponseWriter, r *http.Request) error {
	t, err := tenant(r)
	if err != nil {
		return err
	}
	db, err := configkit.DB(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	st, _, err := h.svc.Settings(ctx, db)
	if err != nil {
		return err
	}
	// Come la 1.x: se un altro backup dell'istituto è in corso si risponde
	// subito 409, senza attendere.
	res, err := h.svc.Create(ctx, db, t, backup.CreateOptions{Keep: st.Keep(), Wait: false})
	if errors.Is(err, backup.ErrLocked) {
		return apierror.New(apierror.CodeBackupInProgress, "Un altro backup è già in corso", apierror.WithStatus(http.StatusConflict))
	}
	if err != nil {
		// Il dettaglio (stderr di pg_dump) resta nel log.
		h.log.ErrorContext(ctx, "backup: backup immediato fallito", "istituto", t.ID, "err", err)
		return apierror.HTTP(http.StatusInternalServerError, msgBackupFailed)
	}
	if res.Deleted == nil {
		res.Deleted = []string{}
	}
	return configkit.WriteJSON(w, http.StatusCreated, res)
}

// download è GET /api/admin/backups/{filename}/download.
func (h *handlers) download(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("filename")
	if !backup.ValidName(name) {
		return apierror.HTTP(http.StatusBadRequest, msgInvalidName)
	}
	t, err := tenant(r)
	if err != nil {
		return err
	}
	p, info, err := backup.Path(h.svc.Dir(t), name)
	if err != nil {
		return apierror.HTTP(http.StatusNotFound, msgNotFound)
	}
	f, err := os.Open(p)
	if err != nil {
		return apierror.HTTP(http.StatusNotFound, msgNotFound)
	}
	defer func() { _ = f.Close() }()
	// res.download di Express: allegato col nome del file.
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Cache-Control", "public, max-age=0")
	http.ServeContent(w, r, name, info.ModTime(), f)
	return nil
}

// delete è DELETE /api/admin/backups/{filename}: come la 1.x, sia il nome
// non valido sia il file assente sono 400.
func (h *handlers) delete(w http.ResponseWriter, r *http.Request) error {
	t, err := tenant(r)
	if err != nil {
		return err
	}
	switch err := backup.Delete(h.svc.Dir(t), r.PathValue("filename")); {
	case errors.Is(err, backup.ErrInvalidName):
		return apierror.HTTP(http.StatusBadRequest, msgInvalidName)
	case errors.Is(err, backup.ErrNotFound):
		return apierror.HTTP(http.StatusBadRequest, msgFileNotFound)
	case err != nil:
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, struct {
		OK bool `json:"ok"`
	}{true})
}

// restore è POST /api/admin/backups/{filename}/restore: gli stessi controlli
// della 1.x, poi sempre 409 RESTORE_OFFLINE_REQUIRED.
func (h *handlers) restore(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("filename")
	if !backup.ValidName(name) {
		return apierror.HTTP(http.StatusBadRequest, msgInvalidName)
	}
	body, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	if c, ok := configkit.StringOf(body["confirm"]); !ok || c != "RESTORE" {
		return apierror.New(apierror.CodeConfirmationRequired, msgConfirm)
	}
	t, err := tenant(r)
	if err != nil {
		return err
	}
	if _, _, err := backup.Path(h.svc.Dir(t), name); err != nil {
		return apierror.HTTP(http.StatusNotFound, msgNotFound)
	}
	return apierror.New(apierror.CodeRestoreOfflineRequired, MsgRestoreOffline, apierror.WithStatus(http.StatusConflict))
}

// restart è POST /api/admin/backups/restart.
func (h *handlers) restart(_ http.ResponseWriter, _ *http.Request) error {
	return apierror.New(apierror.CodeAutoRestartDisabled, MsgRestartDisabled, apierror.WithStatus(http.StatusServiceUnavailable))
}

// upload è POST /api/admin/backups/upload (multipart, campo "file").
func (h *handlers) upload(w http.ResponseWriter, r *http.Request) error {
	t, err := tenant(r)
	if err != nil {
		return err
	}
	max := h.svc.Config.UploadMaxBytes
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "multipart/form-data" || r.Body == nil {
		return apierror.HTTP(http.StatusBadRequest, msgNoFile)
	}
	r.Body = http.MaxBytesReader(w, r.Body, max+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		return apierror.HTTP(http.StatusBadRequest, msgNoFile)
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return apierror.HTTP(http.StatusBadRequest, msgNoFile)
		}
		if err != nil {
			return uploadErr(w, err)
		}
		if part.FormName() != "file" || part.FileName() == "" {
			_, _ = io.Copy(io.Discard, part)
			continue
		}
		name := part.FileName() // già ridotto al nome base da mime/multipart
		if i := strings.LastIndexAny(name, `/\`); i >= 0 {
			name = name[i+1:]
		}
		if !strings.HasSuffix(name, ".tar.gz") {
			return apierror.New(apierror.CodeUploadFailed, msgBadExt)
		}
		if !backup.ValidName(name) {
			return apierror.New(apierror.CodeInvalidFilename, msgUploadPattern)
		}
		lr := &limitReader{r: part, n: max}
		size, err := h.svc.SaveUpload(t, name, lr)
		switch {
		case lr.over:
			return uploadErr(w, &http.MaxBytesError{Limit: max})
		case errors.Is(err, backup.ErrExists):
			return apierror.New(apierror.CodeFileExists, msgUploadExists, apierror.WithStatus(http.StatusConflict))
		case errors.Is(err, backup.ErrUnsafeSymlink):
			return apierror.New(apierror.CodeBackupUnsafeSymlink, err.Error())
		case errors.Is(err, backup.ErrUnsafeHardlink):
			return apierror.New(apierror.CodeBackupUnsafeHardlink, err.Error())
		case errors.Is(err, backup.ErrUnsafeSQL):
			return apierror.New(apierror.CodeBackupUnsafeSQL, err.Error())
		case errors.Is(err, backup.ErrUnsafePath):
			return apierror.New(apierror.CodeBackupUnsafePath, err.Error())
		case errors.Is(err, backup.ErrBadManifest):
			return apierror.New(apierror.CodeBackupBadManifest, err.Error())
		case errors.Is(err, backup.ErrInvalidArchive):
			return apierror.New(apierror.CodeBackupInvalidArchive, "Archivio non valido o illeggibile: atteso un backup di Cadenza.")
		case err != nil:
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				return uploadErr(w, err)
			}
			return err
		}
		return configkit.WriteJSON(w, http.StatusCreated, struct {
			File      string `json:"file"`
			SizeBytes int64  `json:"sizeBytes"`
			Message   string `json:"message"`
		}{name, size, MsgUploaded})
	}
}

// uploadErr traduce gli errori di lettura del corpo.
// Oltre il limite: { error, code: "LIMIT_FILE_SIZE" } come il MulterError
// della 1.x (code non è nel catalogo degli errori: è di multer).
func uploadErr(w http.ResponseWriter, err error) error {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return configkit.WriteJSON(w, http.StatusRequestEntityTooLarge, struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}{msgFileTooLarge, "LIMIT_FILE_SIZE"})
	}
	return apierror.HTTP(http.StatusBadRequest, msgNoFile)
}

// limitReader legge al più n byte e segnala se il file li supera.
type limitReader struct {
	r    io.Reader
	n    int64
	over bool
}

func (l *limitReader) Read(p []byte) (int, error) {
	if l.n <= 0 {
		var one [1]byte
		if k, _ := l.r.Read(one[:]); k > 0 {
			l.over = true
			return 0, errors.New("file oltre il limite")
		}
		return 0, io.EOF
	}
	if int64(len(p)) > l.n {
		p = p[:l.n]
	}
	k, err := l.r.Read(p)
	l.n -= int64(k)
	return k, err
}
