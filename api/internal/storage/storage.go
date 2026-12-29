// Package storage talks to S3-compatible object storage (MinIO locally, ADR-005). It signs short-lived presigned
// URLs with AWS Signature V4 (path-style addressing, query-string signing) so clients upload and download directly;
// files never pass through the API. Only the standard library is used.
package storage

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// ErrNotFound means the object does not exist in storage.
var ErrNotFound = errors.New("storage: object not found")

// Object is what storage reports about a stored file.
type Object struct {
	Size        int64
	ContentType string
}

// Signed is a presigned URL and the headers the client must send with it.
type Signed struct {
	URL       string
	Headers   map[string]string
	ExpiresAt time.Time
}

// Storage is the object store the document service needs.
type Storage interface {
	// PresignUpload signs an upload of exactly size bytes of contentType to key. Storage rejects any other length or type.
	PresignUpload(key, contentType string, size int64, ttl time.Duration) Signed
	// PresignDownload signs a download of key.
	PresignDownload(key string, ttl time.Duration) Signed
	// Head returns the stored object's size and content type, or ErrNotFound.
	Head(ctx context.Context, key string) (Object, error)
}

// Config describes the bucket and credentials.
type Config struct {
	// Endpoint is the address the API itself uses (HEAD requests), for example http://minio:9000.
	Endpoint string
	// PublicEndpoint is the address clients use in presigned URLs. Empty means Endpoint.
	PublicEndpoint string
	Region         string
	Bucket         string
	AccessKey      string
	SecretKey      string
}

// S3 is the S3-compatible Storage.
type S3 struct {
	cfg  Config
	http *http.Client
	now  func() time.Time
}

var _ Storage = (*S3)(nil)

// New returns a client for cfg.
func New(cfg Config) *S3 {
	cfg.Endpoint = strings.TrimRight(cfg.Endpoint, "/")
	cfg.PublicEndpoint = strings.TrimRight(cfg.PublicEndpoint, "/")
	if cfg.PublicEndpoint == "" {
		cfg.PublicEndpoint = cfg.Endpoint
	}
	return &S3{cfg: cfg, http: &http.Client{Timeout: 10 * time.Second}, now: time.Now}
}

// PresignUpload implements Storage. Content-Type and Content-Length are signed, so storage refuses a different
// type or size (BR-22).
func (s *S3) PresignUpload(key, contentType string, size int64, ttl time.Duration) Signed {
	headers := map[string]string{"Content-Type": contentType, "Content-Length": fmt.Sprint(size)}
	u := s.presign(s.cfg.PublicEndpoint, http.MethodPut, key, headers, ttl)
	return Signed{URL: u, Headers: headers, ExpiresAt: s.now().UTC().Add(ttl)}
}

// PresignDownload implements Storage.
func (s *S3) PresignDownload(key string, ttl time.Duration) Signed {
	return Signed{URL: s.presign(s.cfg.PublicEndpoint, http.MethodGet, key, nil, ttl), ExpiresAt: s.now().UTC().Add(ttl)}
}

// Head implements Storage.
func (s *S3) Head(ctx context.Context, key string) (Object, error) {
	u := s.presign(s.cfg.Endpoint, http.MethodHead, key, nil, time.Minute)
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
	if err != nil {
		return Object{}, requestErr("head", err)
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return Object{}, requestErr("head", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
		return Object{Size: resp.ContentLength, ContentType: resp.Header.Get("Content-Type")}, nil
	case http.StatusNotFound:
		return Object{}, ErrNotFound
	default:
		return Object{}, fmt.Errorf("storage: head: unexpected status %d", resp.StatusCode)
	}
}

// EnsureBucket creates the bucket when it does not exist yet (used by tests and local setups; `make dev` creates it too).
func (s *S3) EnsureBucket(ctx context.Context) error {
	u := s.presign(s.cfg.Endpoint, http.MethodPut, "", nil, time.Minute)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, nil)
	if err != nil {
		return requestErr("create bucket", err)
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return requestErr("create bucket", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusConflict {
		return fmt.Errorf("storage: create bucket: unexpected status %d", resp.StatusCode)
	}
	return nil
}

// requestErr wraps a transport error without the request URL. *url.Error embeds the full presigned URL
// (credential and signature), which must never reach logs (BR-31), so only its inner error is kept.
func requestErr(op string, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("storage: %s: %s: %w", op, ue.Op, ue.Err)
	}
	return fmt.Errorf("storage: %s: %w", op, err)
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// escape percent-encodes everything except the RFC 3986 unreserved characters, as SigV4 requires.
func escape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// presign builds a query-signed URL. headers are signed in addition to host.
func (s *S3) presign(endpoint, method, key string, headers map[string]string, ttl time.Duration) string {
	u, _ := url.Parse(endpoint)
	now := s.now().UTC()
	stamp := now.Format("20060102T150405Z")
	day := now.Format("20060102")
	scope := day + "/" + s.cfg.Region + "/s3/aws4_request"

	signed := map[string]string{"host": u.Host}
	for k, v := range headers {
		signed[strings.ToLower(k)] = strings.TrimSpace(v)
	}
	names := make([]string, 0, len(signed))
	for k := range signed {
		names = append(names, k)
	}
	sort.Strings(names)
	var canonHeaders strings.Builder
	for _, k := range names {
		canonHeaders.WriteString(k + ":" + signed[k] + "\n")
	}
	signedHeaders := strings.Join(names, ";")

	query := map[string]string{
		"X-Amz-Algorithm":     "AWS4-HMAC-SHA256",
		"X-Amz-Credential":    s.cfg.AccessKey + "/" + scope,
		"X-Amz-Date":          stamp,
		"X-Amz-Expires":       fmt.Sprint(int(ttl.Seconds())),
		"X-Amz-SignedHeaders": signedHeaders,
	}
	qk := make([]string, 0, len(query))
	for k := range query {
		qk = append(qk, k)
	}
	sort.Strings(qk)
	parts := make([]string, len(qk))
	for i, k := range qk {
		parts[i] = escape(k) + "=" + escape(query[k])
	}
	canonQuery := strings.Join(parts, "&")

	segs := strings.Split(s.cfg.Bucket+"/"+key, "/")
	for i, seg := range segs {
		segs[i] = escape(seg)
	}
	path := strings.TrimRight(u.Path, "/") + "/" + strings.Join(segs, "/")

	canonical := strings.Join([]string{method, path, canonQuery, canonHeaders.String(), signedHeaders, "UNSIGNED-PAYLOAD"}, "\n")
	sum := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + hex.EncodeToString(sum[:])

	k := hmacSHA256([]byte("AWS4"+s.cfg.SecretKey), day)
	k = hmacSHA256(k, s.cfg.Region)
	k = hmacSHA256(k, "s3")
	k = hmacSHA256(k, "aws4_request")
	sig := hex.EncodeToString(hmacSHA256(k, toSign))

	return u.Scheme + "://" + u.Host + path + "?" + canonQuery + "&X-Amz-Signature=" + sig
}
