package monteore

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Import del piano da Excel (importPlanAsSubmitted di
// monteOreWorkflowService.js della 1.x), usato da POST
// /api/admin/monte-ore/import (internal/api/importapi). Sta in questo
// pacchetto perché riusa il cuore del piano (rigenerazione della griglia,
// totali, soglia, validazione e campi di invio), che non è esportato.

// ImportSchedule è una fascia del pattern letta dal foglio "Orario".
type ImportSchedule struct {
	DayOfWeek   int
	StartTime   string
	EndTime     string
	BookingType string  // "" = lezione
	Notes       *string // "Aula consigliata: …"
}

// ImportInput sono i dati dell'import già validati dalla rotta.
type ImportInput struct {
	TeacherID         int32
	TeacherEmail      string // per il messaggio di IMPORT_USER_NOT_TEACHER
	TeacherRole       string // solo "docente" è ammesso
	AcademicYear      string
	ActorID           int32
	Schedules         []ImportSchedule
	Purpose           *string // materia (null se assente)
	CoordinatorNotes  *string // note (null se assenti)
	SourceRef         string  // nome del file caricato
	TotalHoursPattern float64 // somma delle fasce, in ore
	Overwrite         bool    // sostituisce una proposta esistente
	Force             bool    // anche oltre draft/submitted/rejected
}

// ImportResult è la proposta riletta con i suoi pattern.
type ImportResult struct {
	Proposal  ProposalJSON
	Schedules []ScheduleJSON
}

// JSToFixed è Number.prototype.toFixed: serve alla rotta per il riepilogo
// delle ore (Number(totalHoursPattern.toFixed(2))).
func JSToFixed(x float64, digits int) string { return jsToFixed(x, digits) }

// ImportPlanAsSubmitted è importPlanAsSubmitted: crea o sostituisce la
// proposta del docente per l'anno, già inviata e marcata come importata,
// con i pattern del file (senza aula), la griglia rigenerata con tutte le
// date libere selezionate e i campi di invio. Il piano è validato per
// intero solo per i contratti exact e maximum: un import sotto soglia
// "minimum" resta ammesso. Valgono sempre (correzione 864acaa della 1.x):
// solo docenti, 2–4 giorni settimanali (salvo esenzione del contratto)
// controllati prima di scrivere, nessuna sostituzione di un piano generato.
func (s *Service) ImportPlanAsSubmitted(ctx context.Context, db DB, in ImportInput) (ImportResult, error) {
	if in.TeacherRole != "docente" {
		return ImportResult{}, failCode(fmt.Sprintf(
			"L'email %s del foglio Anagrafica appartiene a un utente con ruolo «%s»: il Monte Ore si importa solo per i docenti",
			in.TeacherEmail, in.TeacherRole), CodeImportUserNotTeacher)
	}
	defaults, err := DefaultSettingsFor(in.AcademicYear)
	if err != nil {
		return ImportResult{}, err
	}
	validFrom, _ := parseDay(defaults.LessonsStartDate)
	validTo, _ := parseDay(defaults.LessonsEndDate)
	// Number(totalHoursPattern.toFixed(2)).
	requested, _ := strconv.ParseFloat(jsToFixed(in.TotalHoursPattern, 2), 64)

	var out ImportResult
	err = s.transact(ctx, db, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		rule, err := resolveThreshold(ctx, q, int64(in.TeacherID), in.AcademicYear)
		if err != nil {
			return err
		}
		// Stessa regola dell'invio, prima di scrivere: per i contratti
		// "minimum" la validazione completa è saltata e il conteggio finiva
		// nel vincolo del modello.
		days := map[int]bool{}
		for _, sc := range in.Schedules {
			days[sc.DayOfWeek] = true
		}
		if n := len(days); !rule.BypassDayConstraint && (n < 2 || n > 4) {
			word := "giorni"
			if n == 1 {
				word = "giorno"
			}
			return failCode(fmt.Sprintf("Il file prevede lezioni in %d %s della settimana: il piano richiede da 2 a 4 giorni settimanali", n, word),
				CodeWorkingDaysOutOfRange)
		}
		now := s.now()
		existing, err := optional(q.MoProposalByUserYear(ctx, tenantdb.MoProposalByUserYearParams{
			UserID: in.TeacherID, AcademicYear: in.AcademicYear,
		}))
		if err != nil {
			return err
		}
		var p tenantdb.MonteOreProposal
		if existing == nil {
			p, err = q.ImpMoInsertProposal(ctx, tenantdb.ImpMoInsertProposalParams{
				UserID: in.TeacherID, AcademicYear: in.AcademicYear, ValidFrom: validFrom, ValidTo: validTo,
				TotalHoursRequested: requested, Now: &now, ImportedByID: &in.ActorID,
				ImportSourceRef: &in.SourceRef, CoordinatorNotes: in.CoordinatorNotes,
			})
			if err != nil {
				return err
			}
		} else {
			p = *existing
			if !in.Overwrite {
				return newError(409, "ALREADY_EXISTS", "Proposta già esistente per questo docente e AA")
			}
			if p.Status == tenantdb.EnumMonteOreProposalsStatusGenerated {
				// Nemmeno con force: lo sblocco passa da «Annulla generazione».
				// 400 e non 409: il 409 propone «Forza import».
				return failCode("Il piano ha già le prenotazioni create: l’import non lo sostituisce, nemmeno con «Forza sovrascrittura». Usa prima «Annulla generazione» sul piano, poi ripeti l’import",
					CodeImportPlanGenerated)
			}
			if !IsImportReplaceable(string(p.Status)) && !in.Force {
				return newError(409, "INVALID_STATE_FOR_OVERWRITE",
					fmt.Sprintf("Proposta in stato '%s': passa force=true per sovrascrivere", p.Status))
			}
			if err := q.ImpMoDeleteSchedules(ctx, p.ID); err != nil {
				return err
			}
			if err := q.ImpMoReimportProposal(ctx, tenantdb.ImpMoReimportProposalParams{
				Now: &now, ImportedByID: &in.ActorID, ImportSourceRef: &in.SourceRef,
				CoordinatorNotes: in.CoordinatorNotes, TotalHoursRequested: requested, ID: p.ID,
			}); err != nil {
				return err
			}
		}
		// roomId null: l'admin assegnerà l'aula prima di approvare.
		for _, sc := range in.Schedules {
			bt := sc.BookingType
			if bt == "" {
				bt = "lezione"
			}
			if _, err := q.MoInsertSchedule(ctx, tenantdb.MoInsertScheduleParams{
				ProposalID: p.ID, DayOfWeek: int32(sc.DayOfWeek), StartTime: sc.StartTime, EndTime: sc.EndTime,
				BookingType: tenantdb.EnumMonteOreSchedulesBookingType(bt), Purpose: in.Purpose, Notes: sc.Notes,
				ExcludeDates: []byte("[]"), Now: now,
			}); err != nil {
				return err
			}
		}
		if _, err := s.regenerateSlots(ctx, q, p.ID, true); err != nil {
			return err
		}
		if err := q.ImpMoActivateUnlockedSlots(ctx, tenantdb.ImpMoActivateUnlockedSlotsParams{Now: s.now(), ProposalID: p.ID}); err != nil {
			return err
		}
		if _, err := s.recomputeTotals(ctx, q, p.ID); err != nil {
			return err
		}
		plan, err := s.loadPlan(ctx, q, int64(p.ID), false)
		if err != nil {
			return err
		}
		total := 0
		if rule.Mode == ModeExact || rule.Mode == ModeMaximum {
			rule, total, err = validatePlan(plan, plan.ResolveSlots(plan.Slots), planCheck{noSnapshot: true},
				func() (Rule, error) { return rule, nil })
			if err != nil {
				return err
			}
		} else if total, err = ActiveMinutes(plan.ResolveSlots(plan.Slots)); err != nil {
			return err
		}
		submissionFields(&plan.Proposal, plan, rule, total)
		// Validatore del modello: workingDaysCount fra 2 e 5 (null ammesso).
		if wd := plan.Proposal.WorkingDaysCount; wd != nil && (*wd < 2 || *wd > 5) {
			bound := "min"
			if *wd > 5 {
				bound = "max"
			}
			return validationError(FieldError{Field: "workingDaysCount",
				Message: "Validation " + bound + " on workingDaysCount failed"})
		}
		saved, err := q.ImpMoSaveSubmission(ctx, tenantdb.ImpMoSaveSubmissionParams{
			WorkingDaysCount: plan.Proposal.WorkingDaysCount, TotalHoursRequested: plan.Proposal.TotalHoursRequested,
			TotalHoursPlanned: plan.Proposal.TotalHoursPlanned, MinRequiredHoursSnapshot: plan.Proposal.MinRequiredHoursSnapshot,
			ContractSnapshot: plan.Proposal.ContractSnapshot, Now: s.now(), ID: p.ID,
		})
		if err != nil {
			return err
		}
		rows, err := q.ImpMoSchedulesByID(ctx, p.ID)
		if err != nil {
			return err
		}
		out = ImportResult{Proposal: NewProposalJSON(saved), Schedules: make([]ScheduleJSON, len(rows))}
		for i, r := range rows {
			out.Schedules[i] = NewScheduleJSON(r)
		}
		return nil
	})
	return out, err
}
