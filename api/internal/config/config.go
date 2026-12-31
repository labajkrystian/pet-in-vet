// Package config loads the API configuration from environment variables.
// Load fails fast: every problem is reported at once and the process must not start.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Config is the runtime configuration of cmd/server.
type Config struct {
	HTTPAddr        string
	DatabaseURL     string
	LogLevel        slog.Level
	LogFormat       string // "json" or "text"
	ShutdownTimeout time.Duration
	// JWTSecret signs access tokens (HS256). At least MinJWTSecretLen characters.
	JWTSecret string
	// CookieSecure sets the Secure flag on the refresh cookie. Defaults to true.
	CookieSecure bool
	// SMTP settings for transactional email. Defaults match the local Mailpit.
	SMTPHost     string
	SMTPPort     int
	SMTPUsername string
	SMTPPassword string
	MailFrom     string
	// AppBaseURL is the web app origin used in email links (no trailing slash).
	AppBaseURL string
	// ReminderHourUTC is the hour (0-23, UTC) the worker runs its daily reminder job.
	ReminderHourUTC int
	// ReminderRunOnStart makes the worker also run the job once at startup.
	ReminderRunOnStart bool
	// S3 settings for document storage (MinIO locally). S3PublicEndpoint is the address clients reach, used in
	// presigned URLs; it defaults to S3Endpoint.
	S3Endpoint       string
	S3PublicEndpoint string
	S3Region         string
	S3Bucket         string
	S3AccessKey      string
	S3SecretKey      string
	// Push providers (BR-29). Each is optional: a platform without credentials gets no push.
	// FCMCredentialsJSON is a Firebase service account key; FCMProjectID overrides its project_id.
	FCMCredentialsJSON string
	FCMProjectID       string
	// APNs token auth: the .p8 key (PEM), its key ID, the team ID and the app bundle ID (topic).
	APNsPrivateKey string
	APNsKeyID      string
	APNsTeamID     string
	APNsTopic      string
	// APNsSandbox sends to the development APNs host.
	APNsSandbox bool
}

// MinJWTSecretLen is the shortest accepted JWT_SECRET.
const MinJWTSecretLen = 32

// Defaults for optional settings.
const (
	DefaultHTTPAddr        = ":8080"
	DefaultLogFormat       = "json"
	DefaultShutdownTimeout = 15 * time.Second
)

// Load reads the configuration through getenv (os.Getenv in production).
// It returns an error listing every missing or invalid variable.
func Load(getenv func(string) string) (Config, error) { return load(getenv, true) }

// LoadWorker reads the configuration of cmd/worker: Load without the API-only JWT_SECRET.
func LoadWorker(getenv func(string) string) (Config, error) { return load(getenv, false) }

