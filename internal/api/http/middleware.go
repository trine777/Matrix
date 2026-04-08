package http

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/windborneos/matrix/internal/api/http/reqid"
	"github.com/windborneos/matrix/internal/service"
)

// RequestLogging logs method, path, status, and duration for every request.
func RequestLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := reqid.FromRequest(r)
		start := time.Now()

		rw := &responseWriter{ResponseWriter: w, status: 200}
		rw.Header().Set("X-Request-ID", id)

		next.ServeHTTP(rw, r)

		slog.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rw.status,
			"ms", time.Since(start).Milliseconds(),
			"req_id", id,
		)
	})
}

type responseWriter struct {
	http.ResponseWriter
	status int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.status = code
	rw.ResponseWriter.WriteHeader(code)
}

func notImplemented(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotImplemented)
	json.NewEncoder(w).Encode(map[string]string{"detail": "Not implemented"})
}

// --- JWT Middleware ---

// JWTAuth returns middleware that validates JWT Bearer tokens and injects user_id into context.
func JWTAuth(authSvc *service.AuthService) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			auth := r.Header.Get("Authorization")
			if !strings.HasPrefix(auth, "Bearer ") {
				writeError(w, http.StatusUnauthorized, "Authorization: Bearer <token> required")
				return
			}
			tokenStr := strings.TrimPrefix(auth, "Bearer ")
			claims, err := authSvc.ParseJWT(tokenStr)
			if err != nil {
				writeError(w, http.StatusUnauthorized, "invalid or expired token")
				return
			}
			ctx := context.WithValue(r.Context(), ctxUserID, claims.UserID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// --- AgentToken Middleware ---

// AgentTokenAuth returns middleware that validates AgentToken headers and injects raw token into context.
func AgentTokenAuth(tokenSvc *service.TokenService) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			auth := r.Header.Get("Authorization")
			if !strings.HasPrefix(auth, "AgentToken ") {
				writeError(w, http.StatusUnauthorized, "Authorization: AgentToken <token> required")
				return
			}
			rawToken := strings.TrimPrefix(auth, "AgentToken ")
			// Validate token exists and is active.
			if _, err := tokenSvc.Introspect(r.Context(), rawToken); err != nil {
				writeError(w, http.StatusUnauthorized, "invalid or expired agent token")
				return
			}
			ctx := context.WithValue(r.Context(), ctxAgentToken, rawToken)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// --- CORS Middleware ---

// CORS adds cross-origin headers for Dashboard frontend access.
func CORS(next http.Handler) http.Handler {
	origin := os.Getenv("CORS_ORIGIN")
	if origin == "" {
		origin = "*"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Caller-ID, X-Agent-ID, X-Request-ID, X-Deploy-Token")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// --- Rate Limiter ---

// RateLimiter manages per-key token bucket rate limiters.
type RateLimiter struct {
	mu       sync.Mutex
	limiters map[string]*rate.Limiter
}

// NewRateLimiter creates a RateLimiter.
func NewRateLimiter() *RateLimiter {
	return &RateLimiter{limiters: make(map[string]*rate.Limiter)}
}

// Limit returns middleware that enforces a per-key rate limit.
func (rl *RateLimiter) Limit(perMinute int, keyFunc func(*http.Request) string, next http.Handler) http.Handler {
	ratePerSec := rate.Limit(float64(perMinute) / 60.0)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := keyFunc(r)
		limiter := rl.getLimiter(key, ratePerSec, perMinute)
		if !limiter.Allow() {
			w.Header().Set("Retry-After", "5")
			writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (rl *RateLimiter) getLimiter(key string, r rate.Limit, burst int) *rate.Limiter {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	if l, ok := rl.limiters[key]; ok {
		return l
	}
	l := rate.NewLimiter(r, burst)
	rl.limiters[key] = l
	return l
}

// ByIP extracts the client IP for rate limiting.
func ByIP(r *http.Request) string {
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		return strings.SplitN(fwd, ",", 2)[0]
	}
	return r.RemoteAddr
}

// ByUser extracts the authenticated user ID for rate limiting (requires JWT middleware before this).
func ByUser(r *http.Request) string {
	if uid := UserIDFromContext(r.Context()); uid != "" {
		return uid
	}
	return ByIP(r)
}

// ByToken extracts the agent token for rate limiting (requires AgentToken middleware before this).
func ByToken(r *http.Request) string {
	if tok := AgentTokenFromContext(r.Context()); tok != "" {
		return service.HashToken(tok)[:16] // use hash prefix as key
	}
	return ByIP(r)
}
