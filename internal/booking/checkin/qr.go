package checkin

import "crypto/subtle"

// QRError è l'esito della prova di presenza (qrProofError della 1.x).
type QRError string

// Esiti della prova di presenza.
const (
	// QROK: prova valida (o non richiesta per l'admin approvato).
	QROK QRError = ""
	// QRRequired: token assente per chi non è admin approvato
	// (403 CHECKIN_QR_REQUIRED).
	QRRequired QRError = "CHECKIN_QR_REQUIRED"
	// QRInvalid: token diverso da quello corrente dell'aula, o aula senza
	// token (400 CHECKIN_INVALID_QR_TOKEN).
	QRInvalid QRError = "CHECKIN_INVALID_QR_TOKEN"
)

// QRProofError è qrProofError di lib/checkInPolicy.js: token è il qrToken
// del body già ridotto con trim (vuoto se assente o non stringa), roomToken
// il token corrente dell'aula (nil se l'aula manca o non ne ha uno). Senza
// token passa solo l'admin approvato (allowWithoutQr); un token fornito deve
// coincidere per tutti, con confronto a tempo costante.
func QRProofError(roomToken *string, token string, allowWithoutQr bool) QRError {
	if token == "" {
		if allowWithoutQr {
			return QROK
		}
		return QRRequired
	}
	if roomToken == nil || *roomToken == "" ||
		subtle.ConstantTimeCompare([]byte(*roomToken), []byte(token)) != 1 {
		return QRInvalid
	}
	return QROK
}
