package config_test

import (
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/config"
)

const (
	validDB     = "postgres://petinvet:s3cret@localhost:5432/petinvet?sslmode=disable"
	validSecret = "0123456789abcdef0123456789abcdef"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := config.Load(env(map[string]string{"DATABASE_URL": validDB, "JWT_SECRET": validSecret, "S3_ACCESS_KEY": "ak", "S3_SECRET_KEY": "sk"}))
	require.NoError(t, err)
	assert.Equal(t, config.Config{
		HTTPAddr:        ":8080",
		DatabaseURL:     validDB,
		LogLevel:        slog.LevelInfo,
		LogFormat:       "json",
		ShutdownTimeout: 15 * time.Second,
		JWTSecret:       validSecret,
		CookieSecure:    true,
		SMTPHost:        "localhost",
		SMTPPort:        1025,
		MailFrom:        "petInVet <no-reply@petinvet.local>",
		AppBaseURL:      "http://localhost:4200",
		ReminderHourUTC: 7,

		S3Endpoint: "http://localhost:9000", S3PublicEndpoint: "http://localhost:9000", S3Region: "us-east-1",
		S3Bucket: "petinvet-documents", S3AccessKey: "ak", S3SecretKey: "sk",
	}, cfg)
}

func TestLoadWorkerNeedsNoJWTSecret(t *testing.T) {
	cfg, err := config.LoadWorker(env(map[string]string{"DATABASE_URL": validDB, "REMINDER_HOUR_UTC": "3", "REMINDER_RUN_ON_START": "true"}))
	require.NoError(t, err)
	assert.Equal(t, 3, cfg.ReminderHourUTC)
	assert.True(t, cfg.ReminderRunOnStart)

	_, err = config.Load(env(map[string]string{"DATABASE_URL": validDB}))
	require.Error(t, err, "the API still requires JWT_SECRET")
}

func TestLoadWorkerRejectsBadReminderSettings(t *testing.T) {
	for _, vars := range []map[string]string{
		{"REMINDER_HOUR_UTC": "24"}, {"REMINDER_HOUR_UTC": "-1"}, {"REMINDER_HOUR_UTC": "x"}, {"REMINDER_RUN_ON_START": "maybe"},
	} {
		vars["DATABASE_URL"] = validDB
		_, err := config.LoadWorker(env(vars))
		require.Error(t, err, vars)
	}
}

func TestLoadS3(t *testing.T) {
	base := map[string]string{"DATABASE_URL": validDB, "JWT_SECRET": validSecret}
	_, err := config.Load(env(base))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "S3_ACCESS_KEY")

	base["S3_ACCESS_KEY"], base["S3_SECRET_KEY"] = "ak", "topsecretkey"
	base["S3_ENDPOINT"], base["S3_PUBLIC_ENDPOINT"] = "http://minio:9000/", "https://files.example.com"
	base["S3_BUCKET"] = "b"
	cfg, err := config.Load(env(base))
	require.NoError(t, err)
	assert.Equal(t, "http://minio:9000", cfg.S3Endpoint)
	assert.Equal(t, "https://files.example.com", cfg.S3PublicEndpoint)
	assert.Equal(t, "b", cfg.S3Bucket)

	base["S3_ENDPOINT"] = "minio:9000"
	_, err = config.Load(env(base))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "S3_ENDPOINT")
	assert.NotContains(t, err.Error(), "topsecretkey")
}

