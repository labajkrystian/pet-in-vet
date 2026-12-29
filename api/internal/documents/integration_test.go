package documents_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
	"github.com/labajkrystian/pet-in-vet/api/internal/dbtest"
	"github.com/labajkrystian/pet-in-vet/api/internal/documents"
	"github.com/labajkrystian/pet-in-vet/api/internal/httpserver"
	"github.com/labajkrystian/pet-in-vet/api/internal/pets"
	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
	"github.com/labajkrystian/pet-in-vet/api/internal/storage"
	"github.com/labajkrystian/pet-in-vet/api/internal/timeline"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

const (
	secret    = "0123456789abcdef0123456789abcdef"
	minioUser = "petinvet"
	minioPass = "petinvet-secret"
	bucket    = "petinvet-documents"
	// Same image as docker-compose.yml.
	minioImage = "pgsty/minio:RELEASE.2026-08-04T00-00-00Z"
)

var (
	minioOnce sync.Once
	minioURL  string
	minioErr  error
)

// minioEndpoint starts one MinIO container per test binary (removed by the testcontainers reaper).
func minioEndpoint(t *testing.T) string {
	t.Helper()
	minioOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
			Started: true,
			ContainerRequest: testcontainers.ContainerRequest{
				Image:        minioImage,
				Cmd:          []string{"server", "/data"},
				Env:          map[string]string{"MINIO_ROOT_USER": minioUser, "MINIO_ROOT_PASSWORD": minioPass},
				ExposedPorts: []string{"9000/tcp"},
				WaitingFor:   wait.ForHTTP("/minio/health/live").WithPort("9000/tcp").WithStartupTimeout(2 * time.Minute),
			},
		})
		if err != nil {
			minioErr = err
			return
		}
		host, err := c.Host(ctx)
		if err != nil {
			minioErr = err
			return
		}
		port, err := c.MappedPort(ctx, "9000/tcp")
		if err != nil {
			minioErr = err
			return
		}
		minioURL = "http://" + host + ":" + port.Port()
		minioErr = storage.New(storage.Config{Endpoint: minioURL, Region: "us-east-1", Bucket: bucket, AccessKey: minioUser, SecretKey: minioPass}).EnsureBucket(ctx)
	})
	require.NoError(t, minioErr)
	return minioURL
}

type env struct {
	srv  *httptest.Server
	pool *pgxpool.Pool
	tok  *auth.Tokens
}

type user struct {
	id    uuid.UUID
	token string
}

type reply struct {
	status int
	body   map[string]any
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.NewMigratedPool(t)
	tokens := auth.NewTokens(secret)
	petsSvc := pets.NewService(pets.NewPgStore(pool))
	st := storage.New(storage.Config{Endpoint: minioEndpoint(t), Region: "us-east-1", Bucket: bucket, AccessKey: minioUser, SecretKey: minioPass})
	dh := documents.NewHandler(documents.NewService(documents.NewPgStore(pool), st), petsSvc, tokens)
	th := timeline.NewHandler(timeline.NewService(timeline.NewPgStore(pool)), petsSvc, tokens)
	srv := httptest.NewServer(httpserver.NewRouter(slog.New(slog.DiscardHandler), httpserver.WithRoutes(dh.Routes), httpserver.WithRoutes(th.Routes)))
	t.Cleanup(srv.Close)
	return &env{srv: srv, pool: pool, tok: tokens}
}

func (e *env) newUser(t *testing.T) user {
	t.Helper()
	u, err := repository.New(e.pool).CreateUser(context.Background(), repository.CreateUserParams{
		Email: uuid.NewString() + "@example.com", PasswordHash: "x", DisplayName: "T",
	})
	require.NoError(t, err)
	token, err := e.tok.Issue(u.ID)
	require.NoError(t, err)
	return user{id: u.ID, token: token}
}

func (e *env) pet(t *testing.T, owner user, members map[user]string) string {
	t.Helper()
	ctx := context.Background()
	var id string
	require.NoError(t, e.pool.QueryRow(ctx,
		`INSERT INTO pets (name, species, created_by, updated_by) VALUES ('Rex', 'dog', $1, $1) RETURNING id::text`, owner.id).Scan(&id))
	add := func(u user, role string) {
		_, err := e.pool.Exec(ctx, `INSERT INTO pet_members (pet_id, user_id, role, created_by, updated_by) VALUES ($1, $2, $3, $4, $4)`, id, u.id, role, owner.id)
		require.NoError(t, err)
	}
	add(owner, "owner")
	for u, role := range members {
		add(u, role)
	}
	return id
}

