package mailadminapi

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// cifrato1x è lib/crypto.js della 1.x: encrypt('segreta àè €') con
// SETTINGS_ENCRYPTION_KEY=confronto-1x-chiave-impostazioni.
const (
	segreto1x  = "confronto-1x-chiave-impostazioni"
	cifrato1x  = "ovGJvuqu1DIoKlkFetPrjbtziOqfPpFJOEEfrvKzojUWIAg1NUSIFpHwindrO2YQ"
	inChiaro1x = "segreta àè €"
)

func TestCifraturaCompatibileConLa1x(t *testing.T) {
	key, err := DeriveKey([]byte(segreto1x))
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := Decrypt(cifrato1x, key); !ok || got != inChiaro1x {
		t.Fatalf("Decrypt del blob della 1.x = %q, %v", got, ok)
	}
	blob, err := Encrypt(inChiaro1x, key)
	if err != nil {
		t.Fatal(err)
	}
	if blob == cifrato1x {
		t.Fatal("IV non casuale")
	}
	if got, ok := Decrypt(blob, key); !ok || got != inChiaro1x {
		t.Fatalf("giro completo = %q, %v", got, ok)
	}
	other, _ := DeriveKey([]byte("altra chiave"))
	if _, ok := Decrypt(blob, other); ok {
		t.Fatal("decifrato con la chiave sbagliata")
	}
	for _, bad := range []string{"", "non-base64!", "AAAA"} {
		if _, ok := Decrypt(bad, key); ok {
			t.Errorf("Decrypt(%q) riuscito", bad)
		}
	}
	if s, _ := Encrypt("", key); s != "" {
		t.Errorf("Encrypt(\"\") = %q", s)
	}
}

func TestSmtpHumanError(t *testing.T) {
	cases := map[string]string{
		"getaddrinfo ENOTFOUND smpt.gmail.com":         `Host SMTP non raggiungibile (DNS): "smpt.gmail.com". Sembra un typo: forse intendevi "smtp.gmail.com"?`,
		"getaddrinfo ENOTFOUND mail.x.it":              `Host SMTP non raggiungibile (DNS): "mail.x.it". Controlla il nome del server.`,
		"getaddrinfo EAI_AGAIN":                        "Host SMTP non raggiungibile (DNS). Controlla il nome del server.",
		"connect ECONNREFUSED 127.0.0.1:25":            "Connessione rifiutata o scaduta. Verifica host, porta e firewall.",
		"Invalid login: 535 5.7.8":                     `Autenticazione SMTP fallita: username o password errati (per Google/Microsoft serve una "App password").`,
		"ssl3_get_record:wrong version number":         "Mismatch porta/protocollo SMTP. Tipicamente: porta 465 richiede TLS implicito (secure ON); porta 587 richiede STARTTLS (secure OFF). Verifica la combinazione.",
		"self signed certificate in certificate chain": "Certificato TLS non verificabile (self-signed). Contatta il provider SMTP.",
		"qualcos'altro":                                "qualcos'altro",
		// Gli stessi errori come li scrive Go (SMTPSender).
		"connessione SMTP fallita: dial failed: dial tcp: lookup smpt.gmail.com on 1.1.1.1:53: no such host": `Host SMTP non raggiungibile (DNS): "smpt.gmail.com". Sembra un typo: forse intendevi "smtp.gmail.com"?`,
		"connessione SMTP fallita: dial failed: dial tcp 127.0.0.1:1: connect: connection refused":           "Connessione rifiutata o scaduta. Verifica host, porta e firewall.",
		"connessione SMTP fallita: dial failed: dial tcp 10.0.0.1:587: i/o timeout":                          "Connessione rifiutata o scaduta. Verifica host, porta e firewall.",
		"tls: first record does not look like a TLS handshake":                                               "Mismatch porta/protocollo SMTP. Tipicamente: porta 465 richiede TLS implicito (secure ON); porta 587 richiede STARTTLS (secure OFF). Verifica la combinazione.",
		"tls: failed to verify certificate: x509: certificate signed by unknown authority":                   "Certificato TLS non verificabile (self-signed). Contatta il provider SMTP.",
	}
	for in, want := range cases {
		if got := smtpHumanError(in); got != want {
			t.Errorf("smtpHumanError(%q)\n got  %q\n want %q", in, got, want)
		}
	}
}

func TestDatiDEsempio(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	now := time.Date(2026, 12, 10, 14, 30, 5, 0, rome)
	s := sampleContext(now)
	ctx := s.context()
	b := ctx["booking"].(map[string]any)
	if b["dateLong"] != "sabato 12 dicembre 2026" || b["timeRange"] != "15:00 – 16:30" || b["dateShort"] != "12/12/2026" {
		t.Errorf("booking = %v", b)
	}
	if got := ctx["now"].(map[string]any)["dateTime"]; got != "10 dic 2026 · 14:30" {
		t.Errorf("now.dateTime = %v", got)
	}
	vars := s.variables()
	if len(vars) != 39 || vars[0] != "user.firstName" || vars[len(vars)-1] != "extra.expiresAt" {
		t.Errorf("availableVariables = %v", vars)
	}
	if got := extractVariables("{{b.c}} {{#if a}}x{{/if}} {{!b.c}} {{ z }}"); strings.Join(got, ",") != "a,b.c,z" {
		t.Errorf("extractVariables = %v", got)
	}
}

// TestDefaultsComeLa1x rigenera defaults_1x.json dai modelli della 1.x e lo
// confronta con il file incorporato (servono node e la cartella backend).
func TestDefaultsComeLa1x(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node non trovato")
	}
	backend, _ := filepath.Abs(filepath.Join("..", "..", "..", "backend"))
	if _, err := os.Stat(filepath.Join(backend, "services", "mailTemplateDefaults.js")); err != nil {
		t.Skip("backend della 1.x assente")
	}
	out, err := exec.Command(node, filepath.Join("testdata", "gen_defaults.js"), backend).Output()
	if err != nil {
		t.Fatal(err)
	}
	// Confronto dei valori, non dei byte: prettier può riformattare il file.
	var fromNode, embedded any
	if err := json.Unmarshal(out, &fromNode); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(defaults1xJSON, &embedded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fromNode, embedded) {
		t.Fatal("defaults_1x.json non è aggiornato: node testdata/gen_defaults.js ../../../backend > defaults_1x.json")
	}
	if _, ok := defaults1x.Defaults["constructor"]; ok {
		t.Fatal("kind spurio")
	}
}
