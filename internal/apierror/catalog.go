package apierror

import "slices"

// Il catalogo (codes.go) contiene ogni codice che il backend Node 1.x emette,
// più i codici nuovi della 2.0. È stato estratto da backend/ con gli stessi
// pattern di backend/tests/helpers/scanErrorCodes.js, estesi ai casi che lo
// scanner Node non vede (ternari, error(status, 'X'), new XError(msg, 'X'),
// push(msg, 'X'), tabelle *_CODE, codice seguito dallo stato HTTP):
// catalog_test.go ripete la scansione finché backend/ esiste e fallisce se
// un codice Node manca qui.
//
// Ogni codice deve avere errors.code.<CODE> in tutte e 5 le lingue del
// frontend, oppure stare in internalOnly (con il motivo) o in
// untranslatedBaseline (ratchet: può solo ridursi).

// v2Only sono i codici introdotti dalla 2.0, assenti nel backend Node.
var v2Only = map[Code]string{
	CodeMethodNotAllowed: "405 JSON per i metodi non ammessi su una rotta /api esistente (la 1.x risponde con HTML)",
}

// internalOnly sono i codici che non hanno (e non devono avere) una
// traduzione: la stessa allowlist di backend/lib/errorCodes.js.
var internalOnly = map[Code]string{
	CodeSentrySmokeTest:        "solo endpoint diagnostico Sentry, mai mostrato agli utenti",
	CodeDestructiveSyncBlocked: "errore di boot del processo, non è una risposta HTTP",
	CodeValidationFailed:       "generico con details[]: httpErrorMessage mostra details/messaggio server (GENERIC_CODES_WITH_DETAILS)",
	CodeInternal:               "errore 500 generico, il frontend usa errors.generic",
	CodeNotImplemented:         "endpoint non supportato, messaggio server esplicativo e senza azione utente",
	CodeParseFailed:            "errore di parsing file import: il messaggio server riporta il dettaglio del file",
	CodeEmptyFile:              "errore di parsing file import: il messaggio server riporta il dettaglio del file",
	CodeMassDeactivation:       "warning della preview import (non errore HTTP), testo parametrico nel payload",
	CodeMassCreation:           "warning della preview import (non errore HTTP), testo parametrico nel payload",
	CodeUnknownCourseCode:      "warning della preview import (non errore HTTP), testo parametrico nel payload",
	CodeDailyHoursExceeded:     "violazione validatore giornaliero, resa lato client con testo parametrico",
	CodeBreakRequired:          "violazione validatore giornaliero, resa lato client con testo parametrico",
	CodeBookingOverlap:         "motivo per-occorrenza nel report ricorrenze legacy, non è un errore di risposta",
	CodeUserInvalid:            "esito interno di services/auth/sendSetupLink, mai esposto come codice utente",
	CodePurposeInvalid:         "esito interno di services/auth/sendSetupLink, mai esposto come codice utente",
	CodeTemplateMissing:        "esito interno di services/auth/sendSetupLink, mai esposto come codice utente",
	CodeBackupUnsafeSymlink:    "diagnostica restore backup (admin), messaggio server esplicativo",
	CodeBackupUnsafeHardlink:   "diagnostica restore backup (admin), messaggio server esplicativo",
	CodeBackupUnsafePath:       "diagnostica restore backup (admin), messaggio server esplicativo",
	CodeBackupBadManifest:      "diagnostica restore backup (admin), messaggio server esplicativo",
}

// untranslatedBaseline sono i codici che arrivano al client ma non hanno
// ancora errors.code.<CODE>: il frontend mostra il messaggio del server.
// Sono emessi dalla 1.x con forme che lo scanner Node non riconosce, quindi
// la baseline Node (vuota) non li elenca. Ratchet: quando un codice viene
// tradotto va tolto da qui (il test lo impone) e la lista non può crescere.
var untranslatedBaseline = []Code{
	CodeCalendarImpactConfirmation,    // services/monteOreCalendarUpdateService.js, 409
	CodeInvalidEnum,                   // lib/sanitize.js (ValidationError)
	CodeInvalidType,                   // lib/sanitize.js (ValidationError)
	CodeLoanQuotaExceededFamily,       // services/loanQuotaValidator.js
	CodeLoanQuotaExceededGlobal,       // services/loanQuotaValidator.js
	CodeLoanQuotaExceededInstrument,   // services/loanQuotaValidator.js
	CodeMethodNotAllowed,              // nuovo nella 2.0: traduzione proposta
	CodeMinIntervalViolated,           // services/bookingValidator.js
	CodeOutOfRange,                    // lib/sanitize.js (ValidationError)
	CodeQuotaExceededBuilding,         // services/bookingValidator.js
	CodeQuotaExceededRoom,             // services/bookingValidator.js
	CodeRecurrenceDateInvalid,         // services/recurrenceExpander.js
	CodeRecurrenceDateRangeInvalid,    // services/recurrenceExpander.js
	CodeRecurrenceDateRangeTooLong,    // services/recurrenceExpander.js
	CodeRecurrenceExcludeInvalid,      // services/recurrenceExpander.js
	CodeRecurrenceFrequencyInvalid,    // services/recurrenceExpander.js
	CodeRecurrenceIntervalInvalid,     // services/recurrenceExpander.js
	CodeRecurrenceTemplateTimeInvalid, // services/recurrenceExpander.js
	CodeRecurrenceWeekdayInvalid,      // services/recurrenceExpander.js
	CodeResetTokenInvalid,             // services/authSecurity.js
	CodeTwoFAExpired,                  // services/authSecurity.js
	CodeTwoFAInvalidCode,              // services/authSecurity.js
	CodeTwoFANotEnabled,               // services/authSecurity.js
	CodeTwoFANotSetup,                 // services/authSecurity.js
	CodeTwoFATooManyAttempts,          // services/authSecurity.js
	CodeUserLogicalConflict,           // services/bookingValidator.js
}

var knownCodes = func() map[Code]struct{} {
	m := make(map[Code]struct{}, len(allCodes))
	for _, c := range allCodes {
		m[c] = struct{}{}
	}
	return m
}()

// Codes restituisce tutti i codici del catalogo in ordine alfabetico.
func Codes() []Code { return slices.Clone(allCodes) }

// Known dice se il codice appartiene al catalogo.
func (c Code) Known() bool {
	_, ok := knownCodes[c]
	return ok
}