func (e *env) do(t *testing.T, method, path, token string, body any) reply {
	t.Helper()
	var rd bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&rd).Encode(body))
	}
	req, err := http.NewRequest(method, e.srv.URL+path, &rd)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	out := reply{status: resp.StatusCode}
	_ = json.NewDecoder(resp.Body).Decode(&out.body)
	return out
}

// upload asks for an upload URL and PUTs data to storage like a client would. It returns the document ID.
func (e *env) upload(t *testing.T, u user, petID, contentType string, data []byte) string {
	t.Helper()
	r := e.do(t, http.MethodPost, "/api/v1/pets/"+petID+"/documents/upload-url", u.token,
		map[string]any{"filename": "lab.pdf", "contentType": contentType, "sizeBytes": len(data)})
	require.Equal(t, http.StatusOK, r.status, r.body)
	status := put(t, r.body, data)
	require.Equal(t, http.StatusOK, status)
	return r.body["documentId"].(string)
}

func put(t *testing.T, signed map[string]any, data []byte) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, signed["uploadUrl"].(string), bytes.NewReader(data))
	require.NoError(t, err)
	for k, v := range signed["headers"].(map[string]any) {
		if k != "Content-Length" { // net/http sets it from the body
			req.Header.Set(k, v.(string))
		}
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	return resp.StatusCode
}

func confirmBody(docID string, size int, extra map[string]any) map[string]any {
	b := map[string]any{"documentId": docID, "filename": "lab.pdf", "contentType": "application/pdf", "sizeBytes": size, "kind": "lab"}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

func TestUploadConfirmDownloadAgainstMinIO(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, nil)
	base := "/api/v1/pets/" + petID + "/documents"
	data := []byte("%PDF-1.4 hello vet")

	docID := e.upload(t, alice, petID, "application/pdf", data)
	r := e.do(t, http.MethodPost, base, alice.token, confirmBody(docID, len(data), nil))
	require.Equal(t, http.StatusCreated, r.status, r.body)
	assert.Equal(t, docID, r.body["id"])
	assert.Equal(t, "lab", r.body["kind"])
	assert.Equal(t, alice.id.String(), r.body["createdBy"])
	assert.NotContains(t, r.body, "storageKey")

	r = e.do(t, http.MethodGet, base, alice.token, nil)
	require.Equal(t, http.StatusOK, r.status)
	assert.Len(t, r.body["items"], 1)

	r = e.do(t, http.MethodGet, base+"/"+docID+"/download-url", alice.token, nil)
	require.Equal(t, http.StatusOK, r.status, r.body)
	dl := r.body["url"].(string)
	u, err := url.Parse(dl)
	require.NoError(t, err)
	assert.Equal(t, "300", u.Query().Get("X-Amz-Expires"), "downloads expire after 5 minutes (BR-23)")
	exp, err := time.Parse(time.RFC3339, r.body["expiresAt"].(string))
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now().Add(5*time.Minute), exp, 30*time.Second)

	resp, err := http.Get(dl) //nolint:gosec,noctx // test URL from our own presigner
	require.NoError(t, err)
	got, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, data, got)

	// The object is not public: no signature, no access.
	u.RawQuery = ""
	resp, err = http.Get(u.String()) //nolint:gosec,noctx // test URL
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
}

func TestWrongTypeAndSizeRejected(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, nil)
	url := "/api/v1/pets/" + petID + "/documents/upload-url"

	for name, body := range map[string]map[string]any{
		"text file":      {"filename": "a.txt", "contentType": "text/plain", "sizeBytes": 10},
		"executable":     {"filename": "a.exe", "contentType": "application/x-msdownload", "sizeBytes": 10},
		"over 20 MB":     {"filename": "a.pdf", "contentType": "application/pdf", "sizeBytes": 20<<20 + 1},
		"empty":          {"filename": "a.pdf", "contentType": "application/pdf", "sizeBytes": 0},
		"blank filename": {"filename": " ", "contentType": "application/pdf", "sizeBytes": 1},
	} {
		t.Run(name, func(t *testing.T) {
			r := e.do(t, http.MethodPost, url, alice.token, body)
			assert.Equal(t, http.StatusUnprocessableEntity, r.status, r.body)
		})
	}

	for _, ct := range []string{"application/pdf", "image/jpeg", "image/png", "image/heic", "application/pdf; charset=binary"} {
		r := e.do(t, http.MethodPost, url, alice.token, map[string]any{"filename": "a", "contentType": ct, "sizeBytes": 20 << 20})
		assert.Equal(t, http.StatusOK, r.status, ct)
	}
}

