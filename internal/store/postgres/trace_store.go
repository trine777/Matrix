package pgstore

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// TraceEvent is one row of matrix_trace_events: a non-admin call (plugin
// surface) attributed to a trace_id. Append-only.
type TraceEvent struct {
	TraceID    string
	Op         string // matrix.enter_room / matrix.submit_artifact / ...
	CallerID   string
	Framework  string
	Model      string
	Method     string
	Path       string
	StatusCode int
	DurationMs int64
	Refs       map[string]string // task_id / instance_id / artifact_id / result
}

// TraceTimelineEntry is one merged row of a trace timeline. It unifies
// admin_access_log (source=admin) and matrix_trace_events (source=plugin).
//
// The JSON shape intentionally matches what box-model/scripts/trace_merge.py
// consumes so the merge script can pull Matrix rows over HTTP instead of a
// psql export.
type TraceTimelineEntry struct {
	TS         time.Time         `json:"created_at"`
	System     string            `json:"system"` // always "matrix"
	Source     string            `json:"source"` // "admin" | "plugin"
	Op         string            `json:"op"`
	TraceID    string            `json:"trace_id"`
	CallerID   string            `json:"caller_id"`
	Framework  string            `json:"framework"`
	Model      string            `json:"model"`
	Method     string            `json:"method"`
	Path       string            `json:"path"`
	StatusCode *int              `json:"status_code,omitempty"`
	AuthOK     *bool             `json:"auth_ok,omitempty"`
	DurationMs *int64            `json:"duration_ms,omitempty"`
	Refs       map[string]string `json:"refs,omitempty"`
}

// TraceStore reads/writes trace-attributed rows.
type TraceStore struct {
	pool Pool
}

func NewTraceStore(pool Pool) *TraceStore {
	return &TraceStore{pool: pool}
}

// RecordTraceEvent inserts one matrix_trace_events row.
func (s *TraceStore) RecordTraceEvent(ctx context.Context, e TraceEvent) error {
	var status pgtype.Int4
	if e.StatusCode > 0 {
		status = pgtype.Int4{Int32: int32(e.StatusCode), Valid: true}
	}
	refs := e.Refs
	if refs == nil {
		refs = map[string]string{}
	}
	refsJSON, err := json.Marshal(refs)
	if err != nil {
		return err
	}
	const q = `
		INSERT INTO matrix_trace_events
			(trace_id, op, caller_id, framework, model, method, path,
			 status_code, duration_ms, refs)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb)
	`
	_, err = s.pool.Exec(ctx, q,
		e.TraceID, e.Op, e.CallerID, e.Framework, e.Model, e.Method, e.Path,
		status, e.DurationMs, string(refsJSON))
	return err
}

// MaxTraceTimelineRows caps a single trace query.
const MaxTraceTimelineRows = 1000

// QueryTrace returns every Matrix-side row for traceID, oldest first,
// merging admin_access_log and matrix_trace_events.
func (s *TraceStore) QueryTrace(ctx context.Context, traceID string, limit int) ([]TraceTimelineEntry, error) {
	if limit <= 0 || limit > MaxTraceTimelineRows {
		limit = MaxTraceTimelineRows
	}
	const q = `
		SELECT ts, 'admin' AS source, '' AS op, trace_id, caller_id, framework, model,
		       method, path, status_code, auth_ok, NULL::bigint AS duration_ms, '{}'::jsonb AS refs
		  FROM admin_access_log
		 WHERE trace_id = $1 AND path NOT LIKE '/api/admin/trace/%'
		UNION ALL
		SELECT ts, 'plugin' AS source, op, trace_id, caller_id, framework, model,
		       method, path, status_code, NULL::boolean AS auth_ok, duration_ms, refs
		  FROM matrix_trace_events
		 WHERE trace_id = $1
		ORDER BY ts ASC
		LIMIT $2
	`
	rows, err := s.pool.Query(ctx, q, traceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []TraceTimelineEntry{}
	for rows.Next() {
		var (
			e        TraceTimelineEntry
			status   pgtype.Int4
			authOK   pgtype.Bool
			duration pgtype.Int8
			refsRaw  []byte
		)
		if err := rows.Scan(&e.TS, &e.Source, &e.Op, &e.TraceID, &e.CallerID,
			&e.Framework, &e.Model, &e.Method, &e.Path,
			&status, &authOK, &duration, &refsRaw); err != nil {
			return nil, err
		}
		e.System = "matrix"
		if status.Valid {
			v := int(status.Int32)
			e.StatusCode = &v
		}
		if authOK.Valid {
			v := authOK.Bool
			e.AuthOK = &v
		}
		if duration.Valid {
			v := duration.Int64
			e.DurationMs = &v
		}
		if len(refsRaw) > 0 {
			var refs map[string]string
			if json.Unmarshal(refsRaw, &refs) == nil && len(refs) > 0 {
				e.Refs = refs
			}
		}
		if e.Op == "" {
			e.Op = OpFromPath(e.Path)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// OpFromPath derives a trace-contract op name from a request path:
//
//	/api/plugin/enter-room        → matrix.enter_room
//	/api/plugin/contract/inst-1   → matrix.contract
//	/api/admin/register-room      → matrix.admin.register_room
//	/api/area/area-1/define-flow  → matrix.area.define_flow
func OpFromPath(path string) string {
	segs := strings.Split(strings.Trim(path, "/"), "/")
	if len(segs) >= 3 && segs[0] == "api" {
		surface := segs[1]
		name := segs[2]
		// /api/area/{id}/verb and /api/box/{id}/verb carry the verb last.
		if (surface == "area" || surface == "box") && len(segs) >= 4 {
			name = segs[len(segs)-1]
		}
		name = strings.ReplaceAll(name, "-", "_")
		if surface == "plugin" {
			return "matrix." + name
		}
		return "matrix." + surface + "." + name
	}
	return "matrix.http"
}
