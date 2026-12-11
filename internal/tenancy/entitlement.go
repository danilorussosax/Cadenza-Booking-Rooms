package tenancy

import (
	"context"
	"slices"
)

// Entitlement dei moduli (piano § Fase 5): un modulo è raggiungibile solo se
// l'istituto lo ha acquistato (chiave canonica in institutes.modules del
// registro cadenza_platform) E l'admin dell'istituto non l'ha spento (flag
// della 1.x nella tabella institutes del database del tenant, cambiato da
// PUT /api/structure/module-settings).
//
// L'admin può quindi spegnere un modulo acquistato, ma non accendere un modulo
// che l'istituto non ha acquistato: la decisione finale è sempre
// ModuleEnabled, lato server.

// Chiavi canoniche dei moduli nel registro. Il registro ammette solo
// ^[a-z][a-z0-9_]{1,31}$, quindi le chiavi della 1.x (ModuleMonteOre,
// ModuleInstrumentLoans, in camelCase) non sono memorizzabili: la mappatura
// sta in ModuleCatalog.
const (
	EntitlementMonteOre = "monte_ore"
	EntitlementPrestiti = "prestiti"
)

// ModuleInfo descrive un modulo commerciale e il suo corrispettivo nella 1.x.
type ModuleInfo struct {
	// Key è la chiave canonica nel registro (es. "monte_ore").
	Key string
	// LegacyKey è la chiave della 1.x (services/moduleFlags.js, codice
	// MODULE_DISABLED, campo "module"), es. "monteOre".
	LegacyKey string
	// LegacyColumn è la colonna booleana di institutes nel database del
	// tenant con il flag dell'admin, es. "moduleMonteOreEnabled".
	LegacyColumn string
}

// moduleCatalog è l'elenco chiuso dei moduli vendibili, nell'ordine del
// registry della 1.x.
var moduleCatalog = []ModuleInfo{
	{Key: EntitlementMonteOre, LegacyKey: ModuleMonteOre, LegacyColumn: "moduleMonteOreEnabled"},
	{Key: EntitlementPrestiti, LegacyKey: ModuleInstrumentLoans, LegacyColumn: "moduleInstrumentLoansEnabled"},
}

// ModuleCatalog restituisce i moduli vendibili (copia).
func ModuleCatalog() []ModuleInfo { return slices.Clone(moduleCatalog) }

// EntitlementKeys restituisce le chiavi canoniche di tutti i moduli, ordinate:
// è l'insieme predefinito di un istituto nuovo, come nella 1.x dove ogni
// modulo nasce attivo.
func EntitlementKeys() []string {
	out := make([]string, 0, len(moduleCatalog))
	for _, m := range moduleCatalog {
		out = append(out, m.Key)
	}
	slices.Sort(out)
	return out
}

// LookupModule trova un modulo per chiave canonica ("monte_ore") o della 1.x
// ("monteOre"). Il confronto distingue maiuscole e minuscole.
func LookupModule(key string) (ModuleInfo, bool) {
	for _, m := range moduleCatalog {
		if key == m.Key || key == m.LegacyKey {
			return m, true
		}
	}
	return ModuleInfo{}, false
}

// Entitled dice se l'istituto ha acquistato il modulo, indicato con la chiave
// canonica o con quella della 1.x. Un modulo fuori catalogo non è mai
// acquistato. Per compatibilità con i tenant costruiti in memoria (test,
// StaticRegistry) vale anche la chiave della 1.x fra i moduli del tenant; il
// registro non può contenerla.
func (t Tenant) Entitled(module string) bool {
	m, ok := LookupModule(module)
	if !ok || t.IsZero() {
		return false
	}
	return t.HasModule(m.Key) || t.HasModule(m.LegacyKey)
}

// ModuleEnabled è la guardia effettiva di un modulo: entitlement del registro
// AND flag dell'istituto (instituteFlag, letto dal database del tenant). Un
// tenant zero o un modulo sconosciuto danno false.
func ModuleEnabled(t Tenant, module string, instituteFlag bool) bool {
	return instituteFlag && t.Entitled(module)
}

// ModuleEnabledInContext è ModuleEnabled con il tenant della richiesta. Senza
// tenant nel contesto risponde false: in caso di cablaggio sbagliato il
// modulo resta chiuso (fail closed), mai aperto.
func ModuleEnabledInContext(ctx context.Context, module string, instituteFlag bool) bool {
	t, ok := FromContext(ctx)
	if !ok {
		return false
	}
	return ModuleEnabled(t, module, instituteFlag)
}

// FullEntitlement avvolge un Registry e restituisce ogni tenant con tutti i
// moduli del catalogo acquistati: è l'entitlement della modalità self-hosted,
// in cui l'istituto installa Cadenza sul proprio server e non c'è un piano
// commerciale. L'admin accende e spegne i moduli come nella 1.x (flag nel
// database dell'istituto, ModuleEnabledInContext). Errori e host sconosciuti
// passano invariati.
func FullEntitlement(reg Registry) Registry {
	if reg == nil {
		panic("tenancy: FullEntitlement senza Registry")
	}
	return fullEntitlement{reg}
}

type fullEntitlement struct{ reg Registry }

func (f fullEntitlement) LookupByHost(ctx context.Context, host string) (Tenant, error) {
	t, err := f.reg.LookupByHost(ctx, host)
	if err != nil || t.IsZero() {
		return t, err
	}
	t.modules = EntitlementKeys()
	return t, nil
}