// Storage itself refuses an upload that differs from what was announced, so a client cannot sneak in a bigger file.
func TestStorageRejectsMismatchedUpload(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, nil)
	r := e.do(t, http.MethodPost, "/api/v1/pets/"+petID+"/documents/upload-url", alice.token,
		map[string]any{"filename": "a.pdf", "contentType": "application/pdf", "sizeBytes": 10})
	require.Equal(t, http.StatusOK, r.status)
	assert.GreaterOrEqual(t, put(t, r.body, bytes.Repeat([]byte("x"), 25)), 400, "bigger body than signed")

	req, err := http.NewRequest(http.MethodPut, r.body["uploadUrl"].(string), bytes.NewReader(bytes.Repeat([]byte("x"), 10)))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "text/plain") // not the signed type
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.GreaterOrEqual(t, resp.StatusCode, 400, "other content type than signed")
}

func TestConfirmValidation(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, nil)
	otherPet := e.pet(t, alice, nil)
	base := "/api/v1/pets/" + petID + "/documents"
	data := []byte("12345")
	docID := e.upload(t, alice, petID, "application/pdf", data)

	// Never uploaded.
	r := e.do(t, http.MethodPost, base, alice.token, confirmBody(uuid.NewString(), 5, nil))
	assert.Equal(t, http.StatusUnprocessableEntity, r.status, r.body)
	// Announced size differs from the stored object.
	r = e.do(t, http.MethodPost, base, alice.token, confirmBody(docID, 6, nil))
	assert.Equal(t, http.StatusUnprocessableEntity, r.status, r.body)
	// Type differs from the stored object.
	r = e.do(t, http.MethodPost, base, alice.token, confirmBody(docID, 5, map[string]any{"contentType": "image/png"}))
	assert.Equal(t, http.StatusUnprocessableEntity, r.status, r.body)
	// Unknown kind.
	r = e.do(t, http.MethodPost, base, alice.token, confirmBody(docID, 5, map[string]any{"kind": "photo"}))
	assert.Equal(t, http.StatusUnprocessableEntity, r.status, r.body)
	// The file of another pet's upload cannot be confirmed here.
	r = e.do(t, http.MethodPost, "/api/v1/pets/"+otherPet+"/documents", alice.token, confirmBody(docID, 5, nil))
	assert.Equal(t, http.StatusUnprocessableEntity, r.status, r.body)
	// A visit of another pet.
	var visitID string
	require.NoError(t, e.pool.QueryRow(context.Background(),
		`INSERT INTO visits (pet_id, visited_on, type, created_by, updated_by) VALUES ($1, '2025-01-01', 'check-up', $2, $2) RETURNING id::text`,
		otherPet, alice.id).Scan(&visitID))
	r = e.do(t, http.MethodPost, base, alice.token, confirmBody(docID, 5, map[string]any{"visitId": visitID}))
	assert.Equal(t, http.StatusUnprocessableEntity, r.status, r.body)

	// Valid, attached to a visit of this pet; then a second confirm conflicts.
	require.NoError(t, e.pool.QueryRow(context.Background(),
		`INSERT INTO visits (pet_id, visited_on, type, created_by, updated_by) VALUES ($1, '2025-01-01', 'check-up', $2, $2) RETURNING id::text`,
		petID, alice.id).Scan(&visitID))
	r = e.do(t, http.MethodPost, base, alice.token, confirmBody(docID, 5, map[string]any{"visitId": visitID}))
	require.Equal(t, http.StatusCreated, r.status, r.body)
	assert.Equal(t, visitID, r.body["visitId"])
	r = e.do(t, http.MethodPost, base, alice.token, confirmBody(docID, 5, nil))
	assert.Equal(t, http.StatusConflict, r.status)
}

