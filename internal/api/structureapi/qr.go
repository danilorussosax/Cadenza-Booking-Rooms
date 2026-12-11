package structureapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"

	"golang.org/x/sync/errgroup"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage/qrcard"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Cartelli QR di check-in (routes/structure/roomQr.js e
// services/roomQrCard.js): l'URL stampato è <base>/check-in/room/<id>?t=<token>
// con la base di qrBaseURL (FRONTEND_URL della 1.x). Un'aula senza token (o
// con un token più corto di 16 caratteri) ne riceve uno nuovo prima del
// disegno, come ensureRoomQrToken.

// qrWorkers è la concorrenza del disegno nello ZIP (3 nella 1.x).
const qrWorkers = 3

// qrRoom è un'aula con i dati del cartello (ImgRoomForQr e ImgRoomsForQr
// hanno le stesse colonne).
type qrRoom = tenantdb.ImgRoomForQrRow

// roomQr è GET /api/structure/rooms/{id}/qr: il PNG del cartello, inline.
func (im *images) roomQr(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.New(apierror.CodeNotFound, msgRoomNotFound, apierror.WithStatus(http.StatusNotFound))
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	q, err := queries(r)
	if err != nil {
		return err
	}
	room, err := q.ImgRoomForQr(r.Context(), id)
	if err != nil {
		return notFound(err, errNotFound)
	}
	rooms := []qrRoom{room}
	if err := ensureQrTokens(r.Context(), q, rooms); err != nil {
		return err
	}
	logos := newLogoCache(im, r)
	png, err := im.card(r, rooms[0], logos)
	if err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("Content-Disposition", `inline; filename="qr-room-`+roomIDString(id)+`.png"`)
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write(png)
	return nil
}

