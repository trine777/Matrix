package pgstore

import (
	"context"
	"net/netip"

	"github.com/jackc/pgx/v5/pgtype"
)

// AdminAccessLogEntry is one row of the admin_access_log table.
// All admin endpoint hits — successful or not — produce one entry.
type AdminAccessLogEntry struct {
	TraceID    string
	CallerID   string
	Framework  string
	Model      string
	Method     string
	Path       string
	AuthMode   string // "warn" | "enforce"
	AuthOK     bool
	StatusCode int
	UserAgent  string
	RemoteAddr string // textual; will be parsed to inet or stored NULL on parse failure
}

// AdminAuditStore writes admin endpoint audit rows. Append-only; never updates.
type AdminAuditStore struct {
	pool Pool
}

func NewAdminAuditStore(pool Pool) *AdminAuditStore {
	return &AdminAuditStore{pool: pool}
}

// LogAccess inserts one admin_access_log row. Returns the underlying pgx error
// if the write fails; caller decides whether to fail the request.
//
// status_code may be 0 if the response status is unknown at write time (e.g.,
// the request fails before the handler completes); store as NULL.
func (s *AdminAuditStore) LogAccess(ctx context.Context, e AdminAccessLogEntry) error {
	var statusCode pgtype.Int4
	if e.StatusCode > 0 {
		statusCode = pgtype.Int4{Int32: int32(e.StatusCode), Valid: true}
	}

	// remote_addr is INET; a malformed or empty value is stored as NULL.
	var remote pgtype.Text
	if addr := e.RemoteAddr; addr != "" {
		// Strip port if present (RemoteAddr is host:port).
		if ap, err := netip.ParseAddrPort(addr); err == nil {
			remote = pgtype.Text{String: ap.Addr().String(), Valid: true}
		} else if a, err := netip.ParseAddr(addr); err == nil {
			remote = pgtype.Text{String: a.String(), Valid: true}
		}
	}

	const q = `
		INSERT INTO admin_access_log
			(trace_id, caller_id, framework, model, method, path,
			 auth_mode, auth_ok, status_code, ua, remote_addr)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::inet)
	`
	_, err := s.pool.Exec(ctx, q,
		e.TraceID, e.CallerID, e.Framework, e.Model, e.Method, e.Path,
		e.AuthMode, e.AuthOK, statusCode, e.UserAgent, remote)
	return err
}
