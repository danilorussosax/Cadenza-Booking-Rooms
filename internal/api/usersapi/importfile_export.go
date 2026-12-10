package usersapi

import "errors"

// Il parser dei file di import (csvImporter.parse della 1.x) serve anche
// all'import anagrafico di Isidata ed ESSE3 (internal/importer), che nella
// 1.x usa lo stesso modulo: lo si espone qui invece di duplicarlo.

// ImportWarning è un avviso del parser: { row?, msg }.
type ImportWarning = importWarning

// ImportFileError è un file rifiutato dal parser, con il codice della 1.x
// (FILE_TOO_LARGE, PARSE_FAILED).
type ImportFileError struct {
	Code, Msg string
}

func (e *ImportFileError) Error() string { return e.Msg }

// ParsedImportFile è il risultato di ParseImportFile. Headers ha le
// intestazioni nell'ordine delle colonne (ripetute comprese); Rows le righe
// come { intestazione: valore } (con intestazioni ripetute vince l'ultima
// colonna, come in JavaScript).
type ParsedImportFile struct {
	Headers  []string
	Rows     []map[string]string
	Warnings []ImportWarning
}

// ParseImportFile è parse(buffer, filename, mimeType) di
// services/integrations/isidata/csvImporter.js.
func ParseImportFile(data []byte, filename, mimeType string) (ParsedImportFile, error) {
	p, err := parseImportFile(data, filename, mimeType)
	var ie *importError
	if errors.As(err, &ie) {
		return ParsedImportFile{}, &ImportFileError{Code: ie.code, Msg: ie.msg}
	}
	if err != nil {
		return ParsedImportFile{}, err
	}
	return ParsedImportFile{Headers: p.headers, Rows: p.rows, Warnings: p.warnings}, nil
}
