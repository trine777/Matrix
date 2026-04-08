package pgstore

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/windborneos/matrix/internal/service"
)

// AuditStore implements service.AuditStore using PostgreSQL.
type AuditStore struct {
	pool Pool
}

// NewAuditStore creates an AuditStore.
func NewAuditStore(pool Pool) *AuditStore {
	return &AuditStore{pool: pool}
}

func (s *AuditStore) WriteEvent(ctx context.Context, p service.WriteAuditEventParams) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO audit_events (event_id, token_id, user_id, agent_id, area_id, room_id, instance_id, event_type, payload)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		p.EventID, nilIfEmpty(p.TokenID), nilIfEmpty(p.UserID), nilIfEmpty(p.AgentID),
		p.AreaID, nilIfEmpty(p.RoomID), nilIfEmpty(p.InstanceID), p.EventType, p.Payload,
	)
	return err
}

func (s *AuditStore) QueryEvents(ctx context.Context, p service.AuditQueryParams) ([]service.AuditEvent, error) {
	var (
		conditions []string
		args       []any
		argIdx     = 1
	)

	conditions = append(conditions, paramExpr("area_id", &argIdx, p.AreaID))
	args = append(args, p.AreaID)

	if p.TokenID != "" {
		conditions = append(conditions, paramExpr("token_id", &argIdx, p.TokenID))
		args = append(args, p.TokenID)
	}
	if p.EventType != "" {
		conditions = append(conditions, paramExpr("event_type", &argIdx, p.EventType))
		args = append(args, p.EventType)
	}
	if p.Since != nil {
		conditions = append(conditions, paramExprOp("created_at", ">=", &argIdx))
		args = append(args, p.Since)
	}

	query := `SELECT event_id, token_id, user_id, agent_id, area_id, room_id, instance_id, event_type, payload, created_at
	          FROM audit_events WHERE ` + strings.Join(conditions, " AND ") +
		` ORDER BY created_at DESC LIMIT ` + paramPlaceholder(&argIdx)
	args = append(args, p.Limit)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAuditRows(rows)
}

func scanAuditRows(rows pgx.Rows) ([]service.AuditEvent, error) {
	var events []service.AuditEvent
	for rows.Next() {
		var e service.AuditEvent
		var tokenID, userID, agentID, roomID, instanceID *string
		if err := rows.Scan(&e.EventID, &tokenID, &userID, &agentID, &e.AreaID,
			&roomID, &instanceID, &e.EventType, &e.Payload, &e.CreatedAt); err != nil {
			return nil, err
		}
		if tokenID != nil {
			e.TokenID = *tokenID
		}
		if userID != nil {
			e.UserID = *userID
		}
		if agentID != nil {
			e.AgentID = *agentID
		}
		if roomID != nil {
			e.RoomID = *roomID
		}
		if instanceID != nil {
			e.InstanceID = *instanceID
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if events == nil {
		events = []service.AuditEvent{}
	}
	return events, nil
}

// --- helpers ---

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func paramExpr(col string, idx *int, _ any) string {
	s := col + " = $" + itoa(*idx)
	*idx++
	return s
}

func paramExprOp(col, op string, idx *int) string {
	s := col + " " + op + " $" + itoa(*idx)
	*idx++
	return s
}

func paramPlaceholder(idx *int) string {
	s := "$" + itoa(*idx)
	*idx++
	return s
}

func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return string(rune('0'+i/10)) + string(rune('0'+i%10))
}

// suppress unused import warning
var _ = errors.Is
var _ = time.Now
