package backup

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// Controllo di un dump SQL prima di passarlo a psql (ripristino, dry-run e
// upload), come lib/psqlScriptGuard.js della 1.x.
//
// psql esegue i propri meta-comandi (frammenti che iniziano con "\")
// ovunque nel testo SQL fuori da stringhe, identificatori, dollar-quote e
// commenti, anche a metà riga ("SELECT 1 \! id"), e alcuni agiscono
// sull'host. Un dump di pg_dump non ne contiene, salvo \restrict e
// \unrestrict (pg_dump 17.6+) e il terminatore "\." dei blocchi COPY.
//
// Lo scanner è un lexer prudente che segue gli stati di psql:
//   - le righe dei blocchi COPY … FROM stdin fino a "\." sono dati e non si
//     guardano;
//   - nel testo SQL qualunque "\" fuori da identificatori tra virgolette
//     doppie, dollar-quote e commenti (annidati) fa rifiutare il dump, anche
//     dentro le stringhe '…' (lì il significato di "\" dipende da
//     standard_conforming_strings e dal prefisso E: nessun disallineamento
//     con psql è ammesso);
//   - i costrutti in cui psql e questo lexer potrebbero dividere il testo in
//     modo diverso (dollar-quote attaccato a un identificatore, variabili
//     psql :nome, byte NUL) fanno rifiutare il dump invece di essere
//     indovinati;
//   - un blocco COPY si riconosce solo su una riga con un'unica istruzione
//     "COPY … FROM stdin;", iniziata a inizio istruzione: una riga così
//     dentro una stringa su più righe non apre un blocco di dati;
//   - COPY, \restrict, stringhe e commenti non chiusi a fine file, chiavi di
//     \unrestrict diverse e contenuto dopo \unrestrict fanno rifiutare il
//     dump.
//
// Nel dubbio rifiuta: il ripristino di un dump di pg_dump non ne risente.
// Il byte è l'unità (come latin1 nella 1.x): i caratteri multibyte UTF-8
// cadono nell'intervallo 0x80–0xff, che psql tratta come lettere.

var (
	createTableRE = regexp.MustCompile(`(?i)^CREATE (?:UNLOGGED )?TABLE\s+(?:public\.)?"?([A-Za-z0-9_]+)"?\s*\(`)
	insertRE      = regexp.MustCompile(`(?i)^INSERT INTO\s`)
	restrictRE    = regexp.MustCompile(`^\\(restrict|unrestrict) ([A-Za-z0-9]+)$`)
	copyRE        = regexp.MustCompile(`^COPY\s.*\sFROM\s+stdin;$`)
)

// maxSQLLine è la riga SQL più lunga accettata (le righe di dati dei COPY
// non hanno limite): oltre, il dump è rifiutato invece di tenerlo in memoria.
const maxSQLLine = 64 << 20

type lexState int

const (
	stNormal lexState = iota
	stSQuote
	stDQuote
	stDollar
	stBlock
)

// sqlGuard è lo scanner incrementale: line per ogni riga (senza "\n"),
// finish alla fine.
type sqlGuard struct {
	info         SQLInfo
	lineNo       int
	inCopy       bool
	state        lexState
	dollarTag    []byte
	blockDepth   int
	stmtEmpty    bool // nessun token dall'ultimo ";"
	restrictKey  string
	restricted   bool
	unrestricted bool
}

func newSQLGuard() *sqlGuard {
	return &sqlGuard{info: SQLInfo{Tables: map[string]bool{}}, stmtEmpty: true}
}

func (g *sqlGuard) unsafe(msg string) error {
	return fmt.Errorf("%w (riga %d): %s", ErrUnsafeSQL, g.lineNo, msg)
}

