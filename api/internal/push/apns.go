package push

import (
	"bytes"
	"context"
	"crypto/ecdsa"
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
	apnsProduction = "https://api.push.apple.com"
	apnsSandbox    = "https://api.sandbox.push.apple.com"
	// Apple wants the provider token refreshed at most every 60 minutes and at least every 20.
	apnsTokenTTL = 50 * time.Minute
)

// APNsConfig configures the Apple Push Notification service client (token based authentication).
type APNsConfig struct {
	// PrivateKeyPEM is the content of the .p8 key. Literal "\n" sequences are accepted for env vars.
	PrivateKeyPEM string
	KeyID         string
	TeamID        string
	// Topic is the app bundle ID.
	Topic string
	// Sandbox sends to the development APNs host.
	Sandbox bool
	// Endpoint overrides the APNs host (tests).
	Endpoint string
	// HTTPClient overrides the default client (tests). The default speaks HTTP/2 as APNs requires.
	HTTPClient *http.Client
}

// APNs sends pushes to iOS devices.
type APNs struct {
	key      *ecdsa.PrivateKey
	keyID    string
	teamID   string
	topic    string
	endpoint string
	hc       *http.Client

	mu     sync.Mutex
	bearer string
	issued time.Time
}

// NewAPNs parses the signing key. The error never contains the key.
func NewAPNs(cfg APNsConfig) (*APNs, error) {
	pemText := strings.ReplaceAll(cfg.PrivateKeyPEM, `\n`, "\n")
	key, err := jwt.ParseECPrivateKeyFromPEM([]byte(pemText))
	if err != nil {
		return nil, errors.New("push: APNs private key is not a valid PEM EC key")
	}
	if cfg.KeyID == "" || cfg.TeamID == "" || cfg.Topic == "" {
		return nil, errors.New("push: APNs key id, team id and topic are required")
	}
	a := &APNs{key: key, keyID: cfg.KeyID, teamID: cfg.TeamID, topic: cfg.Topic,
		endpoint: strings.TrimRight(cfg.Endpoint, "/"), hc: cfg.HTTPClient}
	if a.endpoint == "" {
		a.endpoint = apnsProduction
		if cfg.Sandbox {
			a.endpoint = apnsSandbox
		}
	}
	if a.hc == nil {
		// net/http negotiates HTTP/2 over TLS by itself.
		a.hc = &http.Client{Timeout: 15 * time.Second}
	}
	return a, nil
}

func (a *APNs) providerToken() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.bearer != "" && time.Since(a.issued) < apnsTokenTTL {
		return a.bearer, nil
	}
	now := time.Now()
	t := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{"iss": a.teamID, "iat": now.Unix()})
	t.Header["kid"] = a.keyID
	signed, err := t.SignedString(a.key)
	if err != nil {
		return "", fmt.Errorf("push: sign APNs token: %w", err)
	}
	a.bearer, a.issued = signed, now
	return signed, nil
}

// Send delivers m to an iOS device.
func (a *APNs) Send(ctx context.Context, d Device, m Message) error {
	bearer, err := a.providerToken()
	if err != nil {
		return err
	}
	doc := map[string]any{"aps": map[string]any{
		"alert": map[string]string{"title": m.Title, "body": m.Body},
		"sound": "default",
	}}
	if m.PetID != "" {
		doc["petId"] = m.PetID
	}
	payload, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		a.endpoint+"/3/device/"+url.PathEscape(d.Token), bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "bearer "+bearer)
	req.Header.Set("apns-topic", a.topic)
	req.Header.Set("apns-push-type", "alert")
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.hc.Do(req)
	if err != nil {
		return fmt.Errorf("push: APNs request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	var e struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(body, &e)
	if resp.StatusCode == http.StatusGone { // 410: the token is no longer active for the topic
		return ErrInvalidToken
	}
	switch e.Reason {
	case "BadDeviceToken", "Unregistered", "DeviceTokenNotForTopic":
		return ErrInvalidToken
	}
	return fmt.Errorf("push: APNs returned %d %s", resp.StatusCode, e.Reason)
}

// Router sends each message through the sender of the device's platform.
type Router struct {
	IOS     Sender // nil when APNs is not configured
	Android Sender // nil when FCM is not configured
}

// Send implements Sender.
func (r Router) Send(ctx context.Context, d Device, m Message) error {
	var s Sender
	switch d.Platform {
	case PlatformIOS:
		s = r.IOS
	case PlatformAndroid:
		s = r.Android
	}
	if s == nil {
		return ErrNotConfigured
	}
	return s.Send(ctx, d, m)
}
