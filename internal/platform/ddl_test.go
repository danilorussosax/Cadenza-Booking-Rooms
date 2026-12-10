package platform

import (
	"errors"
	"regexp"
	"testing"
	"uuid"
)

var safeIdent = regexp.MustCompile(`^cadenza_[0-9a-f]{32}(_app)?$`)

func TestDDLNamesDaUUID(t *testing.T) {
	id := uuid.MustParse("F81D4FAE-7DEC-11D0-A765-00A0C91E6BF6")
	n, err := DDLNamesFor(id)
	if err != nil {
		t.Fatal(err)
	}
	if n.Database != "cadenza_f81d4fae7dec11d0a76500a0c91e6bf6" {
		t.Errorf("Database = %q", n.Database)
	}
	if n.Role != "cadenza_f81d4fae7dec11d0a76500a0c91e6bf6_app" {
		t.Errorf("Role = %q", n.Role)
	}
	if got := n.QuotedDatabase(); got != `"cadenza_f81d4fae7dec11d0a76500a0c91e6bf6"` {
		t.Errorf("QuotedDatabase = %s", got)
	}
	if got := n.QuotedRole(); got != `"cadenza_f81d4fae7dec11d0a76500a0c91e6bf6_app"` {
		t.Errorf("QuotedRole = %s", got)
	}
	// Coerente con il vincolo SQL institutes_db_name_check.
	if n.Database != "cadenza_"+stripDashes(id.String()) {
		t.Errorf("nome database incoerente con il vincolo SQL")
	}
}

func stripDashes(s string) string {
	out := make([]byte, 0, len(s))
	for i := range len(s) {
		if s[i] != '-' {
			out = append(out, s[i])
		}
	}
	return string(out)
}

func TestDDLNamesSempreSicuri(t *testing.T) {
	for range 1000 {
		for _, id := range []uuid.UUID{uuid.NewV4(), uuid.NewV7()} {
			n, err := DDLNamesFor(id)
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{n.Database, n.Role} {
				if !safeIdent.MatchString(name) || len(name) > 63 {
					t.Fatalf("nome non sicuro: %q", name)
				}
			}
		}
	}
}

func TestDDLNamesRifiutaUUIDSpeciali(t *testing.T) {
	for _, id := range []uuid.UUID{uuid.Nil(), uuid.Max()} {
		if _, err := DDLNamesFor(id); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("DDLNamesFor(%s) = %v, atteso ErrInvalidInput", id, err)
		}
	}
}

func TestParseDDLNamesInputOstili(t *testing.T) {
	ostili := []string{
		"",
		"monopoli",
		"conservatorio-monopoli",
		`x"; DROP DATABASE cadenza_platform; --`,
		`f81d4fae-7dec-11d0-a765-00a0c91e6bf6"; DROP ROLE postgres; --`,
		"f81d4fae-7dec-11d0-a765-00a0c91e6bf6 OR 1=1",
		"f81d4fae-7dec-11d0-a765-00a0c91e6bf6\x00",
		"f81d4fae-7dec-11d0-a765-00a0c91e6bf",   // troppo corto
		"f81d4fae-7dec-11d0-a765-00a0c91e6bf6a", // troppo lungo
		"g81d4fae-7dec-11d0-a765-00a0c91e6bf6",  // non esadecimale
		"f81d4fae_7dec_11d0_a765_00a0c91e6bf6",
		"../../etc/passwd",
		"ｆ81d4fae-7dec-11d0-a765-00a0c91e6bf6", // cifra a larghezza piena
		"00000000-0000-0000-0000-000000000000",
		"ffffffff-ffff-ffff-ffff-ffffffffffff",
		"$$; SELECT pg_sleep(10); $$",
		"Robert'); DROP TABLE institutes;--",
	}
	for _, s := range ostili {
		n, err := ParseDDLNames(s)
		if !errors.Is(err, ErrInvalidInput) {
			t.Errorf("ParseDDLNames(%q) = %+v, %v; atteso ErrInvalidInput", s, n, err)
		}
	}
}

func TestParseDDLNamesFormeAccettate(t *testing.T) {
	want := "cadenza_f81d4fae7dec11d0a76500a0c91e6bf6"
	for _, s := range []string{
		"f81d4fae-7dec-11d0-a765-00a0c91e6bf6",
		"F81D4FAE-7DEC-11D0-A765-00A0C91E6BF6",
		" f81d4fae-7dec-11d0-a765-00a0c91e6bf6\n",
		"{f81d4fae-7dec-11d0-a765-00a0c91e6bf6}",
		"urn:uuid:f81d4fae-7dec-11d0-a765-00a0c91e6bf6",
		"f81d4fae7dec11d0a76500a0c91e6bf6",
	} {
		n, err := ParseDDLNames(s)
		if err != nil || n.Database != want {
			t.Errorf("ParseDDLNames(%q) = %+v, %v", s, n, err)
		}
	}
}

func FuzzParseDDLNames(f *testing.F) {
	f.Add("f81d4fae-7dec-11d0-a765-00a0c91e6bf6")
	f.Add(`x"; DROP DATABASE x; --`)
	f.Fuzz(func(t *testing.T, s string) {
		n, err := ParseDDLNames(s)
		if err != nil {
			return
		}
		if !safeIdent.MatchString(n.Database) || !safeIdent.MatchString(n.Role) {
			t.Fatalf("input %q ha prodotto nomi non sicuri: %+v", s, n)
		}
	})
}
