package reqctx

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type fakeDB struct{}

func (fakeDB) Exec(context.Context, string, ...interface{}) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}
func (fakeDB) Query(context.Context, string, ...interface{}) (pgx.Rows, error) { return nil, nil }
func (fakeDB) QueryRow(context.Context, string, ...interface{}) pgx.Row        { return nil }

func TestTenantDB(t *testing.T) {
	if _, ok := TenantDB(context.Background()); ok {
		t.Fatal("contesto vuoto non deve avere un database")
	}
	if _, ok := Queries(context.Background()); ok {
		t.Fatal("contesto vuoto non deve avere query")
	}
	if _, ok := TenantDB(WithTenantDB(context.Background(), nil)); ok {
		t.Fatal("db nil non deve essere registrato")
	}
	ctx := WithTenantDB(context.Background(), fakeDB{})
	if _, ok := TenantDB(ctx); !ok {
		t.Fatal("database atteso nel contesto")
	}
	if q, ok := Queries(ctx); !ok || q == nil {
		t.Fatal("query attese nel contesto")
	}
}
