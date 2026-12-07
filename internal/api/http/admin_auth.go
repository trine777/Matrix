package http

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/windborneos/matrix/internal/service"
	pgstore "github.com/windborneos/matrix/internal/store/postgres"
)

// AdminAuthMode is one of "warn" (log unauthorized but pass through) or
// "enforce" (return 401). Empty / unrecognized values default to "enforce"
// — fail-closed.
type AdminAuthMode string

const (
	AdminAuthModeWarn    AdminAuthMode = "warn"
	AdminAuthModeEnforce AdminAuthMode = "enforce"
)

// AdminAuthConfig configures the RequireAdminToken middleware.
//
// Token rotation: PrimaryToken and NextToken are both accepted when set.
// To rotate: deploy with NextToken = new; cut over callers; deploy with
// PrimaryToken = new (NextToken cleared). Zero downtime.
//
// Mode "warn" logs unauthorized hits but passes them through — for prod
// gradual rollout. "enforce" returns 401 — for test env from day 1.
type AdminAuthConfig struct {
	PrimaryToken string
	NextToken    string // optional — accepted alongside primary during rotation
	Mode         AdminAuthMode
	AuditStore   *pgstore.AdminAuditStore // may be nil; logging is best-effort
}

// RequireAdminToken returns a middleware that gates admin endpoints with:
//  1. Bearer token (primary or next, ConstantTimeCompare)
//  2. D27 triple headers (X-Caller-ID + X-Framework + X-Model — all required)
//  3. Audit row write to admin_access_log (best-effort, async)
//
// Behavior matrix:
//
//	No primary token configured        → 503 Service Unavailable
//	Missing D27 triple                 → 401 (always; not affected by warn mode)
//	Bearer token mismatch / missing
//	  mode=enforce                     → 401
//	  mode=warn                        → pass through, log warn + audit row auth_ok=false
//	All checks pass                    → next.ServeHTTP, log info + audit row auth_ok=true
//
// The audit write happens in a goroutine with a 2s timeout; failures are
// logged but never propagate to the request.
func RequireAdminToken(cfg AdminAuthConfig) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// 1. Token must be configured. Fail-closed if not.
			if cfg.PrimaryToken == "" {
				writeError(w, http.StatusServiceUnavailable, "admin endpoints disabled: no MATRIX_ADMIN_TOKEN configured")
				return
			}

			// 2. D27 triple required (always, even in warn mode).
			caller := strings.TrimSpace(r.Header.Get("X-Caller-ID"))
			// Canonical names are X-Agent-Framework / X-Agent-Model; the
			// legacy X-Framework / X-Model short forms remain accepted so
			// existing callers keep working.
			fw := strings.TrimSpace(r.Header.Get("X-Framework"))
			if fw == "" {
				fw = strings.TrimSpace(r.Header.Get("X-Agent-Framework"))
			}
			model := strings.TrimSpace(r.Header.Get("X-Model"))
			if model == "" {
				model = strings.TrimSpace(r.Header.Get("X-Agent-Model"))
			}
			traceID := strings.TrimSpace(r.Header.Get("X-Trace-ID"))
			if traceID == "" {
				traceID = "mtx-" + randomHex(16)
			}
			w.Header().Set("X-Trace-ID", traceID)
			if caller == "" || fw == "" || model == "" {
				writeError(w, http.StatusUnauthorized, "missing D27 triple headers (X-Caller-ID, X-Framework, X-Model)")
				return
			}

			// 3. Bearer token check (EqualFold supports lowercase "bearer ").
			authOK := checkBearerToken(r.Header.Get("Authorization"), cfg.PrimaryToken, cfg.NextToken)

			mode := cfg.Mode
			if mode != AdminAuthModeWarn {
				mode = AdminAuthModeEnforce
			}

			// Always emit an audit row (success or failure).
			rec := &statusRecorder{ResponseWriter: w}
			defer func() {
				go writeAdminAuditAsync(cfg.AuditStore, pgstore.AdminAccessLogEntry{
					TraceID:    traceID,
					CallerID:   caller,
					Framework:  fw,
					Model:      model,
					Method:     r.Method,
					Path:       r.URL.Path,
					AuthMode:   string(mode),
					AuthOK:     authOK,
					StatusCode: rec.status,
					RemoteAddr: r.RemoteAddr,
					UserAgent:  r.UserAgent(),
				})
			}()

			if !authOK {
				slog.Warn("admin.auth.fail",
					"method", r.Method, "path", r.URL.Path,
					"caller_id", caller, "framework", fw, "model", model, "trace_id", traceID,
					"mode", mode,
					"remote", r.RemoteAddr,
					"ua", r.UserAgent())
				if mode == AdminAuthModeEnforce {
					writeError(rec, http.StatusUnauthorized, "invalid admin token")
					return
				}
				// warn mode: pass through
			} else {
				slog.Info("admin.access",
					"method", r.Method, "path", r.URL.Path, "trace_id", traceID,
					"caller_id", caller, "framework", fw, "model", model)
			}

			next.ServeHTTP(rec, r.WithContext(service.WithTraceAttribution(r.Context(), service.TraceAttribution{
				TraceID: traceID, CallerID: caller, Framework: fw, Model: model,
			})))
		})
	}
}

// checkBearerToken returns true if the Authorization header carries a Bearer
// token matching either primary or next (constant-time compare). Empty next
// token is ignored (only primary is accepted).
func checkBearerToken(auth, primary, next string) bool {
	const prefix = "Bearer "
	if len(auth) <= len(prefix) || !strings.EqualFold(auth[:len(prefix)], prefix) {
		return false
	}
	token := strings.TrimSpace(auth[len(prefix):])
	if token == "" {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(primary)) == 1 {
		return true
	}
	if next != "" && subtle.ConstantTimeCompare([]byte(token), []byte(next)) == 1 {
		return true
	}
	return false
}

// writeAdminAuditAsync writes one audit row with a 2s timeout. Errors are
// logged but never returned — the request must not fail because of audit.
func writeAdminAuditAsync(store *pgstore.AdminAuditStore, entry pgstore.AdminAccessLogEntry) {
	if store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := store.LogAccess(ctx, entry); err != nil {
		slog.Error("admin_access_log write failed",
			"error", err,
			"caller_id", entry.CallerID,
			"path", entry.Path)
	}
}

// randomHex returns n random bytes as hex; used for trace ids when the caller
// did not provide X-Trace-ID.
func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}
