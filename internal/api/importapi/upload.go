package importapi

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/importer"
)

// Lettura dei file caricati come multer.single('file') con memoryStorage
// della 1.x: il primo file del campo "file", i campi di testo in req.body
// (un nome ripetuto diventa un array), il filtro sul tipo e il limite di
// dimensione. Un corpo che non è multipart lascia req.file assente.

// uploadSpec è la configurazione di un'istanza di multer.
type uploadSpec struct {
	maxBytes int64
	// accept è il fileFilter: nome originale e tipo del file.
	accept    func(name, mimeType string) bool
	rejectMsg string
}

// uploadError è l'errore di multer: MulterError con il suo codice, oppure
// l'errore del fileFilter o del parser (code vuoto).
type uploadError struct {
	status int
	code   string
	msg    string
}

func (e *uploadError) Error() string { return e.msg }

// multerMessages sono i messaggi di MulterError.
const (
	msgFileTooLarge    = "File too large"
	msgUnexpectedField = "Unexpected file field"
	msgUnexpectedEnd   = "Unexpected end of form"
	msgMalformed       = "Malformed part header"
)

// upload è il risultato della lettura.
type upload struct {
	file   *importer.UploadedFile
	fields map[string][]string
}

// field è req.body[k] come String(...) di JavaScript (array uniti da ",").
func (u upload) field(k string) (string, bool) {
	v, ok := u.fields[k]
	if !ok {
		return "", false
	}
	return strings.Join(v, ","), true
}

// readUpload legge il corpo multipart.
func readUpload(w http.ResponseWriter, r *http.Request, spec uploadSpec) (upload, error) {
	out := upload{fields: map[string][]string{}}
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "multipart/form-data" || r.Body == nil {
		return out, nil
	}
	// Margine per i campi e le intestazioni delle parti; il file ha il suo
	// limite.
	r.Body = http.MaxBytesReader(w, r.Body, spec.maxBytes+(2<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		return out, &uploadError{status: http.StatusBadRequest, msg: msgMalformed}
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return out, partError(err)
		}
		name := part.FormName()
		filename, isFile := partFileName(part)
		ctype := partType(part)
		if !isFile && ctype != "application/octet-stream" {
			data, err := io.ReadAll(io.LimitReader(part, 1<<20))
			if err != nil {
				return out, partError(err)
			}
			if name != "" {
				out.fields[name] = append(out.fields[name], string(data))
			}
			continue
		}
		if name != "file" || out.file != nil {
			return out, &uploadError{status: http.StatusBadRequest, code: "LIMIT_UNEXPECTED_FILE", msg: msgUnexpectedField}
		}
		if !spec.accept(filename, ctype) {
			return out, &uploadError{status: http.StatusBadRequest, msg: spec.rejectMsg}
		}
		data, err := io.ReadAll(io.LimitReader(part, spec.maxBytes+1))
		if err != nil {
			return out, partError(err)
		}
		if int64(len(data)) > spec.maxBytes {
			return out, &uploadError{status: http.StatusRequestEntityTooLarge, code: "LIMIT_FILE_SIZE", msg: msgFileTooLarge}
		}
		out.file = &importer.UploadedFile{Data: data, Name: filename, MimeType: ctype}
	}
}

func partError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return &uploadError{status: http.StatusRequestEntityTooLarge, code: "LIMIT_FILE_SIZE", msg: msgFileTooLarge}
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return &uploadError{status: http.StatusBadRequest, msg: msgUnexpectedEnd}
	}
	return &uploadError{status: http.StatusBadRequest, msg: msgMalformed}
}

// partFileName è il filename della parte (basename, come busboy) e se la
// parte è un file (parametro filename presente, anche vuoto).
func partFileName(p *multipart.Part) (string, bool) {
	_, params, err := mime.ParseMediaType(p.Header.Get("Content-Disposition"))
	if err != nil {
		return "", false
	}
	name, ok := params["filename"]
	if !ok {
		return "", false
	}
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	return name, true
}

// partType è il tipo della parte senza parametri (text/plain se assente,
// come busboy).
func partType(p *multipart.Part) string {
	ct := p.Header.Get("Content-Type")
	if ct == "" {
		return "text/plain"
	}
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return "text/plain"
	}
	return mt
}
