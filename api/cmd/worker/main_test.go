package main

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunRejectsMissingDatabaseURL(t *testing.T) {
	err := run(context.Background(), func(string) string { return "" }, &bytes.Buffer{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "DATABASE_URL is required")
}

func TestRunDoesNotNeedJWTSecret(t *testing.T) {
	err := run(context.Background(), func(k string) string {
		if k == "DATABASE_URL" {
			return "postgres://x:y@127.0.0.1:1/z?sslmode=disable&connect_timeout=1"
		}
		return ""
	}, &bytes.Buffer{})
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "JWT_SECRET")
}
