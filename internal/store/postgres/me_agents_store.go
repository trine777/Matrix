package pgstore

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/windborneos/matrix/internal/service"
)

// MyAgentStore implements service.MyAgentStore on top of the existing
// agent_lineages table (extended by migrations 028 + 029 with
// display_name, default_seat_role, agent_secret_hash, system_prompt;
// owner_user_id came from D36 P1).
type MyAgentStore struct {
	pool Pool
}

func NewMyAgentStore(pool Pool) *MyAgentStore {
	return &MyAgentStore{pool: pool}
}

const agentSelectColumns = `
	agent_id, owner_user_id, display_name, default_seat_role,
	system_prompt, created_at, updated_at`

func (s *MyAgentStore) CreateAgent(ctx context.Context, p service.CreateAgentParams) (*service.AgentInfo, error) {
	row := s.pool.QueryRow(ctx,
		`INSERT INTO agent_lineages
		   (agent_id, owner_user_id, display_name, default_seat_role, system_prompt, agent_secret_hash)
		 VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6)
		 RETURNING `+agentSelectColumns,
		p.AgentID, p.OwnerUserID, p.DisplayName, p.DefaultSeatRole, p.SystemPrompt, p.SecretHash,
	)
	return scanAgent(row)
}

func (s *MyAgentStore) ListAgentsByOwner(ctx context.Context, ownerUserID string) ([]service.AgentInfo, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+agentSelectColumns+`
		 FROM agent_lineages
		 WHERE owner_user_id = $1
		 ORDER BY created_at DESC`, ownerUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []service.AgentInfo{}
	for rows.Next() {
		a, err := scanAgentRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (s *MyAgentStore) GetAgentByID(ctx context.Context, agentID string) (*service.AgentInfo, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT `+agentSelectColumns+`
		 FROM agent_lineages WHERE agent_id = $1`, agentID)
	a, err := scanAgent(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	return a, err
}

func (s *MyAgentStore) GetAgentBySecretHash(ctx context.Context, secretHash string) (*service.AgentInfo, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT `+agentSelectColumns+`
		 FROM agent_lineages WHERE agent_secret_hash = $1`, secretHash)
	a, err := scanAgent(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	return a, err
}

func (s *MyAgentStore) UpdateAgent(ctx context.Context, agentID string, p service.UpdateAgentParams) (*service.AgentInfo, error) {
	sets := []string{"updated_at = now()"}
	args := []any{agentID}
	if p.DisplayName != nil {
		args = append(args, *p.DisplayName)
		sets = append(sets, "display_name = $"+itoa(len(args)))
	}
	if p.DefaultSeatRole != nil {
		args = append(args, *p.DefaultSeatRole)
		sets = append(sets, "default_seat_role = $"+itoa(len(args)))
	}
	if p.SystemPrompt != nil {
		args = append(args, *p.SystemPrompt)
		// NULLIF empty string → keep column NULL when caller blanks it out;
		// the service layer treats "" and NULL identically downstream.
		sets = append(sets, "system_prompt = NULLIF($"+itoa(len(args))+", '')")
	}
	q := `UPDATE agent_lineages SET ` + strings.Join(sets, ", ") +
		` WHERE agent_id = $1
		  RETURNING ` + agentSelectColumns
	row := s.pool.QueryRow(ctx, q, args...)
	a, err := scanAgent(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrNotFound
	}
	return a, err
}

func (s *MyAgentStore) DeleteAgent(ctx context.Context, agentID string) error {
	cmd, err := s.pool.Exec(ctx, `DELETE FROM agent_lineages WHERE agent_id = $1`, agentID)
	if err != nil {
		return err
	}
	if cmd.RowsAffected() == 0 {
		return service.ErrNotFound
	}
	return nil
}

// ListPendingActions computes the agent's discussion-side todo list:
//
//   speak: agent has an active lease in a running/concluding session, the
//          phase allows speaking (exploring/narrowing/confirming), and the
//          agent has not produced any speech for the current round in this
//          lease.
//
//   vote:  same lease + phase=confirming, and the agent has not yet
//          submitted a confirmation for the upcoming revision (revision_count + 1).
//
// Two queries UNION'd; ORDER BY puts speaks before votes (a typical
// session goes speak → vote, not the other way around). The plugin
// daemon iterates as-is.
func (s *MyAgentStore) ListPendingActions(ctx context.Context, agentID string) ([]service.PendingAction, error) {
	const q = `
WITH agent_sessions AS (
  SELECT sl.lease_id, sl.session_id, sl.seat_role,
         ri.current_phase, ri.round_count, ri.revision_count,
         ri.topic_id
  FROM seat_leases sl
  JOIN room_instances ri ON ri.instance_id = sl.session_id
  WHERE sl.agent_id = $1
    AND sl.released_at IS NULL
    AND ri.session_type = 'discussion'
    AND ri.status IN ('running', 'concluding')
)
SELECT 'speak' AS action,
       s.session_id, s.current_phase, s.round_count, 0 AS revision,
       s.lease_id, s.seat_role, s.topic_id, COALESCE(t.title, '') AS topic_title
FROM agent_sessions s
LEFT JOIN topics t ON t.topic_id = s.topic_id
WHERE s.current_phase IN ('exploring', 'narrowing', 'confirming')
  AND NOT EXISTS (
    SELECT 1 FROM discussion_speeches sp
    WHERE sp.lease_id = s.lease_id AND sp.round = s.round_count
  )
UNION ALL
SELECT 'vote' AS action,
       s.session_id, s.current_phase, s.round_count, s.revision_count + 1 AS revision,
       s.lease_id, s.seat_role, s.topic_id, COALESCE(t.title, '') AS topic_title
FROM agent_sessions s
LEFT JOIN topics t ON t.topic_id = s.topic_id
WHERE s.current_phase = 'confirming'
  AND s.seat_role != 'observer'
  AND NOT EXISTS (
    SELECT 1 FROM discussion_confirmations dc
    WHERE dc.lease_id = s.lease_id AND dc.revision = s.revision_count + 1
  )
ORDER BY action, session_id`

	rows, err := s.pool.Query(ctx, q, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []service.PendingAction{}
	for rows.Next() {
		var (
			a       service.PendingAction
			topicID *string
		)
		if err := rows.Scan(&a.Action, &a.SessionID, &a.Phase, &a.Round, &a.Revision,
			&a.LeaseID, &a.SeatRole, &topicID, &a.TopicTitle); err != nil {
			return nil, err
		}
		if topicID != nil {
			a.TopicID = *topicID
		}
		// Vote actions don't track "round" semantically; zero it out so the
		// JSON payload doesn't carry a misleading number.
		if a.Action == "speak" {
			a.Revision = 0
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// scanAgent / scanAgentRow normalize NULL string columns (legacy rows
// pre-D36 / pre-029) into empty strings so the service layer doesn't
// juggle pointers.

func scanAgent(row pgx.Row) (*service.AgentInfo, error) {
	var (
		a               service.AgentInfo
		displayName     *string
		defaultSeatRole *string
		ownerUserID     *string
		systemPrompt    *string
	)
	if err := row.Scan(&a.AgentID, &ownerUserID, &displayName, &defaultSeatRole,
		&systemPrompt, &a.CreatedAt, &a.UpdatedAt); err != nil {
		return nil, err
	}
	if ownerUserID != nil {
		a.OwnerUserID = *ownerUserID
	}
	if displayName != nil {
		a.DisplayName = *displayName
	}
	if defaultSeatRole != nil {
		a.DefaultSeatRole = *defaultSeatRole
	}
	if systemPrompt != nil {
		a.SystemPrompt = *systemPrompt
	}
	return &a, nil
}

func scanAgentRow(rows pgx.Rows) (*service.AgentInfo, error) {
	var (
		a               service.AgentInfo
		displayName     *string
		defaultSeatRole *string
		ownerUserID     *string
		systemPrompt    *string
	)
	if err := rows.Scan(&a.AgentID, &ownerUserID, &displayName, &defaultSeatRole,
		&systemPrompt, &a.CreatedAt, &a.UpdatedAt); err != nil {
		return nil, err
	}
	if ownerUserID != nil {
		a.OwnerUserID = *ownerUserID
	}
	if displayName != nil {
		a.DisplayName = *displayName
	}
	if defaultSeatRole != nil {
		a.DefaultSeatRole = *defaultSeatRole
	}
	if systemPrompt != nil {
		a.SystemPrompt = *systemPrompt
	}
	return &a, nil
}