func isIdentStart(c byte) bool {
	return c == '_' || c >= 0x80 || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func isIdentChar(c byte) bool { return isIdentStart(c) || (c >= '0' && c <= '9') }

// dollarDelim riconosce in text[i:] un delimitatore $$ o $tag$ come psql
// (tag al più 128 byte, come la finestra della 1.x); restituisce il tag e la
// lunghezza del delimitatore.
func dollarDelim(text []byte, i int) (tag []byte, n int, ok bool) {
	j := i + 1
	if j < len(text) && text[j] == '$' {
		return nil, 2, true
	}
	if j >= len(text) || !isIdentStart(text[j]) {
		return nil, 0, false
	}
	k := j + 1
	for k < len(text) && k-j < 128 && isIdentChar(text[k]) && text[k] != '$' {
		k++
	}
	if k < len(text) && text[k] == '$' && k-j <= 128 {
		return text[j:k], k - j + 2, true
	}
	return nil, 0, false
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\f' || c == '\v' }

// lexLine scorre una riga SQL e restituisce i ";" trovati fuori da
// stringhe e commenti.
func (g *sqlGuard) lexLine(text []byte) (int, error) {
	semicolons := 0
	n := len(text)
	for i := 0; i < n; {
		c := text[i]
		switch g.state {
		case stSQuote:
			switch {
			case c == '\\':
				return 0, g.unsafe("barra rovesciata in una stringa")
			case c == '\'' && i+1 < n && text[i+1] == '\'':
				i += 2
			case c == '\'':
				g.state = stNormal
				i++
			default:
				i++
			}
			continue
		case stDQuote:
			switch {
			case c == '"' && i+1 < n && text[i+1] == '"':
				i += 2
			case c == '"':
				g.state = stNormal
				i++
			default:
				i++
			}
			continue
		case stDollar:
			delim := append(append([]byte{'$'}, g.dollarTag...), '$')
			end := bytes.Index(text[i:], delim)
			if end < 0 {
				return semicolons, nil
			}
			i += end + len(delim)
			g.state = stNormal
			continue
		case stBlock:
			switch {
			case c == '/' && i+1 < n && text[i+1] == '*':
				g.blockDepth++
				i += 2
			case c == '*' && i+1 < n && text[i+1] == '/':
				g.blockDepth--
				i += 2
				if g.blockDepth == 0 {
					g.state = stNormal
				}
			default:
				i++
			}
			continue
		}
		// stNormal
		switch {
		case c == '\\':
			return 0, g.unsafe("meta-comando psql")
		case c == '-' && i+1 < n && text[i+1] == '-':
			// Il commento di psql termina a \n o \r.
			cr := bytes.IndexByte(text[i:], '\r')
			if cr < 0 {
				return semicolons, nil
			}
			i += cr + 1
		case c == '/' && i+1 < n && text[i+1] == '*':
			g.state, g.blockDepth = stBlock, 1
			i += 2
		case c == '\'':
			g.state, g.stmtEmpty = stSQuote, false
			i++
		case c == '"':
			g.state, g.stmtEmpty = stDQuote, false
			i++
		case c == '$':
			g.stmtEmpty = false
			tag, l, ok := dollarDelim(text, i)
			if !ok {
				i++
				break
			}
			if i > 0 && (isIdentChar(text[i-1]) || text[i-1] == '$') {
				return 0, g.unsafe("dollar-quote ambiguo")
			}
			g.state, g.dollarTag = stDollar, bytes.Clone(tag)
			i += l
		case c == ':':
			g.stmtEmpty = false
			if i+1 < n && text[i+1] == ':' {
				i += 2
				break
			}
			if i+1 < n {
				if d := text[i+1]; isIdentStart(d) || d == '\'' || d == '"' || d == '{' {
					return 0, g.unsafe("variabile psql")
				}
			}
			i++
		case c == ';':
			g.stmtEmpty = true
			semicolons++
			i++
		default:
			if !isSpace(c) {
				g.stmtEmpty = false
			}
			i++
		}
	}
	return semicolons, nil
}

// line controlla una riga (senza "\n").
func (g *sqlGuard) line(raw []byte) error {
	g.lineNo++
	if g.inCopy {
		switch {
		case bytes.Equal(raw, []byte(`\.`)), bytes.Equal(raw, []byte("\\.\r")):
			g.inCopy = false
		case bytes.HasPrefix(raw, []byte(`\.`)):
			return g.unsafe("fine COPY non valida")
		}
		return nil
	}
	if bytes.IndexByte(raw, 0) >= 0 {
		return g.unsafe("byte NUL")
	}
	text := bytes.TrimSuffix(raw, []byte("\r"))
	atStart := g.state == stNormal && g.stmtEmpty

	if g.unrestricted {
		// pg_dump non scrive nulla dopo \unrestrict, che riabilita i
		// meta-comandi.
		t := strings.TrimSpace(string(text))
		if t == "" || (strings.HasPrefix(t, "--") && !strings.Contains(t, "\r")) {
			return nil
		}
		return g.unsafe(`contenuto dopo \unrestrict`)
	}

	if atStart && len(text) > 0 && text[0] == '\\' {
		m := restrictRE.FindSubmatch(text)
		switch {
		case m != nil && string(m[1]) == "restrict" && !g.restricted:
			g.restricted, g.restrictKey = true, string(m[2])
			return nil
		case m != nil && string(m[1]) == "unrestrict" && g.restricted && string(m[2]) == g.restrictKey:
			g.unrestricted = true
			return nil
		}
		return g.unsafe("meta-comando psql")
	}

	if atStart {
		if m := createTableRE.FindSubmatch(text); m != nil {
			g.info.CreateTables++
			g.info.Tables[strings.ToLower(string(m[1]))] = true
		} else if insertRE.Match(text) {
			g.info.HasData = true
		}
	}
	semicolons, err := g.lexLine(text)
	if err != nil {
		return err
	}
	if atStart && g.state == stNormal && g.stmtEmpty && semicolons == 1 && copyRE.Match(text) {
		g.inCopy, g.info.HasData = true, true
	}
	return nil
}

func (g *sqlGuard) finish() error {
	switch {
	case g.inCopy:
		return g.unsafe("blocco COPY non terminato (dump troncato)")
	case g.state != stNormal:
		return g.unsafe("stringa o commento non chiuso")
	case g.restricted && !g.unrestricted:
		return g.unsafe(`\restrict senza \unrestrict (dump troncato)`)
	}
	return nil
}

// ScanSQL controlla un dump in SQL semplice (vedi il commento in testa al
// file) e ne riassume il contenuto. Un errore che avvolge ErrUnsafeSQL
// indica un dump da non passare a psql. La memoria è limitata dalla riga SQL
// più lunga (al più maxSQLLine); le righe di dati dei COPY non si tengono.
func ScanSQL(r io.Reader) (SQLInfo, error) {
	g := newSQLGuard()
	br := bufio.NewReaderSize(r, 1<<20)
	sawData := false
	for {
		var line []byte
		var err error
		if g.inCopy {
			line, err = readLinePrefix(br)
		} else {
			line, err = readFullLine(br, maxSQLLine)
			if errors.Is(err, errLineTooLong) {
				g.lineNo++
				return g.info, g.unsafe("riga SQL troppo lunga")
			}
		}
		if len(line) > 0 {
			sawData = true
		}
		if errors.Is(err, io.EOF) {
			// Un "\n" finale non apre una riga in più.
			if len(line) > 0 || !sawData {
				if lerr := g.line(line); lerr != nil {
					return g.info, lerr
				}
			}
			break
		}
		if err != nil {
			return g.info, err
		}
		sawData = true
		if lerr := g.line(line); lerr != nil {
			return g.info, lerr
		}
	}
	return g.info, g.finish()
}

var errLineTooLong = errors.New("riga troppo lunga")

// readFullLine legge una riga intera (senza "\n"), al più max byte.
func readFullLine(br *bufio.Reader, max int) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := br.ReadSlice('\n')
		if len(buf)+len(chunk) > max+1 {
			return nil, errLineTooLong
		}
		buf = append(buf, chunk...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return bytes.TrimSuffix(buf, []byte("\n")), err
	}
}

// readLinePrefix restituisce l'inizio della riga (al più la dimensione del
// buffer) e scarta il resto: le righe di dati dei COPY possono essere
// lunghissime e basta riconoscere "\.".
func readLinePrefix(br *bufio.Reader) ([]byte, error) {
	line, err := br.ReadSlice('\n')
	prefix := bytes.Clone(line)
	for errors.Is(err, bufio.ErrBufferFull) {
		_, err = br.ReadSlice('\n')
	}
	return bytes.TrimSuffix(prefix, []byte("\n")), err
}
