// Command migrate applies or rolls back the petInVet database schema.
//
// Usage: DATABASE_URL=postgres://... migrate up|down|version
//
// up applies every pending migration, down rolls back all of them, version prints the
// current schema version.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/labajkrystian/pet-in-vet/api/internal/dbmigrate"
)

func main() {
	if err := run(os.Args[1:], os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
}

func run(args []string, getenv func(string) string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: migrate up|down|version")
	}
	cmd := args[0]
	if cmd != "up" && cmd != "down" && cmd != "version" {
		return fmt.Errorf("unknown command %q: use up, down or version", cmd)
	}

	databaseURL := strings.TrimSpace(getenv("DATABASE_URL"))
	if databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}

	m, err := dbmigrate.NewMigrator(databaseURL)
	if err != nil {
		return err
	}
	defer func() { _ = m.Close() }()

	switch cmd {
	case "up":
		err = m.Up()
	case "down":
		err = m.Down()
	}
	if err != nil {
		return err
	}

	version, dirty, err := m.Version()
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "schema version %d (dirty=%t)\n", version, dirty)
	return err
}
