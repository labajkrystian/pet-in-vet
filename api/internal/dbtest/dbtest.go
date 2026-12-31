// Package dbtest gives integration tests a real PostgreSQL 16 database through testcontainers-go.
//
// One container is started lazily per test binary; every NewDatabase call creates a fresh,
// empty database in it, so tests are isolated and can run in parallel. Packages that use it
// call dbtest.Main from TestMain so the container is removed when the tests finish.
//
// Integration tests need Docker. `go test -short` skips them.
package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/labajkrystian/pet-in-vet/api/internal/db"
	"github.com/labajkrystian/pet-in-vet/api/internal/dbmigrate"
)

// Image matches the postgres service in docker-compose.yml.
const Image = "postgres:16.16-alpine"

var (
	once      sync.Once
	container *tcpostgres.PostgresContainer
	adminURL  string
	startErr  error
)

// Main runs the package tests and removes the container afterwards. Use it from TestMain:
//
//	func TestMain(m *testing.M) { dbtest.Main(m) }
func Main(m *testing.M) {
	code := m.Run()
	if container != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := container.Terminate(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "dbtest: terminate container:", err)
		}
		cancel()
	}
	os.Exit(code)
}

func start() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	container, startErr = tcpostgres.Run(ctx, Image,
		tcpostgres.WithDatabase("petinvet"),
		tcpostgres.WithUsername("petinvet"),
		tcpostgres.WithPassword("petinvet"),
		tcpostgres.BasicWaitStrategies(),
	)
	if startErr != nil {
		startErr = fmt.Errorf("start postgres container: %w", startErr)
		return
	}
	adminURL, startErr = container.ConnectionString(ctx, "sslmode=disable")
}

// NewDatabase creates an empty database and returns its connection URL. The database is
// dropped when the test ends. Skips the test under -short.
func NewDatabase(t testing.TB) string {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test needs Docker; skipped with -short")
	}
	once.Do(start)
	require.NoError(t, startErr)

	ctx := context.Background()
	name := "test_" + randomSuffix(t)

	admin, err := pgx.Connect(ctx, adminURL)
	require.NoError(t, err)
	defer func() { _ = admin.Close(ctx) }()
	_, err = admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize())
	require.NoError(t, err)

	t.Cleanup(func() {
		conn, err := pgx.Connect(context.Background(), adminURL)
		if err != nil {
			t.Logf("dbtest: connect to drop %s: %v", name, err)
			return
		}
		defer func() { _ = conn.Close(context.Background()) }()
		if _, err := conn.Exec(context.Background(),
			"DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)"); err != nil {
			t.Logf("dbtest: drop %s: %v", name, err)
		}
	})

	u, err := url.Parse(adminURL)
	require.NoError(t, err)
	u.Path = "/" + name
	return u.String()
}

// NewMigratedPool creates a fresh database, applies every migration and returns a pool to it.
// The pool is closed when the test ends.
func NewMigratedPool(t testing.TB) *pgxpool.Pool {
	t.Helper()
	databaseURL := NewDatabase(t)

	m, err := dbmigrate.NewMigrator(databaseURL)
	require.NoError(t, err)
	require.NoError(t, m.Up())
	require.NoError(t, m.Close())

	pool, err := db.NewPool(context.Background(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}

func randomSuffix(t testing.TB) string {
	b := make([]byte, 6)
	_, err := rand.Read(b)
	require.NoError(t, err)
	return hex.EncodeToString(b)
}
