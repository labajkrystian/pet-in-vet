package dbmigrate_test

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/dbmigrate"
	"github.com/labajkrystian/pet-in-vet/api/internal/dbtest"
	"github.com/labajkrystian/pet-in-vet/api/migrations"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

// upMigrations lists the embedded *.up.sql files and checks each one has a matching down file.
func upMigrations(t *testing.T) []string {
	t.Helper()
	entries, err := fs.ReadDir(migrations.FS, ".")
	require.NoError(t, err)

	files := map[string]bool{}
	for _, e := range entries {
		files[e.Name()] = true
	}
	var ups []string
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".up.sql") {
			continue
		}
		ups = append(ups, name)
		down := strings.TrimSuffix(name, ".up.sql") + ".down.sql"
		assert.Truef(t, files[down], "%s has no matching %s", name, down)
	}
	for name := range files {
		if strings.HasSuffix(name, ".down.sql") {
			up := strings.TrimSuffix(name, ".down.sql") + ".up.sql"
			assert.Truef(t, files[up], "%s has no matching %s", name, up)
		}
	}
	return ups
}

func TestMigrationFilesArePaired(t *testing.T) {
	assert.NotEmpty(t, upMigrations(t))
}

// schemaSnapshot describes every user-visible object in the public schema (tables, columns,
// constraints, indexes) except golang-migrate's own bookkeeping table.
func schemaSnapshot(t *testing.T, conn *pgx.Conn) []string {
	t.Helper()
	const q = `
SELECT 'column ' || table_name || '.' || column_name || ' ' || data_type || ' null=' || is_nullable
       || ' default=' || coalesce(column_default, '')
FROM information_schema.columns
WHERE table_schema = 'public' AND table_name <> 'schema_migrations'
UNION ALL
SELECT 'constraint ' || conrelid::regclass::text || '.' || conname || ' ' || pg_get_constraintdef(oid)
FROM pg_constraint
WHERE connamespace = 'public'::regnamespace AND conrelid::regclass::text <> 'schema_migrations'
UNION ALL
SELECT 'index ' || indexdef
FROM pg_indexes
WHERE schemaname = 'public' AND tablename <> 'schema_migrations'
UNION ALL
SELECT 'type ' || typname
FROM pg_type
WHERE typnamespace = 'public'::regnamespace AND typtype IN ('e', 'd', 'c') AND typrelid = 0
UNION ALL
SELECT 'function ' || proname
FROM pg_proc
WHERE pronamespace = 'public'::regnamespace
ORDER BY 1`
	rows, err := conn.Query(context.Background(), q)
	require.NoError(t, err)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return out
}

func connect(t *testing.T, databaseURL string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

func newMigrator(t *testing.T, databaseURL string) *dbmigrate.Migrator {
	t.Helper()
	m, err := dbmigrate.NewMigrator(databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _ = m.Close() })
	return m
}

func assertVersion(t *testing.T, m *dbmigrate.Migrator, want uint) {
	t.Helper()
	v, dirty, err := m.Version()
	require.NoError(t, err)
	assert.Equal(t, want, v, "schema version")
	assert.False(t, dirty, "schema must not be dirty")
}

// TestMigrationsUpDown applies all migrations and rolls them all back on a clean database,
// twice, and checks the schema ends where it started.
func TestMigrationsUpDown(t *testing.T) {
	t.Parallel()
	databaseURL := dbtest.NewDatabase(t)
	conn := connect(t, databaseURL)
	m := newMigrator(t, databaseURL)
	total := uint(len(upMigrations(t)))

	empty := schemaSnapshot(t, conn)
	require.Empty(t, empty, "a new database has no objects in public")
	assertVersion(t, m, 0)

	require.NoError(t, m.Up())
	assertVersion(t, m, total)
	migrated := schemaSnapshot(t, conn)
	require.NotEmpty(t, migrated)

	require.NoError(t, m.Up(), "up with nothing pending is not an error")
	assertVersion(t, m, total)

	require.NoError(t, m.Down())
	assertVersion(t, m, 0)
	assert.Equal(t, empty, schemaSnapshot(t, conn), "down must remove everything up created")

	require.NoError(t, m.Down(), "down with nothing applied is not an error")

	require.NoError(t, m.Up())
	assertVersion(t, m, total)
	assert.Equal(t, migrated, schemaSnapshot(t, conn), "up after down must rebuild the same schema")
}

// TestMigrationsStepByStep checks every single migration on its own: up, down, up again must
// leave the schema exactly as before, so each down file reverses its up file.
func TestMigrationsStepByStep(t *testing.T) {
	t.Parallel()
	databaseURL := dbtest.NewDatabase(t)
	conn := connect(t, databaseURL)
	m := newMigrator(t, databaseURL)

	for i, name := range upMigrations(t) {
		before := schemaSnapshot(t, conn)

		require.NoErrorf(t, m.Steps(1), "up %s", name)
		assertVersion(t, m, uint(i+1))
		after := schemaSnapshot(t, conn)
		assert.NotEqualf(t, before, after, "%s changed nothing", name)

		require.NoErrorf(t, m.Steps(-1), "down %s", name)
		assertVersion(t, m, uint(i))
		assert.Equalf(t, before, schemaSnapshot(t, conn), "down of %s does not restore the previous schema", name)

		require.NoErrorf(t, m.Steps(1), "re-up %s", name)
		assert.Equalf(t, after, schemaSnapshot(t, conn), "re-applying %s gives a different schema", name)
	}
}

// TestMigrationsCreateAuthTables checks the tables this migration set is responsible for.
func TestMigrationsCreateAuthTables(t *testing.T) {
	t.Parallel()
	databaseURL := dbtest.NewDatabase(t)
	conn := connect(t, databaseURL)
	m := newMigrator(t, databaseURL)
	require.NoError(t, m.Up())

	for _, table := range []string{"users", "refresh_tokens"} {
		var exists bool
		err := conn.QueryRow(context.Background(),
			"SELECT to_regclass('public.' || $1) IS NOT NULL", table).Scan(&exists)
		require.NoError(t, err)
		assert.Truef(t, exists, "table %s exists", table)
	}
}

func TestNewMigratorRejectsBadURLWithoutLeakingIt(t *testing.T) {
	_, err := dbmigrate.NewMigrator("postgres://user:s3cret@%zz/db")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "s3cret")
}
