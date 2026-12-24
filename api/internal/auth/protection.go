package auth

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labajkrystian/pet-in-vet/api/internal/problem"
	"github.com/labajkrystian/pet-in-vet/api/internal/ratelimit"
)

// Defaults for auth protection (BR-06 leaves the exact limits open; proposed in the task result).
const (
	DefaultIPLimit        = 30 // requests per IP per window, all auth endpoints
	DefaultEmailLimit     = 10 // register/login attempts per email per window
	DefaultLimitWindow    = time.Minute
	DefaultLockThreshold  = 5 // failed logins before lockout
	DefaultLockoutTimeout = 15 * time.Minute
)

// Protection rate limits auth endpoints per IP and per email and locks accounts after failed logins.
type Protection struct {
	ip      *ratelimit.Limiter
	email   *ratelimit.Limiter
	lockout *ratelimit.Lockout
}

// ProtectionConfig sets the limits. Zero values fall back to the defaults.
type ProtectionConfig struct {
	IPLimit, EmailLimit int
	Window              time.Duration
	LockThreshold       int
	LockoutTimeout      time.Duration
	Now                 func() time.Time
}

// NewProtection builds a Protection.
func NewProtection(c ProtectionConfig) *Protection {
	if c.IPLimit <= 0 {
		c.IPLimit = DefaultIPLimit
	}
	if c.EmailLimit <= 0 {
		c.EmailLimit = DefaultEmailLimit
	}
	if c.Window <= 0 {
		c.Window = DefaultLimitWindow
	}
	if c.LockThreshold <= 0 {
		c.LockThreshold = DefaultLockThreshold
	}
	if c.LockoutTimeout <= 0 {
		c.LockoutTimeout = DefaultLockoutTimeout
	}
	return &Protection{
		ip:      ratelimit.NewLimiter(c.IPLimit, c.Window, c.Now),
		email:   ratelimit.NewLimiter(c.EmailLimit, c.Window, c.Now),
		lockout: ratelimit.NewLockout(c.LockThreshold, c.LockoutTimeout, c.Now),
	}
}

// HandlerOption configures a Handler.
type HandlerOption func(*Handler)

// WithProtection enables rate limiting and lockout.
func WithProtection(p *Protection) HandlerOption { return func(h *Handler) { h.prot = p } }

// ipMiddleware limits requests per client IP.
func (h *Handler) ipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.prot != nil {
			if ok, wait := h.prot.ip.Allow(clientIP(r)); !ok {
				tooMany(w, wait)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// allowEmail applies the per-email limit. It writes the 429 and returns false when exceeded.
func (h *Handler) allowEmail(w http.ResponseWriter, email string) bool {
	if h.prot == nil {
		return true
	}
	if ok, wait := h.prot.email.Allow(normalizeEmail(email)); !ok {
		tooMany(w, wait)
		return false
	}
	return true
}

func tooMany(w http.ResponseWriter, wait time.Duration) {
	secs := int((wait + time.Second - 1) / time.Second)
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	problem.Write(w, problem.New(http.StatusTooManyRequests, "Too many attempts. Try again later."))
}

// clientIP returns the caller's IP. Behind the Cloudflare Tunnel (ADR-014) it comes from the forwarded headers.
func clientIP(r *http.Request) string {
	if v := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); v != "" {
		return v
	}
	if first, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ","); strings.TrimSpace(first) != "" {
		return strings.TrimSpace(first)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
