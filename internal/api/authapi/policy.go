package authapi

// Regole della 1.x esposte a chi crea utenti fuori dalle rotte HTTP (comando
// «cadenza setup» del primo amministratore): stesse funzioni usate dalla
// registrazione, così un account creato a riga di comando può sempre
// accedere dal login.

// PasswordPolicy è il testo della regola delle password (PASSWORD_REGEX).
const PasswordPolicy = msgPasswordPolicy

// ValidPassword dice se la password rispetta la regola della 1.x: almeno 10
// caratteri (unità UTF-16), una maiuscola e una cifra, niente a capo.
func ValidPassword(s string) bool { return passwordPattern(s) }

// NormalizeEmail valida l'indirizzo (isEmail) e lo normalizza come la
// registrazione e il login (normalizeEmail di validator.js). ok=false se non
// è un indirizzo valido.
func NormalizeEmail(s string) (string, bool) {
	if !isEmail(s) {
		return "", false
	}
	return normalizeEmail(s)
}
