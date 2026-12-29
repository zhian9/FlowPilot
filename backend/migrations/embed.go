// Package migrations embeds the SQL migration files so cmd/migrate works
// without depending on the working directory.
package migrations

import "embed"

// FS holds every NNNN_name.{up,down}.sql file at its root.
//
//go:embed *.sql
var FS embed.FS