func load(getenv func(string) string, requireJWT bool) (Config, error) {
	cfg := Config{
		HTTPAddr:        DefaultHTTPAddr,
		LogLevel:        slog.LevelInfo,
		LogFormat:       DefaultLogFormat,
		ShutdownTimeout: DefaultShutdownTimeout,
		CookieSecure:    true,
		SMTPHost:        "localhost",
		SMTPPort:        1025,
		MailFrom:        "petInVet <no-reply@petinvet.local>",
		AppBaseURL:      "http://localhost:4200",
		ReminderHourUTC: 7,
		S3Endpoint:      "http://localhost:9000",
		S3Region:        "us-east-1",
		S3Bucket:        "petinvet-documents",
	}
	var errs []error

	if v := strings.TrimSpace(getenv("HTTP_ADDR")); v != "" {
		cfg.HTTPAddr = v
	}

	cfg.DatabaseURL = strings.TrimSpace(getenv("DATABASE_URL"))
	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	} else if u, err := url.Parse(cfg.DatabaseURL); err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		// Never echo the value: it contains the database password.
		errs = append(errs, errors.New("DATABASE_URL must be a postgres:// or postgresql:// URL"))
	}

	// Never echo the secret in errors.
	cfg.JWTSecret = strings.TrimSpace(getenv("JWT_SECRET"))
	if requireJWT && len(cfg.JWTSecret) < MinJWTSecretLen {
		errs = append(errs, fmt.Errorf("JWT_SECRET is required and must be at least %d characters", MinJWTSecretLen))
	}

	if v := strings.ToLower(strings.TrimSpace(getenv("COOKIE_SECURE"))); v != "" {
		switch v {
		case "true", "1":
			cfg.CookieSecure = true
		case "false", "0":
			cfg.CookieSecure = false
		default:
			errs = append(errs, errors.New("COOKIE_SECURE must be true or false"))
		}
	}

	if v := strings.TrimSpace(getenv("SMTP_HOST")); v != "" {
		cfg.SMTPHost = v
	}
	if v := strings.TrimSpace(getenv("SMTP_PORT")); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil || p < 1 || p > 65535 {
			errs = append(errs, errors.New("SMTP_PORT must be a port number"))
		} else {
			cfg.SMTPPort = p
		}
	}
	cfg.SMTPUsername = strings.TrimSpace(getenv("SMTP_USERNAME"))
	cfg.SMTPPassword = getenv("SMTP_PASSWORD") // never echoed in errors
	if v := strings.TrimSpace(getenv("MAIL_FROM")); v != "" {
		cfg.MailFrom = v
	}
	if _, err := mail.ParseAddress(cfg.MailFrom); err != nil {
		errs = append(errs, errors.New(`MAIL_FROM must be an email address like "Name <a@example.com>"`))
	}
	if v := strings.TrimRight(strings.TrimSpace(getenv("APP_BASE_URL")), "/"); v != "" {
		cfg.AppBaseURL = v
	}
	if u, err := url.Parse(cfg.AppBaseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, errors.New("APP_BASE_URL must be an http:// or https:// URL"))
	}

	if v := strings.TrimSpace(getenv("REMINDER_HOUR_UTC")); v != "" {
		h, err := strconv.Atoi(v)
		if err != nil || h < 0 || h > 23 {
			errs = append(errs, errors.New("REMINDER_HOUR_UTC must be a whole hour from 0 to 23"))
		} else {
			cfg.ReminderHourUTC = h
		}
	}
	if v := strings.ToLower(strings.TrimSpace(getenv("REMINDER_RUN_ON_START"))); v != "" {
		switch v {
		case "true", "1":
			cfg.ReminderRunOnStart = true
		case "false", "0":
		default:
			errs = append(errs, errors.New("REMINDER_RUN_ON_START must be true or false"))
		}
	}

	if v := strings.TrimRight(strings.TrimSpace(getenv("S3_ENDPOINT")), "/"); v != "" {
		cfg.S3Endpoint = v
	}
	cfg.S3PublicEndpoint = strings.TrimRight(strings.TrimSpace(getenv("S3_PUBLIC_ENDPOINT")), "/")
	if cfg.S3PublicEndpoint == "" {
		cfg.S3PublicEndpoint = cfg.S3Endpoint
	}
	for _, ep := range []struct{ name, val string }{{"S3_ENDPOINT", cfg.S3Endpoint}, {"S3_PUBLIC_ENDPOINT", cfg.S3PublicEndpoint}} {
		if u, err := url.Parse(ep.val); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, fmt.Errorf("%s must be an http:// or https:// URL", ep.name))
		}
	}
	if v := strings.TrimSpace(getenv("S3_REGION")); v != "" {
		cfg.S3Region = v
	}
	if v := strings.TrimSpace(getenv("S3_BUCKET")); v != "" {
		cfg.S3Bucket = v
	}
	// Never echo the keys in errors.
	cfg.S3AccessKey = strings.TrimSpace(getenv("S3_ACCESS_KEY"))
	cfg.S3SecretKey = strings.TrimSpace(getenv("S3_SECRET_KEY"))
	if requireJWT && (cfg.S3AccessKey == "" || cfg.S3SecretKey == "") {
		errs = append(errs, errors.New("S3_ACCESS_KEY and S3_SECRET_KEY are required"))
	}

	// Never echo the push credentials in errors.
	cfg.FCMCredentialsJSON = strings.TrimSpace(getenv("FCM_CREDENTIALS_JSON"))
	cfg.FCMProjectID = strings.TrimSpace(getenv("FCM_PROJECT_ID"))
	cfg.APNsPrivateKey = strings.TrimSpace(getenv("APNS_PRIVATE_KEY"))
	cfg.APNsKeyID = strings.TrimSpace(getenv("APNS_KEY_ID"))
	cfg.APNsTeamID = strings.TrimSpace(getenv("APNS_TEAM_ID"))
	cfg.APNsTopic = strings.TrimSpace(getenv("APNS_TOPIC"))
	if cfg.APNsPrivateKey != "" || cfg.APNsKeyID != "" || cfg.APNsTeamID != "" || cfg.APNsTopic != "" {
		if cfg.APNsPrivateKey == "" || cfg.APNsKeyID == "" || cfg.APNsTeamID == "" || cfg.APNsTopic == "" {
			errs = append(errs, errors.New("APNS_PRIVATE_KEY, APNS_KEY_ID, APNS_TEAM_ID and APNS_TOPIC must be set together"))
		}
	}
	if v := strings.ToLower(strings.TrimSpace(getenv("APNS_SANDBOX"))); v != "" {
		switch v {
		case "true", "1":
			cfg.APNsSandbox = true
		case "false", "0":
		default:
			errs = append(errs, errors.New("APNS_SANDBOX must be true or false"))
		}
	}

	if v := strings.TrimSpace(getenv("LOG_LEVEL")); v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(v)); err != nil {
			errs = append(errs, fmt.Errorf("LOG_LEVEL %q is invalid: use debug, info, warn or error", v))
		}
	}

	if v := strings.ToLower(strings.TrimSpace(getenv("LOG_FORMAT"))); v != "" {
		if v != "json" && v != "text" {
			errs = append(errs, fmt.Errorf("LOG_FORMAT %q is invalid: use json or text", v))
		} else {
			cfg.LogFormat = v
		}
	}

	if v := strings.TrimSpace(getenv("SHUTDOWN_TIMEOUT")); v != "" {
		d, err := time.ParseDuration(v)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("SHUTDOWN_TIMEOUT %q is not a duration like 15s", v))
		case d <= 0:
			errs = append(errs, fmt.Errorf("SHUTDOWN_TIMEOUT must be positive, got %s", v))
		default:
			cfg.ShutdownTimeout = d
		}
	}

	if len(errs) > 0 {
		return Config{}, fmt.Errorf("invalid configuration: %w", errors.Join(errs...))
	}
	return cfg, nil
}
