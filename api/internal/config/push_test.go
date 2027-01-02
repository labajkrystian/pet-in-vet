package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/config"
)

func TestLoadPushSettings(t *testing.T) {
	with := func(extra map[string]string) func(string) string {
		m := map[string]string{"DATABASE_URL": validDB, "JWT_SECRET": validSecret, "S3_ACCESS_KEY": "ak", "S3_SECRET_KEY": "sk"}
		for k, v := range extra {
			m[k] = v
		}
		return env(m)
	}

	cfg, err := config.Load(with(map[string]string{
		"FCM_CREDENTIALS_JSON": `{"a":1}`, "FCM_PROJECT_ID": "proj",
		"APNS_PRIVATE_KEY": "pem", "APNS_KEY_ID": "k", "APNS_TEAM_ID": "t", "APNS_TOPIC": "app.id", "APNS_SANDBOX": "true",
	}))
	require.NoError(t, err)
	assert.Equal(t, "proj", cfg.FCMProjectID)
	assert.Equal(t, "app.id", cfg.APNsTopic)
	assert.True(t, cfg.APNsSandbox)

	_, err = config.Load(with(map[string]string{"APNS_KEY_ID": "k", "APNS_PRIVATE_KEY": "very-secret"}))
	require.Error(t, err, "APNs settings must come together")
	assert.NotContains(t, err.Error(), "very-secret")

	_, err = config.Load(with(map[string]string{"APNS_SANDBOX": "maybe"}))
	require.Error(t, err)
}
