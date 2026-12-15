package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHostAuthDisabled(t *testing.T) {
	auth := NewHostAuth("")
	if auth.Enabled() {
		t.Fatalf("expected HostAuth to be disabled for empty PIN")
	}
	req := httptest.NewRequest(http.MethodGet, "/host", nil)
	if !auth.IsAuthenticated(req) {
		t.Fatalf("expected disabled HostAuth to allow all requests")
	}
	ok, limited, _ := auth.VerifyPIN(req, "")
	if !ok || limited {
		t.Fatalf("expected VerifyPIN to succeed when disabled, got ok=%v limited=%v", ok, limited)
	}
}

func TestHostAuthVerifyCookieAndRateLimit(t *testing.T) {
	auth := NewHostAuth("1234")
	if !auth.Enabled() {
		t.Fatalf("expected HostAuth to be enabled")
	}

	now := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	auth.now = func() time.Time { return now }

	req := httptest.NewRequest(http.MethodPost, "/api/host-auth", nil)
	req.RemoteAddr = "192.168.1.25:54321"
	req.Header.Set("X-Forwarded-For", "203.0.113.9") // ignored for non-loopback RemoteAddr

	if auth.IsAuthenticated(req) {
		t.Fatalf("expected unauthenticated request to return false")
	}

	// 5 failed attempts allowed before rate limiting kicks in.
	for i := 0; i < defaultMaxPinAttempts; i++ {
		ok, limited, _ := auth.VerifyPIN(req, "0000")
		if ok || limited {
			t.Fatalf("attempt %d: got ok=%v limited=%v, want false/false", i+1, ok, limited)
		}
	}

	// 6th attempt within the window is rate-limited even with the correct PIN.
	ok, limited, retryAfter := auth.VerifyPIN(req, "1234")
	if ok || !limited || retryAfter <= 0 {
		t.Fatalf("expected rate-limited response, got ok=%v limited=%v retryAfter=%v", ok, limited, retryAfter)
	}

	// Direct LAN client spoofing X-Forwarded-For shares the same RemoteAddr bucket.
	spoofReq := httptest.NewRequest(http.MethodPost, "/api/host-auth", nil)
	spoofReq.RemoteAddr = "192.168.1.25:54322"
	spoofReq.Header.Set("X-Forwarded-For", "198.51.100.42")
	if _, limited, _ := auth.VerifyPIN(spoofReq, "1234"); !limited {
		t.Fatalf("expected spoofed XFF from non-loopback peer to share RemoteAddr rate limit")
	}

	// Different loopback-proxied client (Tailscale Funnel) uses X-Forwarded-For.
	funnelReq := httptest.NewRequest(http.MethodPost, "/api/host-auth", nil)
	funnelReq.RemoteAddr = "127.0.0.1:41234"
	funnelReq.Header.Set("X-Forwarded-For", "198.51.100.77")
	funnelReq.Header.Set("X-Forwarded-Proto", "https")

	ok, limited, _ = auth.VerifyPIN(funnelReq, "1234")
	if !ok || limited {
		t.Fatalf("expected valid PIN over funnel to succeed, got ok=%v limited=%v", ok, limited)
	}

	rec := httptest.NewRecorder()
	auth.SetSessionCookie(rec, funnelReq)
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected 1 cookie set, got %d", len(cookies))
	}
	c := cookies[0]
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
		t.Fatalf("unexpected cookie attributes: HttpOnly=%v Secure=%v SameSite=%v", c.HttpOnly, c.Secure, c.SameSite)
	}

	authedReq := httptest.NewRequest(http.MethodGet, "/api/downloads", nil)
	authedReq.AddCookie(c)
	if !auth.IsAuthenticated(authedReq) {
		t.Fatalf("expected request with session cookie to be authenticated")
	}

	// Advance past window for the earlier rate-limited IP -> recovers.
	now = now.Add(defaultPinWindow + time.Second)
	ok, limited, _ = auth.VerifyPIN(req, "1234")
	if !ok || limited {
		t.Fatalf("expected rate limit to clear after window expiry, got ok=%v limited=%v", ok, limited)
	}
}
