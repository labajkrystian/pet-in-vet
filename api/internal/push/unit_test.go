package push

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// memStore is an in-memory Store.
type memStore struct {
	mu      sync.Mutex
	devices []Device
}

func (m *memStore) Upsert(_ context.Context, userID uuid.UUID, platform, token string) (Device, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.devices {
		if m.devices[i].Token == token {
			m.devices[i].UserID, m.devices[i].Platform = userID, platform
			return m.devices[i], nil
		}
	}
	d := Device{ID: uuid.New(), UserID: userID, Platform: platform, Token: token}
	m.devices = append(m.devices, d)
	return d, nil
}

func (m *memStore) DeleteForUser(_ context.Context, userID, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, d := range m.devices {
		if d.ID == id && d.UserID == userID {
			m.devices = append(m.devices[:i], m.devices[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

func (m *memStore) ListByUser(_ context.Context, userID uuid.UUID) ([]Device, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Device
	for _, d := range m.devices {
		if d.UserID == userID {
			out = append(out, d)
		}
	}
	return out, nil
}

func (m *memStore) Delete(_ context.Context, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, d := range m.devices {
		if d.ID == id {
			m.devices = append(m.devices[:i], m.devices[i+1:]...)
			return nil
		}
	}
	return nil
}

// funcSender decides per token what happens.
type funcSender func(d Device) error

func (f funcSender) Send(_ context.Context, d Device, _ Message) error { return f(d) }

func TestServiceRegisterValidation(t *testing.T) {
	svc := NewService(&memStore{}, nil, nil)
	for name, tc := range map[string]struct{ platform, token, field string }{
		"bad platform": {"web", "abc", "platform"},
		"empty token":  {"ios", "  ", "token"},
		"long token":   {"android", strings.Repeat("x", MaxTokenLen+1), "token"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := svc.Register(context.Background(), uuid.New(), tc.platform, tc.token)
			var ve *ValidationError
			require.ErrorAs(t, err, &ve)
			assert.Equal(t, tc.field, ve.Fields[0].Field)
		})
	}
	d, err := svc.Register(context.Background(), uuid.New(), "ios", " tok ")
	require.NoError(t, err)
	assert.Equal(t, "tok", d.Token)
}

func TestNotifyRemovesInvalidTokens(t *testing.T) {
	store := &memStore{}
	user := uuid.New()
	ctx := context.Background()
	for _, tok := range []string{"good", "dead", "flaky", "other-platform"} {
		platform := PlatformAndroid
		if tok == "other-platform" {
			platform = PlatformIOS
		}
		_, err := store.Upsert(ctx, user, platform, tok)
		require.NoError(t, err)
	}
	var sent []string
	sender := funcSender(func(d Device) error {
		switch d.Token {
		case "dead":
			return ErrInvalidToken
		case "flaky":
			return errors.New("timeout")
		case "other-platform":
			return ErrNotConfigured
		}
		sent = append(sent, d.Token)
		return nil
	})

	err := NewService(store, sender, nil).Notify(ctx, user, Message{Title: "t", Body: "b"})
	require.Error(t, err, "a transient failure is reported")
	assert.Equal(t, []string{"good"}, sent)

	left, _ := store.ListByUser(ctx, user)
	var tokens []string
	for _, d := range left {
		tokens = append(tokens, d.Token)
	}
	assert.ElementsMatch(t, []string{"good", "flaky", "other-platform"}, tokens, "only the invalid token is removed")
}

func TestNotifyWithoutSenderDoesNothing(t *testing.T) {
	require.NoError(t, NewService(&memStore{}, nil, nil).Notify(context.Background(), uuid.New(), Message{}))
}

func TestRouterByPlatform(t *testing.T) {
	var got string
	mk := func(name string) Sender {
		return funcSender(func(Device) error { got = name; return nil })
	}
	r := Router{IOS: mk("apns"), Android: mk("fcm")}
	require.NoError(t, r.Send(context.Background(), Device{Platform: PlatformIOS}, Message{}))
	assert.Equal(t, "apns", got)
	require.NoError(t, r.Send(context.Background(), Device{Platform: PlatformAndroid}, Message{}))
	assert.Equal(t, "fcm", got)
	assert.ErrorIs(t, Router{}.Send(context.Background(), Device{Platform: PlatformIOS}, Message{}), ErrNotConfigured)
}

func rsaPEM(t *testing.T) string {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}))
}

func TestFCMSend(t *testing.T) {
	var tokenCalls int
	var sendBody map[string]any
	var sendStatus = http.StatusOK
	var sendResponse = `{}`
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		tokenCalls++
		require.NoError(t, r.ParseForm())
		assert.Equal(t, "urn:ietf:params:oauth:grant-type:jwt-bearer", r.PostForm.Get("grant_type"))
		claims := jwt.MapClaims{}
		_, _, err := jwt.NewParser().ParseUnverified(r.PostForm.Get("assertion"), claims)
		require.NoError(t, err)
		assert.Equal(t, "sa@example.iam", claims["iss"])
		assert.Equal(t, fcmScope, claims["scope"])
		_, _ = io.WriteString(w, `{"access_token":"at-1","expires_in":3600}`)
	})
	mux.HandleFunc("/v1/projects/proj/messages:send", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer at-1", r.Header.Get("Authorization"))
		require.NoError(t, json.NewDecoder(r.Body).Decode(&sendBody))
		w.WriteHeader(sendStatus)
		_, _ = io.WriteString(w, sendResponse)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	creds, err := json.Marshal(map[string]string{
		"client_email": "sa@example.iam", "private_key": rsaPEM(t), "token_uri": srv.URL + "/token", "project_id": "proj",
	})
	require.NoError(t, err)
	f, err := NewFCM(FCMConfig{CredentialsJSON: string(creds), Endpoint: srv.URL})
	require.NoError(t, err)

	ctx := context.Background()
	dev := Device{Platform: PlatformAndroid, Token: "device-token"}
	require.NoError(t, f.Send(ctx, dev, Message{Title: "Rex: vaccination", Body: "is due today"}))
	msg := sendBody["message"].(map[string]any)
	assert.Equal(t, "device-token", msg["token"])
	assert.Equal(t, map[string]any{"title": "Rex: vaccination", "body": "is due today"}, msg["notification"])
	assert.NotContains(t, msg, "data", "no pet, no data payload")

	require.NoError(t, f.Send(ctx, dev, Message{Title: "t", Body: "b", PetID: "pet-1"}))
	msg = sendBody["message"].(map[string]any)
	assert.Equal(t, map[string]any{"petId": "pet-1"}, msg["data"], "the tap handler reads the pet from data")
	assert.Equal(t, 1, tokenCalls, "the access token is cached")

	sendStatus, sendResponse = http.StatusNotFound,
		`{"error":{"code":404,"status":"NOT_FOUND","details":[{"errorCode":"UNREGISTERED"}]}}`
	assert.ErrorIs(t, f.Send(ctx, dev, Message{}), ErrInvalidToken)

	sendStatus, sendResponse = http.StatusBadRequest, `{"error":{"code":400,"status":"INVALID_ARGUMENT"}}`
	assert.ErrorIs(t, f.Send(ctx, dev, Message{}), ErrInvalidToken)

	sendStatus, sendResponse = http.StatusServiceUnavailable, `{"error":{"status":"UNAVAILABLE"}}`
	err = f.Send(ctx, dev, Message{})
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrInvalidToken, "a server error keeps the device")
}

