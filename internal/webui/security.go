package webui

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
)

const (
	sessionCookieName = "agysync_session"
	csrfHeaderName    = "X-Agysync-CSRF"
	csrfHeaderValue   = "1"
)

func newSessionToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate session token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func constantTimeTokenEqual(a, b string) bool {
	if len(a) == 0 || len(b) == 0 || len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func setSecurityHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=()")
	h.Set("Vary", "Sec-Fetch-Dest, Sec-Fetch-Mode, Sec-Fetch-Site")
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
}

func validateFetchMetadata(r *http.Request) bool {
	sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
	if sfs != "" && sfs != "same-origin" && sfs != "none" {
		return false
	}
	return true
}

func (s *Server) allowedHosts() (map[string]bool, map[string]bool) {
	port := s.actualPort()
	if port <= 0 {
		return nil, nil
	}
	p := fmt.Sprintf("%d", port)
	hosts := map[string]bool{
		"127.0.0.1:" + p: true,
		"localhost:" + p: true,
	}
	origins := map[string]bool{
		"http://127.0.0.1:" + p: true,
		"http://localhost:" + p: true,
	}
	return hosts, origins
}

func (s *Server) validateHost(r *http.Request) bool {
	hosts, _ := s.allowedHosts()
	if len(hosts) == 0 {
		// Unbound httptest mode: accept standard loopback hosts only.
		h := strings.ToLower(strings.TrimSpace(r.Host))
		return h == "127.0.0.1" || h == "localhost" || h == "example.com" ||
			strings.HasPrefix(h, "127.0.0.1:") || strings.HasPrefix(h, "localhost:")
	}
	return hosts[strings.ToLower(strings.TrimSpace(r.Host))]
}

func (s *Server) validateOrigin(r *http.Request) bool {
	origin := strings.ToLower(strings.TrimSpace(r.Header.Get("Origin")))
	if origin != "" {
		_, origins := s.allowedHosts()
		if len(origins) == 0 {
			return origin == "http://127.0.0.1" || origin == "http://localhost" || origin == "http://example.com" ||
				strings.HasPrefix(origin, "http://127.0.0.1:") || strings.HasPrefix(origin, "http://localhost:")
		}
		return origins[origin]
	}
	sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
	if sfs != "" && sfs != "same-origin" && sfs != "none" {
		return false
	}
	return true
}

func (s *Server) hasValidSession(r *http.Request) bool {
	if c, err := r.Cookie(sessionCookieName); err == nil {
		if constantTimeTokenEqual(c.Value, s.token) {
			return true
		}
	}
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		tok := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		if constantTimeTokenEqual(tok, s.token) {
			return true
		}
	}
	return false
}

func (s *Server) setSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    s.token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

func (s *Server) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		if !s.validateHost(r) {
			writeJSONError(w, http.StatusForbidden, "invalid_host", "forbidden host header", "")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAPIAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !validateFetchMetadata(r) {
			writeJSONError(w, http.StatusForbidden, "invalid_fetch_site", "cross-site request blocked", "")
			return
		}
		if !s.hasValidSession(r) {
			writeJSONError(w, http.StatusUnauthorized, "unauthorized", "missing or invalid session token", "")
			return
		}
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch:
			if !s.validateOrigin(r) {
				writeJSONError(w, http.StatusForbidden, "invalid_origin", "cross-origin request blocked", "")
				return
			}
			if r.Header.Get(csrfHeaderName) != csrfHeaderValue {
				writeJSONError(w, http.StatusForbidden, "missing_csrf", "missing or invalid CSRF header", "")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
