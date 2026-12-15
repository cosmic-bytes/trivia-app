package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	hostSessionCookieName = "trivia_host_session"
	defaultMaxPinAttempts = 5
	defaultPinWindow      = time.Minute
	maxTrackedIPs         = 256
)

// HostAuth manages optional Host PIN verification, per-IP rate limiting,
// and random HttpOnly session cookies.
type HostAuth struct {
	pin          string
	sessionToken string

	mu          sync.Mutex
	attempts    map[string][]time.Time
	maxAttempts int
	window      time.Duration
	now         func() time.Time
}

// NewHostAuth creates a HostAuth instance. An empty pin disables host authentication.
func NewHostAuth(pin string) *HostAuth {
	trimmed := strings.TrimSpace(pin)
	token := ""
	if trimmed != "" {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			panic("crypto/rand failed generating host session token: " + err.Error())
		}
		token = hex.EncodeToString(buf)
	}
	return &HostAuth{
		pin:          trimmed,
		sessionToken: token,
		attempts:     make(map[string][]time.Time),
		maxAttempts:  defaultMaxPinAttempts,
		window:       defaultPinWindow,
		now:          time.Now,
	}
}

// Enabled reports whether Host PIN protection is active.
func (a *HostAuth) Enabled() bool {
	return a != nil && a.pin != ""
}

// IsAuthenticated checks whether the request carries a valid host session cookie.
// When HostAuth is disabled, it always returns true.
func (a *HostAuth) IsAuthenticated(r *http.Request) bool {
	if !a.Enabled() {
		return true
	}
	if r == nil {
		return false
	}
	c, err := r.Cookie(hostSessionCookieName)
	if err != nil || c.Value == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(a.sessionToken)) == 1
}

// VerifyPIN checks candidate against the configured PIN with constant-time comparison
// and per-IP rate limiting for failed attempts.
func (a *HostAuth) VerifyPIN(r *http.Request, candidate string) (ok bool, rateLimited bool, retryAfter time.Duration) {
	if !a.Enabled() {
		return true, false, 0
	}

	ip := clientIPForRateLimit(r)
	now := a.now()
	cutoff := now.Add(-a.window)

	a.mu.Lock()
	defer a.mu.Unlock()

	if len(a.attempts) > maxTrackedIPs {
		for k, times := range a.attempts {
			kept := filterRecentTimes(times, cutoff)
			if len(kept) == 0 {
				delete(a.attempts, k)
			} else {
				a.attempts[k] = kept
			}
		}
	}

	recent := filterRecentTimes(a.attempts[ip], cutoff)
	if len(recent) >= a.maxAttempts {
		a.attempts[ip] = recent
		wait := recent[0].Add(a.window).Sub(now)
		if wait < time.Second {
			wait = time.Second
		}
		return false, true, wait
	}

	if subtle.ConstantTimeCompare([]byte(candidate), []byte(a.pin)) == 1 {
		delete(a.attempts, ip)
		return true, false, 0
	}

	a.attempts[ip] = append(recent, now)
	return false, false, 0
}

// SetSessionCookie writes the signed-in host session cookie on the response.
func (a *HostAuth) SetSessionCookie(w http.ResponseWriter, r *http.Request) {
	if !a.Enabled() {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     hostSessionCookieName,
		Value:    a.sessionToken,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isRequestHTTPS(r),
		MaxAge:   12 * 3600,
	})
}

func filterRecentTimes(times []time.Time, cutoff time.Time) []time.Time {
	if len(times) == 0 {
		return nil
	}
	kept := times[:0]
	for _, t := range times {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		return nil
	}
	return kept
}

func clientIPForRateLimit(r *http.Request) string {
	if r == nil {
		return "unknown"
	}
	remoteHost := strings.TrimSpace(r.RemoteAddr)
	if h, _, err := net.SplitHostPort(remoteHost); err == nil {
		remoteHost = h
	} else {
		remoteHost = strings.TrimPrefix(strings.TrimSuffix(remoteHost, "]"), "[")
	}

	ip := net.ParseIP(remoteHost)
	if ip != nil && ip.IsLoopback() {
		if xff := firstHeaderValue(r.Header.Get("X-Forwarded-For")); xff != "" {
			if fwdIP := net.ParseIP(xff); fwdIP != nil {
				return fwdIP.String()
			}
		}
	}

	if remoteHost == "" {
		return "unknown"
	}
	return remoteHost
}

func isRequestHTTPS(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(firstHeaderValue(r.Header.Get("X-Forwarded-Proto")), "https")
}
