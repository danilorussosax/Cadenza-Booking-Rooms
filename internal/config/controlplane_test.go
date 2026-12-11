package config

import (
	"strings"
	"testing"
	"time"
)

func cpEnv(m map[string]string) func(string) string {
	base := map[string]string{
		"CONTROL_PLANE_TOKEN":   strings.Repeat("t", 40),
		"PLATFORM_DATABASE_URL": "postgres://cp:segreto@db:5432/cadenza_platform",
		"TENANT_DSN_TEMPLATE":   "postgres://app:segreto@db:5432/{db}",
	}
	for k, v := range m {
		base[k] = v
	}
	return func(k string) string { return base[k] }
}

func TestLoadControlPlaneDefault(t *testing.T) {
	c, err := LoadControlPlane(cpEnv(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != DefaultControlPlaneAddr || c.LeaseTTL != DefaultProvisioningLeaseTTL ||
		c.BaseDomain.Base() != DefaultDevBaseDomain || c.SecretStore != SecretStoreDSNTemplate {
		t.Fatalf("default: %+v", c)
	}
	admin, err := c.AdminPoolConfig()
	if err != nil || admin.ConnConfig.Database != "postgres" || admin.ConnConfig.User != "cp" {
		t.Fatalf("admin derivata: %v %v", admin, err)
	}
	if s := c.String(); strings.Contains(s, "segreto") || strings.Contains(s, "tttt") {
		t.Fatalf("String espone segreti: %s", s)
	}
}

func TestLoadControlPlaneErrori(t *testing.T) {
	_, err := LoadControlPlane(cpEnv(map[string]string{
		"CONTROL_PLANE_TOKEN":    "corto-segreto",
		"PROVISIONING_LEASE_TTL": "1s",
		"CADENZA_ENV":            "production",
		"JWT_SECRET":             "",
	}))
	if err == nil {
		t.Fatal("attesi errori")
	}
	msg := err.Error()
	for _, want := range []string{"CONTROL_PLANE_TOKEN", "PROVISIONING_LEASE_TTL", "PROVISIONING_ADMIN_DATABASE_URL", "TENANT_BASE_DOMAIN"} {
		if !strings.Contains(msg, want) {
			t.Errorf("manca %s in %q", want, msg)
		}
	}
	if strings.Contains(msg, "corto-segreto") || strings.Contains(msg, "segreto@") {
		t.Fatalf("errore con segreti: %q", msg)
	}
	if _, err := LoadControlPlane(cpEnv(map[string]string{"CONTROL_PLANE_TOKEN": ""})); err == nil {
		t.Fatal("token mancante accettato")
	}
	c, err := LoadControlPlane(cpEnv(map[string]string{
		"PROVISIONING_ADMIN_DATABASE_URL": "postgres://admin@db:5432/manutenzione",
		"PROVISIONING_LEASE_TTL":          "30s",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if admin, err := c.AdminPoolConfig(); err != nil || admin.ConnConfig.Database != "manutenzione" || c.LeaseTTL != 30*time.Second {
		t.Fatalf("admin esplicita: %v %v %s", admin, err, c.LeaseTTL)
	}
}
