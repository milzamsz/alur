// Package db embeds the v2 schema migrations.
package db

import "embed"

//go:embed migrations/*.sql
var Migrations embed.FS