func TestPermissions(t *testing.T) {
	e := newEnv(t)
	owner, editor, viewer, stranger := e.newUser(t), e.newUser(t), e.newUser(t), e.newUser(t)
	petID := e.pet(t, owner, map[user]string{editor: "editor", viewer: "viewer"})
	base := "/api/v1/pets/" + petID + "/documents"
	data := []byte("abc")
	docID := e.upload(t, owner, petID, "application/pdf", data)
	require.Equal(t, http.StatusCreated, e.do(t, http.MethodPost, base, owner.token, confirmBody(docID, 3, nil)).status)
	otherDoc := e.upload(t, owner, petID, "application/pdf", data)

	up := map[string]any{"filename": "a.pdf", "contentType": "application/pdf", "sizeBytes": 3}
	tests := []struct {
		name         string
		u            user
		method, path string
		body         any
		want         int
	}{
		{"owner uploads", owner, "POST", base + "/upload-url", up, 200},
		{"editor uploads", editor, "POST", base + "/upload-url", up, 200},
		{"viewer cannot upload", viewer, "POST", base + "/upload-url", up, 403},
		{"stranger upload is 404", stranger, "POST", base + "/upload-url", up, 404},
		{"editor confirms", editor, "POST", base, confirmBody(otherDoc, 3, nil), 201},
		{"viewer cannot confirm", viewer, "POST", base, confirmBody(uuid.NewString(), 3, nil), 403},
		{"stranger confirm is 404", stranger, "POST", base, confirmBody(uuid.NewString(), 3, nil), 404},
		{"viewer lists", viewer, "GET", base, nil, 200},
		{"stranger list is 404", stranger, "GET", base, nil, 404},
		{"viewer downloads", viewer, "GET", base + "/" + docID + "/download-url", nil, 200},
		{"stranger download is 404", stranger, "GET", base + "/" + docID + "/download-url", nil, 404},
		{"unknown document is 404", owner, "GET", base + "/" + uuid.NewString() + "/download-url", nil, 404},
		{"malformed document id is 404", owner, "GET", base + "/nope/download-url", nil, 404},
		{"no token is 401", user{}, "GET", base, nil, 401},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, e.do(t, tc.method, tc.path, tc.u.token, tc.body).status)
		})
	}

	// A member of another pet cannot download this pet's document through their own pet's URL.
	otherPet := e.pet(t, stranger, nil)
	r := e.do(t, http.MethodGet, "/api/v1/pets/"+otherPet+"/documents/"+docID+"/download-url", stranger.token, nil)
	assert.Equal(t, http.StatusNotFound, r.status)
}

func TestDocumentsOnTimeline(t *testing.T) {
	e := newEnv(t)
	alice := e.newUser(t)
	petID := e.pet(t, alice, nil)
	base := "/api/v1/pets/" + petID
	data := []byte("xyz")
	docID := e.upload(t, alice, petID, "application/pdf", data)
	require.Equal(t, http.StatusCreated, e.do(t, http.MethodPost, base+"/documents", alice.token, confirmBody(docID, 3, map[string]any{"filename": "Blood test.pdf"})).status)
	_, err := e.pool.Exec(context.Background(),
		`INSERT INTO visits (pet_id, visited_on, type, reason, created_by, updated_by) VALUES ($1, '2020-01-01', 'check-up', 'Old visit', $2, $2)`, petID, alice.id)
	require.NoError(t, err)

	r := e.do(t, http.MethodGet, base+"/timeline", alice.token, nil)
	require.Equal(t, http.StatusOK, r.status, r.body)
	items := r.body["items"].([]any)
	require.Len(t, items, 2)
	first := items[0].(map[string]any)
	assert.Equal(t, "document", first["type"])
	assert.Equal(t, docID, first["id"])
	assert.Equal(t, "Blood test.pdf", first["title"])
	assert.Equal(t, "lab", first["summary"])
	assert.Equal(t, "visit", items[1].(map[string]any)["type"])

	r = e.do(t, http.MethodGet, base+"/timeline?type=document", alice.token, nil)
	assert.Len(t, r.body["items"], 1)
	r = e.do(t, http.MethodGet, base+"/timeline?q=blood", alice.token, nil)
	assert.Len(t, r.body["items"], 1)
	r = e.do(t, http.MethodGet, base+"/timeline?limit=1", alice.token, nil)
	assert.Len(t, r.body["items"], 1)
	assert.NotEmpty(t, r.body["page"].(map[string]any)["nextCursor"])
}
