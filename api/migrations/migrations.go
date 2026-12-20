// Package migrations embeds the golang-migrate SQL files so binaries and tests carry the schema.
//
// Files are named NNNNNN_description.up.sql / .down.sql. Every up has a matching down.
package migrations

import "embed"

// FS holds every *.sql migration in this directory.
//
//go:embed *.sql
var FS embed.FS
