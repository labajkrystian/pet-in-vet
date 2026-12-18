package main

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A config error must stop the server before it opens the database or listens.
func TestRunFailsFastOnConfigError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	var logs bytes.Buffer
	env := map[string]string{"LOG_LEVEL": "loud"}
	start := time.Now()
	err := run(ctx, func(k string) string { return env[k] }, &logs)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "DATABASE_URL is required")
	assert.Contains(t, err.Error(), "LOG_LEVEL")
	assert.Less(t, time.Since(start), time.Second)
	assert.Empty(t, logs.String(), "nothing may start before the config is valid")
}
