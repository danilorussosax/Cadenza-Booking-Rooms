package structureapi

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Corsi e livelli: routes/courses.js e routes/courseLevels.js della 1.x.

// errLevelsNotArray: il setter di Course.levels su una stringa JSON che non
// è un array (TypeError nella 1.x: 500).
var errLevelsNotArray = errors.New("structureapi: levels non è un array")

// courseLevelsValue è il setter di Course.levels: array → stringhe non vuote
// (trim), stringa → JSON.parse (non valido → []), altro → []. Il risultato è
// JSON.stringify dell'array ripulito.
func courseLevelsValue(raw json.RawMessage) (string, error) {
	items, isArray := arrayOf(raw)
	if s, ok := stringOf(raw); ok {
		inner := json.RawMessage(s)
		if !json.Valid(inner) {
			items, isArray = nil, true
		} else if items, isArray = arrayOf(inner); !isArray {
			return "", errLevelsNotArray
		}
	}
	cleaned := []string{}
	if isArray {
		for _, it := range items {
			if s, ok := stringOf(it); ok {
				if t := jsTrim(s); t != "" {
					cleaned = append(cleaned, t)
				}
			}
		}
	}
	var buf strings.Builder
	buf.WriteByte('[')
	for i, s := range cleaned {
		if i > 0 {
			buf.WriteByte(',')
		}
		b, _ := jsonStringify(rawString(s))
		buf.Write(b)
	}
	buf.WriteByte(']')
	return buf.String(), nil
}

// courseFields sono gli attributi assegnabili del modello Course, nel suo
// ordine (quello degli errori di validazione).
var courseFields = []string{"code", "name", "department", "levels", "description", "isActive"}

// applyCourse scrive su row i campi del corpo come Course.set di Sequelize.
func applyCourse(b body, row *tenantdb.Course) error {
	var mv modelValidation
	var dbErr error
	for _, f := range courseFields {
		raw, ok := b[f]
		if !ok {
			continue
		}
		switch f {
		case "code", "name":
			v, notString := seqText(raw)
			dst := &row.Code
			if f == "name" {
				dst = &row.Name
			}
			switch {
			case notString:
				mv.notString(f)
			case v == nil:
				mv.notNull("Course", f)
			default:
				*dst = *v
			}
		case "department", "description":
			v, notString := seqText(raw)
			if notString {
				mv.notString(f)
				continue
			}
			if f == "department" {
				row.Department = v
			} else {
				row.Description = v
			}
		case "levels":
			s, err := courseLevelsValue(raw)
			if err != nil {
				dbErr = err
				continue
			}
			row.Levels = &s
		case "isActive":
			v, err := seqBool(raw)
			if err != nil {
				dbErr = err
				continue
			}
			row.IsActive = v
		}
	}
	if dbErr != nil && errors.Is(dbErr, errLevelsNotArray) {
		return dbErr // TypeError del setter, prima della validazione
	}
	if err := mv.err(); err != nil {
		return err
	}
	return dbErr
}

// createCourse è POST /api/courses. Ogni errore che non sia il codice
// duplicato è il 500 'Errore creazione corso' della 1.x.
func (wr *writer) createCourse(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	v := validation{b: b}
	v.notEmptyTrim("code")
	v.notEmptyTrim("name")
	v.optionalIsArray("levels")
	if err := v.err(); err != nil {
		return err
	}
	row := tenantdb.Course{Levels: ptr(`["triennio","biennio"]`), IsActive: ptr(true)}
	var created tenantdb.Course
	err = applyCourse(b, &row)
	if err == nil {
		err = inTx(r.Context(), func(q *tenantdb.Queries) error {
			var err error
			created, err = q.InsertCourse(r.Context(), tenantdb.InsertCourseParams{
				Code: row.Code, Name: row.Name, Department: row.Department, Levels: row.Levels,
				Description: row.Description, IsActive: row.IsActive, Now: now(),
			})
			return err
		})
	}
	if isUniqueViolation(err) {
		return apierror.HTTP(http.StatusConflict, "Codice corso già esistente", apierror.WithCause(err))
	}
	if err != nil {
		return apierror.HTTP(http.StatusInternalServerError, "Errore creazione corso", apierror.WithCause(err))
	}
	return writeStatusJSON(w, http.StatusCreated, map[string]any{"course": newCourse(created)})
}

// updateCourse è PUT /api/courses/{id}: course.update(req.body), cioè i soli
// attributi del modello (id e istanti non si cambiano).
func (wr *writer) updateCourse(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.HTTP(http.StatusNotFound, msgCourseNotFound)
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	var saved tenantdb.Course
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		old, err := q.LockCourse(r.Context(), id)
		if err != nil {
			return notFound(err, errNotFound)
		}
		row := old
		if err := applyCourse(b, &row); err != nil {
			return err
		}
		if equalRows(old, row) {
			saved = old
			return nil
		}
		saved, err = q.UpdateCourse(r.Context(), tenantdb.UpdateCourseParams{
			ID: id, Code: row.Code, Name: row.Name, Department: row.Department, Levels: row.Levels,
			Description: row.Description, IsActive: row.IsActive, Now: now(),
		})
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"course": newCourse(saved)})
}

