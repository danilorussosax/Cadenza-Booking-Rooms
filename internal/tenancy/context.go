package tenancy

import "context"

// ctxKey è la chiave del tenant nel context. Il tipo non esportato impedisce
// a qualunque altro pacchetto di leggere o sovrascrivere il valore senza
// passare da NewContext e FromContext.
type ctxKey struct{}

// NewContext restituisce un context derivato da ctx che porta t. Lo usa il
// middleware Resolve; nei test degli handler serve a simulare una richiesta
// già risolta. Un tenant zero non viene inserito: FromContext lo tratterebbe
// comunque come assente.
func NewContext(ctx context.Context, t Tenant) context.Context {
	if t.IsZero() {
		return ctx
	}
	return context.WithValue(ctx, ctxKey{}, t)
}

// FromContext restituisce il tenant della richiesta, se presente. Il Tenant è
// un valore immutabile: chi lo riceve non può alterare quello visto dagli
// altri handler.
func FromContext(ctx context.Context) (Tenant, bool) {
	t, ok := ctx.Value(ctxKey{}).(Tenant)
	if !ok || t.IsZero() {
		return Tenant{}, false
	}
	return t, true
}

// MustFromContext è come FromContext ma va in panic se il tenant manca: va
// usato solo negli handler montati dietro Resolve, dove l'assenza è un errore
// di cablaggio e non una condizione di runtime.
func MustFromContext(ctx context.Context) Tenant {
	t, ok := FromContext(ctx)
	if !ok {
		panic("tenancy: nessun tenant nel context (handler non montato dietro tenancy.Resolve?)")
	}
	return t
}
