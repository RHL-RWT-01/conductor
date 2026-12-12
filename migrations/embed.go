package migrations

import "embed"

// FS holds all embedded SQL migrations in lexical order.
//
//go:embed *.sql
var FS embed.FS