// deleteCourse è DELETE /api/courses/{id}: in transazione svincola gli
// utenti (courseId = NULL) e cancella il corso (soft delete).
func (wr *writer) deleteCourse(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.HTTP(http.StatusNotFound, msgCourseNotFound)
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	var detached int64
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		if _, err := q.LockCourse(r.Context(), id); err != nil {
			return notFound(err, errNotFound)
		}
		t := now()
		if detached, err = q.DetachUsersFromCourses(r.Context(), tenantdb.DetachUsersFromCoursesParams{Now: t, CourseIds: []int32{id}}); err != nil {
			return err
		}
		return q.SoftDeleteCourse(r.Context(), tenantdb.SoftDeleteCourseParams{Now: t, ID: id})
	})
	if apierror.HasCode(err, apierror.CodeFKViolation) {
		return apierror.HTTP(http.StatusConflict, "Impossibile eliminare il corso: vincoli di integrità.", apierror.WithCause(err))
	}
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"message": "Corso eliminato", "detachedUsers": detached})
}

// bulkDeleteCourses è POST /api/courses/bulk-delete.
func (wr *writer) bulkDeleteCourses(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	ids, err := bulkIDs(b)
	if err != nil {
		return err
	}
	var deleted, detached int64
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		t := now()
		var err error
		if detached, err = q.DetachUsersFromCourses(r.Context(), tenantdb.DetachUsersFromCoursesParams{Now: t, CourseIds: ids}); err != nil {
			return err
		}
		deleted, err = q.SoftDeleteCourses(r.Context(), tenantdb.SoftDeleteCoursesParams{Now: t, Ids: ids})
		return err
	})
	if apierror.HasCode(err, apierror.CodeFKViolation) {
		return apierror.HTTP(http.StatusConflict, "Impossibile eliminare alcuni corsi: vincoli di integrità.", apierror.WithCause(err))
	}
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"deleted": deleted, "detachedUsers": detached})
}

// ---------------------------------------------------------------------------
// Livelli (CourseLevel, non paranoid)
// ---------------------------------------------------------------------------

// levelSortOrder è Number.isFinite(x) ? x : fallback. Un numero non intero o
// fuori da INTEGER è un errore del database nella 1.x.
func levelSortOrder(raw json.RawMessage, fallback *int32) (*int32, error) {
	f, ok := numberOf(raw)
	if !ok || math.IsInf(f, 0) {
		return fallback, nil
	}
	if f != math.Trunc(f) {
		return nil, errors.New("structureapi: sortOrder non intero")
	}
	n, err := int32Of("sortOrder", f)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// createCourseLevel è POST /api/course-levels.
func (wr *writer) createCourseLevel(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	v := validation{b: b}
	v.notEmptyTrim("code")
	v.notEmptyTrim("name")
	if err := v.err(); err != nil {
		return err
	}
	var created tenantdb.CourseLevel
	sortOrder, err := levelSortOrder(b["sortOrder"], ptr(int32(0)))
	if err == nil {
		err = inTx(r.Context(), func(q *tenantdb.Queries) error {
			var err error
			created, err = q.InsertCourseLevel(r.Context(), tenantdb.InsertCourseLevelParams{
				Code:      strings.ToLower(jsTrim(jsToString(b["code"]))),
				Name:      jsTrim(jsToString(b["name"])),
				SortOrder: sortOrder, Now: now(),
			})
			return err
		})
	}
	if isUniqueViolation(err) {
		return apierror.HTTP(http.StatusConflict, "Codice livello già esistente", apierror.WithCause(err))
	}
	if err != nil {
		return apierror.HTTP(http.StatusInternalServerError, "Errore creazione livello", apierror.WithCause(err))
	}
	return writeStatusJSON(w, http.StatusCreated, map[string]any{"level": newCourseLevel(created)})
}

// updateCourseLevel è PUT /api/course-levels/{id}: code e name solo se
// "veri", sortOrder solo se numero finito.
func (wr *writer) updateCourseLevel(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.HTTP(http.StatusNotFound, msgLevelNotFound)
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	var saved tenantdb.CourseLevel
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		old, err := q.LockCourseLevel(r.Context(), id)
		if err != nil {
			return notFound(err, errNotFound)
		}
		row := old
		if jsTruthy(b["code"]) {
			row.Code = strings.ToLower(jsTrim(jsToString(b["code"])))
		}
		if jsTruthy(b["name"]) {
			row.Name = jsTrim(jsToString(b["name"]))
		}
		if row.SortOrder, err = levelSortOrder(b["sortOrder"], old.SortOrder); err != nil {
			return err
		}
		if equalRows(old, row) {
			saved = old
			return nil
		}
		saved, err = q.UpdateCourseLevel(r.Context(), tenantdb.UpdateCourseLevelParams{
			ID: id, Code: row.Code, Name: row.Name, SortOrder: row.SortOrder, Now: now(),
		})
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"level": newCourseLevel(saved)})
}

// deleteCourseLevel è DELETE /api/course-levels/{id} (DELETE vero).
func (wr *writer) deleteCourseLevel(w http.ResponseWriter, r *http.Request) error {
	errNotFound := apierror.HTTP(http.StatusNotFound, msgLevelNotFound)
	id, err := pathID(r, errNotFound)
	if err != nil {
		return err
	}
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		if _, err := q.LockCourseLevel(r.Context(), id); err != nil {
			return notFound(err, errNotFound)
		}
		return q.DeleteCourseLevel(r.Context(), id)
	})
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"message": "Livello eliminato"})
}

// bulkDeleteCourseLevels è POST /api/course-levels/bulk-delete.
func (wr *writer) bulkDeleteCourseLevels(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	ids, err := bulkIDs(b)
	if err != nil {
		return err
	}
	var deleted int64
	err = inTx(r.Context(), func(q *tenantdb.Queries) error {
		var err error
		deleted, err = q.DeleteCourseLevels(r.Context(), ids)
		return err
	})
	if err != nil {
		return remapFK(err)
	}
	return writeJSON(w, map[string]any{"deleted": deleted})
}
