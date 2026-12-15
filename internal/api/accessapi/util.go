package accessapi

import (
	"strconv"

	"github.com/jackc/pgx/v5"
)

type pgxTx = pgx.Tx

func itoa(i int) string { return strconv.Itoa(i) }
