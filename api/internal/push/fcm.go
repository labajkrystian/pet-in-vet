package push

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	fcmScope    = "https://www.googleapis.com/auth/firebase.messaging"
	fcmEndpoint = "https://fcm.googleapis.com"
	maxResponse = 1 << 16
)

// FCMConfig configures the Firebase Cloud Messaging (HTTP v1) client.
type FCMConfig struct {
	// CredentialsJSON is the content of a Firebase service account key file.
	CredentialsJSON string
	// ProjectID overrides the project_id of the credentials.
	ProjectID string
	// Endpoint overrides https://fcm.googleapis.com (tests).
	Endpoint string
	// HTTPClient overrides the default client (tests).
	HTTPClient *http.Client
}

// FCM sends pushes to Android devices.
type FCM struct {
	projectID string
	email     string
	key       *rsa.PrivateKey
	tokenURI  string
	endpoint  string
	hc        *http.Client

	mu      sync.Mutex
	access  string
	expires time.Time
}

// NewFCM parses the service account credentials. The error never contains the key.
func NewFCM(cfg FCMConfig) (*FCM, error) {
	var sa struct {
		ProjectID   string `json:"project_id"`
		ClientEmail string `json:"client_email"`
		PrivateKey  string `json:"private_key"`
		TokenURI    string `json:"token_uri"`
	}
	if err := json.Unmarshal([]byte(cfg.CredentialsJSON), &sa); err != nil {
		return nil, errors.New("push: FCM credentials are not valid JSON")
	}
	key, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(sa.PrivateKey))
	if err != nil {
		return nil, errors.New("push: FCM credentials have no valid private_key")
	}
	if sa.ClientEmail == "" {
		return nil, errors.New("push: FCM credentials have no client_email")
	}
	if sa.TokenURI == "" {
		sa.TokenURI = "https://oauth2.googleapis.com/token"
	}
	project := cfg.ProjectID
	if project == "" {
		project = sa.ProjectID
	}
	if project == "" {
		return nil, errors.New("push: FCM project id is missing")
	}
	f := &FCM{projectID: project, email: sa.ClientEmail, key: key, tokenURI: sa.TokenURI,
		endpoint: strings.TrimRight(cfg.Endpoint, "/"), hc: cfg.HTTPClient}
	if f.endpoint == "" {
		f.endpoint = fcmEndpoint
	}
	if f.hc == nil {
		f.hc = &http.Client{Timeout: 15 * time.Second}
	}
	return f, nil
}

func (f *FCM) accessToken(ctx context.Context, force bool) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !force && f.access != "" && time.Now().Before(f.expires.Add(-time.Minute)) {
		return f.access, nil
	}
	now := time.Now()
	assertion, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": f.email, "scope": fcmScope, "aud": f.tokenURI, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}).SignedString(f.key)
	if err != nil {
		return "", fmt.Errorf("push: sign FCM assertion: %w", err)
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.tokenURI, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := f.hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("push: FCM token request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("push: FCM token request returned %d", resp.StatusCode)
	}
	var tr struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &tr); err != nil || tr.AccessToken == "" {
		return "", errors.New("push: FCM token response is invalid")
	}
	f.access = tr.AccessToken
	f.expires = now.Add(time.Duration(tr.ExpiresIn) * time.Second)
	return f.access, nil
}

// Send delivers m to an Android device.
func (f *FCM) Send(ctx context.Context, d Device, m Message) error {
	msg := map[string]any{
		"token":        d.Token,
		"notification": map[string]string{"title": m.Title, "body": m.Body},
	}
	if m.PetID != "" {
		msg["data"] = map[string]string{"petId": m.PetID}
	}
	payload, err := json.Marshal(map[string]any{"message": msg})
	if err != nil {
		return err
	}
	for attempt := 0; ; attempt++ {
		tok, err := f.accessToken(ctx, attempt > 0)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			fmt.Sprintf("%s/v1/projects/%s/messages:send", f.endpoint, url.PathEscape(f.projectID)), bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		resp, err := f.hc.Do(req)
		if err != nil {
			return fmt.Errorf("push: FCM request: %w", err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
		_ = resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusOK:
			return nil
		case resp.StatusCode == http.StatusUnauthorized && attempt == 0:
			continue // the cached access token may have been revoked: get a new one once
		case fcmInvalidToken(resp.StatusCode, body):
			return ErrInvalidToken
		default:
			return fmt.Errorf("push: FCM returned %d", resp.StatusCode)
		}
	}
}

// fcmInvalidToken tells whether an FCM error response means the device token is gone for good.
// UNREGISTERED (404) and INVALID_ARGUMENT (400, the token is the only input we do not control) both qualify.
func fcmInvalidToken(status int, body []byte) bool {
	var e struct {
		Error struct {
			Status  string `json:"status"`
			Details []struct {
				ErrorCode string `json:"errorCode"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	for _, d := range e.Error.Details {
		if d.ErrorCode == "UNREGISTERED" {
			return true
		}
	}
	switch status {
	case http.StatusNotFound:
		return e.Error.Status == "NOT_FOUND" || e.Error.Status == "UNREGISTERED"
	case http.StatusBadRequest:
		return e.Error.Status == "INVALID_ARGUMENT"
	}
	return false
}