// downloadAllQr è GET /api/structure/rooms/qr/download-all: uno ZIP con i
// PNG di tutte le aule, in una cartella per sede.
func (im *images) downloadAllQr(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	rows, err := q.ImgRoomsForQr(r.Context())
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return apierror.New(apierror.CodeNotFound, "Nessuna aula configurata", apierror.WithStatus(http.StatusNotFound))
	}
	rooms := make([]qrRoom, len(rows))
	for i, row := range rows {
		rooms[i] = qrRoom(row)
	}
	if err := ensureQrTokens(r.Context(), q, rooms); err != nil {
		return err
	}
	logos := newLogoCache(im, r)
	pngs := make([][]byte, len(rooms))
	g, ctx := errgroup.WithContext(r.Context())
	g.SetLimit(qrWorkers)
	for i := range rooms {
		g.Go(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			var err error
			pngs[i], err = im.card(r, rooms[i], logos)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}

	loc := time.Local
	if t, ok := tenancy.FromContext(r.Context()); ok && t.TimeZone() != nil {
		loc = t.TimeZone()
	}
	nowT := time.Now()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	used := map[string]bool{}
	for i, room := range rooms {
		folder := safeFileName(deref(room.BuildingName), "Sede")
		label := room.Name
		if room.Code != nil && *room.Code != "" {
			label = room.Name + " (" + *room.Code + ")"
		}
		base := safeFileName(label, "aula-"+roomIDString(room.ID))
		name := folder + "/" + base + ".png"
		if used[strings.ToLower(name)] {
			name = folder + "/" + base + " (" + roomIDString(room.ID) + ").png"
		}
		used[strings.ToLower(name)] = true
		f, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: nowT.In(loc)})
		if err != nil {
			return err
		}
		if _, err := f.Write(pngs[i]); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="qr-aule-`+nowT.UTC().Format("2006-01-02")+`.zip"`)
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
	return nil
}

// ensureQrTokens assegna un token alle aule che non ne hanno uno valido e
// aggiorna rooms con i token effettivi.
func ensureQrTokens(ctx context.Context, q *tenantdb.Queries, rooms []qrRoom) error {
	var ids []int32
	var tokens []string
	for _, room := range rooms {
		if room.QrToken == nil || len(*room.QrToken) < 16 {
			ids = append(ids, room.ID)
			tokens = append(tokens, newQrToken())
		}
	}
	if len(ids) == 0 {
		return nil
	}
	got, err := q.ImgSetMissingQrTokens(ctx, tenantdb.ImgSetMissingQrTokensParams{Ids: ids, Tokens: tokens, Now: now()})
	if err != nil {
		return err
	}
	byID := make(map[int32]*string, len(got))
	for _, g := range got {
		byID[g.ID] = g.QrToken
	}
	for i := range rooms {
		if tok, ok := byID[rooms[i].ID]; ok {
			rooms[i].QrToken = tok
		}
	}
	return nil
}

// card disegna il cartello di un'aula.
func (im *images) card(r *http.Request, room qrRoom, logos *logoCache) ([]byte, error) {
	link := im.qrBaseURL(r) + "/check-in/room/" + roomIDString(room.ID) + "?t=" + deref(room.QrToken)
	texts := qrcard.TextsFor(qrcard.Room{
		Name: room.Name, Code: room.Code, Building: room.BuildingName,
		InstituteName: room.InstituteName, InstituteLegalName: room.InstituteLegalName,
	}, im.grace)
	return qrcard.Render(link, texts, logos.get(room.InstituteLogoUrl))
}

// logoCache carica e decodifica ogni logo una sola volta per richiesta (lo
// ZIP ha di norma lo stesso logo su tutti i cartelli); sicura per le
// goroutine di downloadAllQr.
type logoCache struct {
	im *images
	r  *http.Request
	mu sync.Mutex
	m  map[string]*logoEntry
}

type logoEntry struct {
	done chan struct{}
	img  image.Image
}

func newLogoCache(im *images, r *http.Request) *logoCache {
	return &logoCache{im: im, r: r, m: map[string]*logoEntry{}}
}

// get restituisce il logo decodificato (nil se manca o non si carica: la
// 1.x stampa il cartello senza logo e scrive un avviso nel log).
func (c *logoCache) get(logoURL *string) image.Image {
	if logoURL == nil || *logoURL == "" {
		return nil
	}
	key := *logoURL
	c.mu.Lock()
	e, ok := c.m[key]
	if !ok {
		e = &logoEntry{done: make(chan struct{})}
		c.m[key] = e
	}
	c.mu.Unlock()
	if ok {
		<-e.done
		return e.img
	}
	defer close(e.done)
	img, err := c.im.loadLogo(c.r, key)
	if err != nil {
		c.im.log.WarnContext(c.r.Context(), "Logo non disponibile per il cartello QR", "err", err)
		return nil
	}
	e.img = img
	return img
}

// dataLogoRe è la data URL ammessa dalla 1.x (loadInstituteLogo).
var dataLogoRe = regexp.MustCompile(`^data:image/(?:png|jpeg|webp|svg\+xml);base64,([A-Za-z0-9+/=\s]+)$`)

// maxDataLogo è il limite della parte base64 di una data URL (4 MB).
const maxDataLogo = 4 << 20

// errNoLogo: logo non gestito (URL esterno o non valido): nessun logo, come
// la 1.x che non fa fetch remoti.
var errNoLogo = errors.New("logo non gestito")

// loadLogo è loadInstituteLogo della 1.x: data URL, oppure un file
// dell'archivio dell'istituto (anche come URL assoluto sulla stessa origine
// del QR). Nessun fetch remoto.
func (im *images) loadLogo(r *http.Request, logoURL string) (image.Image, error) {
	if m := dataLogoRe.FindStringSubmatch(logoURL); m != nil {
		if len(m[1]) > maxDataLogo {
			return nil, errNoLogo
		}
		raw, err := base64.StdEncoding.DecodeString(strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, m[1]))
		if err != nil {
			return nil, err
		}
		return qrcard.DecodeLogo(raw)
	}
	stored := logoURL
	if strings.HasPrefix(logoURL, "http://") || strings.HasPrefix(logoURL, "https://") {
		u, err := url.Parse(logoURL)
		if err != nil {
			return nil, err
		}
		base, err := url.Parse(im.qrBaseURL(r))
		if err != nil || u.Scheme != base.Scheme || u.Host != base.Host {
			return nil, errNoLogo
		}
		stored = u.Path
	}
	if _, ok := storage.NameFromURL(stored); !ok {
		return nil, errNoLogo
	}
	obj, err := im.files.Open(r.Context(), stored)
	if err != nil {
		return nil, err
	}
	defer obj.Body.Close()
	data, err := io.ReadAll(io.LimitReader(obj.Body, 20<<20))
	if err != nil {
		return nil, err
	}
	return qrcard.DecodeLogo(data)
}

// safeFileName è safeFileName di roomQr.js: niente separatori di percorso
// né caratteri di controllo, spazi compattati, niente punti iniziali, al
// massimo 80 unità UTF-16 (String.slice di JavaScript); vuoto → fallback.
func safeFileName(value, fallback string) string {
	var b strings.Builder
	for _, r := range value {
		if r < 0x20 || strings.ContainsRune(`<>:"/\|?*`, r) {
			r = ' '
		}
		b.WriteRune(r)
	}
	s := strings.Join(strings.FieldsFunc(b.String(), unicode.IsSpace), " ")
	s = strings.TrimLeft(s, ".")
	units := 0
	for i, r := range s {
		units += len(utf16.Encode([]rune{r}))
		if units > 80 {
			s = s[:i]
			break
		}
	}
	if s == "" {
		return fallback
	}
	return s
}