func TestLoadMailSettings(t *testing.T) {
	env := map[string]string{
		"DATABASE_URL": validDB, "JWT_SECRET": validSecret, "S3_ACCESS_KEY": "ak", "S3_SECRET_KEY": "sk",
		"SMTP_HOST": "smtp.example.com", "SMTP_PORT": "587", "SMTP_USERNAME": "u", "SMTP_PASSWORD": "p",
		"MAIL_FROM": "a@example.com", "APP_BASE_URL": "https://app.example.com/",
	}
	cfg, err := config.Load(func(k string) string { return env[k] })
	require.NoError(t, err)
	assert.Equal(t, "smtp.example.com", cfg.SMTPHost)
	assert.Equal(t, 587, cfg.SMTPPort)
	assert.Equal(t, "u", cfg.SMTPUsername)
	assert.Equal(t, "p", cfg.SMTPPassword)
	assert.Equal(t, "a@example.com", cfg.MailFrom)
	assert.Equal(t, "https://app.example.com", cfg.AppBaseURL)

	for k, v := range map[string]string{"SMTP_PORT": "abc", "MAIL_FROM": "nonsense", "APP_BASE_URL": "ftp://x"} {
		bad := map[string]string{"DATABASE_URL": validDB, "JWT_SECRET": validSecret, "S3_ACCESS_KEY": "ak", "S3_SECRET_KEY": "sk", k: v}
		_, err := config.Load(func(k string) string { return bad[k] })
		require.Error(t, err, k)
		assert.Contains(t, err.Error(), k)
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := config.Load(env(map[string]string{
		"DATABASE_URL":     validDB,
		"JWT_SECRET":       validSecret,
		"S3_ACCESS_KEY":    "ak",
		"S3_SECRET_KEY":    "sk",
		"COOKIE_SECURE":    "false",
		"HTTP_ADDR":        "127.0.0.1:9090",
		"LOG_LEVEL":        "debug",
		"LOG_FORMAT":       "TEXT",
		"SHUTDOWN_TIMEOUT": "3s",
	}))
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:9090", cfg.HTTPAddr)
	assert.Equal(t, slog.LevelDebug, cfg.LogLevel)
	assert.Equal(t, "text", cfg.LogFormat)
	assert.Equal(t, 3*time.Second, cfg.ShutdownTimeout)
	assert.False(t, cfg.CookieSecure)
}

func TestLoadFailsFast(t *testing.T) {
	base := func(extra map[string]string) map[string]string {
		m := map[string]string{"DATABASE_URL": validDB, "JWT_SECRET": validSecret, "S3_ACCESS_KEY": "ak", "S3_SECRET_KEY": "sk"}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	tests := []struct {
		name    string
		env     map[string]string
		wantErr []string
	}{
		{"missing DATABASE_URL", map[string]string{"JWT_SECRET": validSecret}, []string{"DATABASE_URL is required"}},
		{"non-postgres DATABASE_URL", base(map[string]string{"DATABASE_URL": "mysql://u:hunter2@h/db"}), []string{"DATABASE_URL must be"}},
		{"missing JWT_SECRET", map[string]string{"DATABASE_URL": validDB}, []string{"JWT_SECRET is required"}},
		{"short JWT_SECRET", base(map[string]string{"JWT_SECRET": "hunter2"}), []string{"JWT_SECRET"}},
		{"bad COOKIE_SECURE", base(map[string]string{"COOKIE_SECURE": "maybe"}), []string{"COOKIE_SECURE"}},
		{"bad LOG_LEVEL", base(map[string]string{"LOG_LEVEL": "loud"}), []string{"LOG_LEVEL"}},
		{"bad LOG_FORMAT", base(map[string]string{"LOG_FORMAT": "xml"}), []string{"LOG_FORMAT"}},
		{"bad SHUTDOWN_TIMEOUT", base(map[string]string{"SHUTDOWN_TIMEOUT": "soon"}), []string{"SHUTDOWN_TIMEOUT"}},
		{"non-positive SHUTDOWN_TIMEOUT", base(map[string]string{"SHUTDOWN_TIMEOUT": "0s"}), []string{"SHUTDOWN_TIMEOUT must be positive"}},
		{
			"reports every problem at once",
			map[string]string{"LOG_LEVEL": "loud", "SHUTDOWN_TIMEOUT": "soon"},
			[]string{"DATABASE_URL is required", "JWT_SECRET", "LOG_LEVEL", "SHUTDOWN_TIMEOUT"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := config.Load(env(tc.env))
			require.Error(t, err)
			for _, want := range tc.wantErr {
				assert.Contains(t, err.Error(), want)
			}
			assert.NotContains(t, err.Error(), "hunter2", "secrets must not appear in config errors")
		})
	}
}
