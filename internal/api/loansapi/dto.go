package loansapi

import (
	"context"
	"encoding/json"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/loan"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// instrumentJSON è Instrument della 1.x (toJSON).
type instrumentJSON struct {
	ID               int32           `json:"id"`
	Code             *string         `json:"code"`
	Name             string          `json:"name"`
	Family           string          `json:"family"`
	Brand            *string         `json:"brand"`
	Model            *string         `json:"model"`
	SerialNumber     *string         `json:"serialNumber"`
	Condition        string          `json:"condition"`
	IsLoanable       bool            `json:"isLoanable"`
	AllowedCourseIds json.RawMessage `json:"allowedCourseIds"`
	Notes            *string         `json:"notes"`
	PhotoURL         *string         `json:"photoUrl"`
	CreatedAt        jsonx.Time      `json:"createdAt"`
	UpdatedAt        jsonx.Time      `json:"updatedAt"`
	DeletedAt        *jsonx.Time     `json:"deletedAt"`
}

func newInstrumentJSON(i tenantdb.Instrument) instrumentJSON {
	return instrumentJSON{
		ID: i.ID, Code: i.Code, Name: i.Name, Family: string(i.Family), Brand: i.Brand, Model: i.Model,
		SerialNumber: i.SerialNumber, Condition: string(i.Condition), IsLoanable: i.IsLoanable,
		AllowedCourseIds: configkit.RawJSON(i.AllowedCourseIds), Notes: i.Notes, PhotoURL: i.PhotoUrl,
		CreatedAt: jsonx.NewTime(i.CreatedAt), UpdatedAt: jsonx.NewTime(i.UpdatedAt), DeletedAt: jsonx.TimePtr(i.DeletedAt),
	}
}

// userJSON sono gli attributi pubblici dell'utente di un prestito
// (userPublicAttrs).
type userJSON struct {
	ID        int32   `json:"id"`
	FirstName string  `json:"firstName"`
	LastName  string  `json:"lastName"`
	Email     string  `json:"email"`
	Matricola *string `json:"matricola"`
	Role      string  `json:"role"`
}

// loanJSON è InstrumentLoan della 1.x passato da annotateStatus.
type loanJSON struct {
	ID                int32       `json:"id"`
	InstrumentID      int32       `json:"instrumentId"`
	UserID            int32       `json:"userId"`
	FromDate          jsonx.Date  `json:"fromDate"`
	ToDate            jsonx.Date  `json:"toDate"`
	ReturnedAt        *jsonx.Time `json:"returnedAt"`
	Status            string      `json:"status"`
	Notes             *string     `json:"notes"`
	ApprovedBy        *int32      `json:"approvedBy"`
	ApprovedAt        *jsonx.Time `json:"approvedAt"`
	ReminderSentAt    *jsonx.Time `json:"reminderSentAt"`
	OverdueNotifiedAt *jsonx.Time `json:"overdueNotifiedAt"`
	CreatedAt         jsonx.Time  `json:"createdAt"`
	UpdatedAt         jsonx.Time  `json:"updatedAt"`
	DeletedAt         *jsonx.Time `json:"deletedAt"`
}

func newLoanJSON(l tenantdb.InstrumentLoan, today time.Time) loanJSON {
	return loanJSON{
		ID: l.ID, InstrumentID: l.InstrumentId, UserID: l.UserId,
		FromDate: jsonx.NewDate(l.FromDate), ToDate: jsonx.NewDate(l.ToDate), ReturnedAt: jsonx.TimePtr(l.ReturnedAt),
		Status: loan.DisplayStatus(string(l.Status), l.ToDate, today), Notes: l.Notes,
		ApprovedBy: l.ApprovedBy, ApprovedAt: jsonx.TimePtr(l.ApprovedAt), ReminderSentAt: jsonx.TimePtr(l.ReminderSentAt),
		OverdueNotifiedAt: jsonx.TimePtr(l.OverdueNotifiedAt), CreatedAt: jsonx.NewTime(l.CreatedAt),
		UpdatedAt: jsonx.NewTime(l.UpdatedAt), DeletedAt: jsonx.TimePtr(l.DeletedAt),
	}
}

// loanWithUserJSON è il prestito nello storico di uno strumento.
type loanWithUserJSON struct {
	loanJSON
	User *userJSON `json:"user"`
}

// loanWithInstrumentJSON è il prestito di GET /api/loans/mine.
type loanWithInstrumentJSON struct {
	loanJSON
	Instrument *instrumentJSON `json:"instrument"`
}

// loanFullJSON è il prestito con loanAdminIncludes (strumento, utente,
// approvatore).
type loanFullJSON struct {
	loanJSON
	Instrument *instrumentJSON `json:"instrument"`
	User       *userJSON       `json:"user"`
	Approver   *userJSON       `json:"approver"`
}

// related carica in blocco strumenti e utenti dei prestiti (paranoid: un
// riferimento cancellato vale null, come l'include della 1.x).
type related struct {
	instruments map[int32]instrumentJSON
	users       map[int32]userJSON
}

func loadRelated(ctx context.Context, q *tenantdb.Queries, loans []tenantdb.InstrumentLoan, withInstruments, withUsers bool) (related, error) {
	rel := related{instruments: map[int32]instrumentJSON{}, users: map[int32]userJSON{}}
	var instrIDs, userIDs []int32
	for _, l := range loans {
		instrIDs = append(instrIDs, l.InstrumentId)
		userIDs = append(userIDs, l.UserId)
		if l.ApprovedBy != nil {
			userIDs = append(userIDs, *l.ApprovedBy)
		}
	}
	if withInstruments && len(instrIDs) > 0 {
		rows, err := q.LoansInstrumentsByIDs(ctx, instrIDs)
		if err != nil {
			return rel, err
		}
		for _, i := range rows {
			rel.instruments[i.ID] = newInstrumentJSON(i)
		}
	}
	if withUsers && len(userIDs) > 0 {
		rows, err := q.LoansUsersPublic(ctx, userIDs)
		if err != nil {
			return rel, err
		}
		for _, u := range rows {
			rel.users[u.ID] = userJSON{ID: u.ID, FirstName: u.FirstName, LastName: u.LastName, Email: u.Email,
				Matricola: u.Matricola, Role: string(u.Role)}
		}
	}
	return rel, nil
}

func (rel related) instrument(id int32) *instrumentJSON {
	if i, ok := rel.instruments[id]; ok {
		return &i
	}
	return nil
}

func (rel related) user(id *int32) *userJSON {
	if id == nil {
		return nil
	}
	if u, ok := rel.users[*id]; ok {
		return &u
	}
	return nil
}

// fullLoans compone i prestiti con loanAdminIncludes.
func fullLoans(ctx context.Context, q *tenantdb.Queries, loans []tenantdb.InstrumentLoan, today time.Time) ([]loanFullJSON, error) {
	rel, err := loadRelated(ctx, q, loans, true, true)
	if err != nil {
		return nil, err
	}
	out := make([]loanFullJSON, len(loans))
	for i, l := range loans {
		uid := l.UserId
		out[i] = loanFullJSON{
			loanJSON:   newLoanJSON(l, today),
			Instrument: rel.instrument(l.InstrumentId),
			User:       rel.user(&uid),
			Approver:   rel.user(l.ApprovedBy),
		}
	}
	return out, nil
}
