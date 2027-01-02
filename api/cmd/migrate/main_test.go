package main

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestRunRejectsBadInput(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"no command", nil, map[string]string{"DATABASE_URL": "postgres://x"}, "usage"},
		{"two commands", []string{"up", "down"}, map[string]string{"DATABASE_URL": "postgres://x"}, "usage"},
		{"unknown command", []string{"sideways"}, map[string]string{"DATABASE_URL": "postgres://x"}, "unknown command"},
		{"missing DATABASE_URL", []string{"up"}, nil, "DATABASE_URL is required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := run(tt.args, env(tt.env), &bytes.Buffer{})
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestRunUpDown(t *testing.T) {
	vars := map[string]string{"DATABASE_URL": dbtest.NewDatabase(t)}

	steps := []struct {
		cmd  string
		want string
	}{
		{"version", "schema version 0 (dirty=false)"},
		{"up", "schema version 12 (dirty=false)"},
		{"version", "schema version 12 (dirty=false)"},
		{"down", "schema version 0 (dirty=false)"},
		{"up", "schema version 12 (dirty=false)"},
	}
	for _, s := range steps {
		var out bytes.Buffer
		require.NoErrorf(t, run([]string{s.cmd}, env(vars), &out), "migrate %s", s.cmd)
		assert.Equalf(t, s.want+"\n", out.String(), "migrate %s", s.cmd)
	}
}
