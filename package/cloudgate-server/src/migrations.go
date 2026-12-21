package main

import (
	"embed"
	"io/fs"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

func embeddedMigrations() (fs.FS, error) {
	return fs.Sub(migrationFiles, "migrations")
}
