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
	CodeMethodNotAllowed:  "405 JSON per i metodi non ammessi su una rotta /api esistente (la 1.x risponde con HTML)",
	CodeBackupUnsafeSQL:   "400 del dump con meta-comandi psql (upload e ripristino); la 1.x lo introduce con lib/psqlScriptGuard (fix/backup-dicembre, 7d49915): da togliere da qui quando arriva nel backend di questo ramo",
	CodeModuleNotEntitled: "403 di PUT /api/structure/module-settings: l'admin prova ad attivare un modulo che l'istituto non ha acquistato (entitlement del registro)",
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
// Ratchet: quando un codice viene tradotto va tolto da qui (il test lo impone)
// e la lista non può crescere. I 25 codici della 1.x che erano qui sono stati
// tradotti su main il 2026-12-10 (afccb2b), insieme allo scanner Node esteso.
var untranslatedBaseline = []Code{
	CodeMethodNotAllowed, // nuovo nella 2.0: traduzione da aggiungere al frontend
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
