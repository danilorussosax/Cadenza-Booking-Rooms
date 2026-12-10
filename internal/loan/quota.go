package loan

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// QuotaRequest è la richiesta da confrontare con le quote del ruolo.
type QuotaRequest struct {
	UserID       int32
	Role         string
	InstrumentID int32
	Family       string
	From, To     time.Time // date (mezzanotte UTC)
	Today        time.Time // oggi nel fuso dell'istituto
}

// QuotaIssue è una quota superata.
type QuotaIssue struct {
	Message string `json:"message"`
	Code    string `json:"code"`
}

var scopeCodes = map[string]apierror.Code{
	"global":     apierror.CodeLoanQuotaExceededGlobal,
	"family":     apierror.CodeLoanQuotaExceededFamily,
	"instrument": apierror.CodeLoanQuotaExceededInstrument,
}

// QuotaError è l'errore della 1.x per le quote superate: codice e messaggio
// della prima, tutte in details, stato 409.
func QuotaError(issues []QuotaIssue) error {
	first := issues[0]
	return apierror.New(apierror.Code(first.Code), first.Message,
		apierror.WithStatus(http.StatusConflict), apierror.WithDetails(issues))
}

// DaysBetween è il conteggio inclusivo della 1.x (minimo 1 giorno).
func DaysBetween(from, to time.Time) int {
	return max(1, int(DateOf(to).Sub(DateOf(from)).Hours()/24)+1)
}

// CheckQuotas è checkLoanQuotas della 1.x (gli admin non arrivano qui): le
// quote attive del ruolo, nell'ordine fisico delle righe, che si applicano
// allo strumento; per ciascuna il tetto dei prestiti contemporanei
// (requested, active, overdue) e quello dei giorni negli ultimi 365.
func CheckQuotas(ctx context.Context, q *tenantdb.Queries, r QuotaRequest) ([]QuotaIssue, error) {
	quotas, err := q.LoansQuotasForRole(ctx, r.Role)
	if err != nil || len(quotas) == 0 {
		return nil, err
	}
	requested := DaysBetween(r.From, r.To)
	yearAgo := r.Today.AddDate(0, 0, -365)
	var issues []QuotaIssue
	for _, quota := range quotas {
		kind, value := string(quota.ScopeKind), quota.ScopeValue
		var ids []int32 // nil = tutti gli strumenti
		switch kind {
		case "global":
		case "family":
			if value != r.Family {
				continue
			}
			if ids, err = q.LoansFamilyInstrumentIDs(ctx, value); err != nil {
				return nil, err
			}
			if len(ids) == 0 {
				continue
			}
			ids = append([]int32{}, ids...)
		case "instrument":
			n, ok := jsNumberInt(value)
			if !ok || n != int64(r.InstrumentID) {
				continue
			}
			ids = []int32{r.InstrumentID}
		default:
			continue
		}
		code := string(scopeCodes[kind])
		label := scopeLabel(kind, value)
		if quota.MaxConcurrent > 0 {
			n, err := q.LoansCountOccupying(ctx, tenantdb.LoansCountOccupyingParams{UserID: r.UserID, Ids: ids})
			if err != nil {
				return nil, err
			}
			if n+1 > int64(quota.MaxConcurrent) {
				issues = append(issues, QuotaIssue{Code: code, Message: fmt.Sprintf(
					"Limite contemporaneo superato (%s): max %d, già attivi %d", label, quota.MaxConcurrent, n)})
			}
		}
		if quota.MaxDaysPerYear > 0 {
			rows, err := q.LoansRecentPeriods(ctx, tenantdb.LoansRecentPeriodsParams{UserID: r.UserID, Ids: ids, YearAgo: yearAgo})
			if err != nil {
				return nil, err
			}
			used := 0
			for _, p := range rows {
				from := DateOf(p.FromDate)
				if from.Before(yearAgo) {
					from = yearAgo
				}
				used += DaysBetween(from, p.ToDate)
			}
			if used+requested > int(quota.MaxDaysPerYear) {
				issues = append(issues, QuotaIssue{Code: code, Message: fmt.Sprintf(
					"Limite annuo superato (%s): max %d gg, usati %d negli ultimi 365 gg, richiesti %d",
					label, quota.MaxDaysPerYear, used, requested)})
			}
		}
	}
	return issues, nil
}

func scopeLabel(kind, value string) string {
	switch kind {
	case "global":
		return "tutti gli strumenti"
	case "family":
		return "famiglia " + value
	}
	return "strumento #" + value
}

// jsNumberInt è Number(s) per gli scopeValue delle quote "instrument" (di
// norma cifre, validate dalla rotta): ok=false se non è un intero.
func jsNumberInt(s string) (int64, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}