func TestNewFCMRejectsBadCredentialsWithoutLeakingThem(t *testing.T) {
	_, err := NewFCM(FCMConfig{CredentialsJSON: `{"private_key":"SECRET-KEY-MATERIAL"}`})
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "SECRET")
	_, err = NewFCM(FCMConfig{CredentialsJSON: "not json"})
	require.Error(t, err)
}

func ecPEM(t *testing.T) string {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(k)
	require.NoError(t, err)
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func TestAPNsSend(t *testing.T) {
	status := http.StatusOK
	reason := ""
	var path, topic, pushType string
	var body map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, topic, pushType, auth = r.URL.Path, r.Header.Get("apns-topic"), r.Header.Get("apns-push-type"), r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(status)
		if reason != "" {
			_, _ = io.WriteString(w, `{"reason":"`+reason+`"}`)
		}
	}))
	defer srv.Close()

	a, err := NewAPNs(APNsConfig{PrivateKeyPEM: strings.ReplaceAll(ecPEM(t), "\n", `\n`), KeyID: "KEY123", TeamID: "TEAM123",
		Topic: "app.petinvet", Endpoint: srv.URL})
	require.NoError(t, err)

	ctx := context.Background()
	dev := Device{Platform: PlatformIOS, Token: "abcdef0123"}
	require.NoError(t, a.Send(ctx, dev, Message{Title: "Rex: vaccination", Body: "is due today"}))
	assert.Equal(t, "/3/device/abcdef0123", path)
	assert.Equal(t, "app.petinvet", topic)
	assert.Equal(t, "alert", pushType)
	require.True(t, strings.HasPrefix(auth, "bearer "))
	claims := jwt.MapClaims{}
	parsed, _, err := jwt.NewParser().ParseUnverified(strings.TrimPrefix(auth, "bearer "), claims)
	require.NoError(t, err)
	assert.Equal(t, "KEY123", parsed.Header["kid"])
	assert.Equal(t, "TEAM123", claims["iss"])
	aps := body["aps"].(map[string]any)
	assert.Equal(t, map[string]any{"title": "Rex: vaccination", "body": "is due today"}, aps["alert"])
	assert.NotContains(t, body, "petId")

	require.NoError(t, a.Send(ctx, dev, Message{Title: "t", Body: "b", PetID: "pet-1"}))
	assert.Equal(t, "pet-1", body["petId"], "the tap handler reads the pet from the custom key")

	for _, tc := range []struct {
		status  int
		reason  string
		invalid bool
	}{
		{http.StatusBadRequest, "BadDeviceToken", true},
		{http.StatusGone, "Unregistered", true},
		{http.StatusBadRequest, "DeviceTokenNotForTopic", true},
		{http.StatusForbidden, "InvalidProviderToken", false},
		{http.StatusServiceUnavailable, "ServiceUnavailable", false},
	} {
		status, reason = tc.status, tc.reason
		err := a.Send(ctx, dev, Message{})
		require.Error(t, err, tc.reason)
		assert.Equal(t, tc.invalid, errors.Is(err, ErrInvalidToken), tc.reason)
	}
}

func TestNewAPNsValidation(t *testing.T) {
	_, err := NewAPNs(APNsConfig{PrivateKeyPEM: "garbage", KeyID: "k", TeamID: "t", Topic: "x"})
	require.Error(t, err)
	_, err = NewAPNs(APNsConfig{PrivateKeyPEM: ecPEM(t)})
	require.Error(t, err)
	a, err := NewAPNs(APNsConfig{PrivateKeyPEM: ecPEM(t), KeyID: "k", TeamID: "t", Topic: "x", Sandbox: true})
	require.NoError(t, err)
	assert.Equal(t, apnsSandbox, a.endpoint)
}
