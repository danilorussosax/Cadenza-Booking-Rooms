package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoadProcessor(t *testing.T) {
	env := map[string]string{
		"PLATFORM_DATABASE_URL": "postgres://u@localhost/cadenza_platform",
		"TENANT_DSN_TEMPLATE":   "postgres://u@localhost/{db}",
	}
	get := func(k string) string { return env[k] }
	c, err := LoadProcessor(get)
	if err != nil {
		t.Fatal(err)
	}
	e := c.ExcelExport
	if e.Enabled || e.Dir != DefaultExcelExportDir || e.Tick != 10*time.Minute || e.LookaheadDays != 30 || c.Concurrency != 2 {
		t.Errorf("default: %+v", c)
	}
	env["EXCEL_EXPORT_ENABLED"] = "TRUE"
	env["EXCEL_EXPORT_DIR"] = "/srv/sync"
	env["EXCEL_EXPORT_TICK_MIN"] = "5"
	env["EXCEL_EXPORT_LOOKAHEAD_DAYS"] = "60"
	if c, err = LoadProcessor(get); err != nil || !c.ExcelExport.Enabled || c.ExcelExport.Tick != 5*time.Minute ||
		c.ExcelExport.Dir != "/srv/sync" || c.ExcelExport.LookaheadDays != 60 {
		t.Errorf("valori: %+v %v", c.ExcelExport, err)
	}
	if !strings.Contains(c.String(), "excelExport=true") || strings.Contains(c.String(), "postgres://") {
		t.Errorf("String: %s", c.String())
	}
	for k, v := range map[string]string{
		"EXCEL_EXPORT_ENABLED": "sì", "EXCEL_EXPORT_DIR": "relativa", "EXCEL_EXPORT_TICK_MIN": "0",
		"EXCEL_EXPORT_LOOKAHEAD_DAYS": "400", "PROCESSOR_CONCURRENCY": "64",
	} {
		bad := map[string]string{k: v}
		if _, err := LoadExcelExport(func(n string) string { return bad[n] }); err == nil && k != "PROCESSOR_CONCURRENCY" {
			t.Errorf("%s=%s accettata", k, v)
		}
		env2 := map[string]string{k: v}
		for kk, vv := range env {
			if kk != k {
				env2[kk] = vv
			}
		}
		if _, err := LoadProcessor(func(n string) string { return env2[n] }); err == nil {
			t.Errorf("processor: %s=%s accettata", k, v)
		}
	}
}
