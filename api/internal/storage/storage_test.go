package storage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestS3() *S3 {
	s := New(Config{Endpoint: "http://minio:9000", PublicEndpoint: "https://files.example.com/", Region: "us-east-1", Bucket: "b", AccessKey: "AK", SecretKey: "SK"})
	s.now = func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }
	return s
}

func TestPresignDownload(t *testing.T) {
	s := newTestS3()
	got := s.PresignDownload("pets/p/documents/d", 5*time.Minute)
	u, err := url.Parse(got.URL)
	require.NoError(t, err)
	assert.Equal(t, "files.example.com", u.Host, "presigned URLs use the public endpoint")
	assert.Equal(t, "/b/pets/p/documents/d", u.Path)
	q := u.Query()
	assert.Equal(t, "300", q.Get("X-Amz-Expires"))
	assert.Equal(t, "20260102T030405Z", q.Get("X-Amz-Date"))
	assert.Equal(t, "host", q.Get("X-Amz-SignedHeaders"))
	assert.Equal(t, "AK/20260102/us-east-1/s3/aws4_request", q.Get("X-Amz-Credential"))
	assert.Len(t, q.Get("X-Amz-Signature"), 64)
	assert.NotContains(t, got.URL, "SK", "the secret key never appears in a URL")
	assert.Equal(t, time.Date(2026, 1, 2, 3, 9, 5, 0, time.UTC), got.ExpiresAt)
	assert.Equal(t, got.URL, s.PresignDownload("pets/p/documents/d", 5*time.Minute).URL, "signing is deterministic")
}

func TestPresignUploadSignsTypeAndLength(t *testing.T) {
	s := newTestS3()
	a := s.PresignUpload("k", "application/pdf", 10, time.Minute)
	assert.Equal(t, map[string]string{"Content-Type": "application/pdf", "Content-Length": "10"}, a.Headers)
	u, err := url.Parse(a.URL)
	require.NoError(t, err)
	assert.Equal(t, "content-length;content-type;host", u.Query().Get("X-Amz-SignedHeaders"))
	b := s.PresignUpload("k", "application/pdf", 11, time.Minute)
	assert.NotEqual(t, a.URL, b.URL, "another size gives another signature")
}

func TestTransportErrorsDoNotLeakPresignedURL(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	endpoint := srv.URL
	srv.Close() // connection refused

	s := New(Config{Endpoint: endpoint, Region: "us-east-1", Bucket: "b", AccessKey: "AK", SecretKey: "SK"})
	_, err := s.Head(context.Background(), "pets/p/documents/d")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "X-Amz-Signature")
	assert.NotContains(t, err.Error(), "X-Amz-Credential")

	err = s.EnsureBucket(context.Background())
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "X-Amz-Signature")
	assert.NotContains(t, err.Error(), "X-Amz-Credential")
}
