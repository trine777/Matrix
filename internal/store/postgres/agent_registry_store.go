package pgstore

import (
	"context"
	"encoding/json"

	"github.com/windborneos/matrix/internal/service"
)

// AgentRegistryStore implements service.AgentRegistryStore.
// Joins agent_lineages (D36 P1 owner_user_id) with auth_registry to surface
// "this user's agents and the rooms they can plugin into".
type AgentRegistryStore struct {
	pool Pool
}

func NewAgentRegistryStore(pool Pool) *AgentRegistryStore {
	return &AgentRegistryStore{pool: pool}
}

func (s *AgentRegistryStore) ListAgentsByOwner(ctx context.Context, userID string) ([]service.OwnedAgent, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT al.agent_id,
		       al.capabilities,
		       al.seat_qualifications,
		       al.capacity,
		       al.updated_at
		  FROM agent_lineages al
		 WHERE al.owner_user_id = $1
		 ORDER BY al.updated_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type lineageRow struct {
		AgentID            string
		Capabilities       json.RawMessage
		SeatQualifications json.RawMessage
		Capacity           int32
		UpdatedAt          interface{} // time.Time via pgx
	}

	var out []service.OwnedAgent
	for rows.Next() {
		var r service.OwnedAgent
		var capacity int32
		if err := rows.Scan(&r.AgentID, &r.Capabilities, &r.SeatQualifications,
			&capacity, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Capacity = int(capacity)
		r.Rooms = []service.OwnedAgentRoom{}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Second pass: rooms per agent. Two roundtrips keeps the SQL simple and
	// the result shape unambiguous; agent count per user is small (≤ tens).
	for i := range out {
		roomRows, err := s.pool.Query(ctx, `
			SELECT room_definition_id, status, granted_at, revoked_at
			  FROM auth_registry
			 WHERE agent_id = $1
			   AND owner_user_id = $2
			 ORDER BY granted_at DESC`, out[i].AgentID, userID)
		if err != nil {
			return nil, err
		}
		for roomRows.Next() {
			var room service.OwnedAgentRoom
			if err := roomRows.Scan(&room.RoomDefinitionID, &room.Status,
				&room.GrantedAt, &room.RevokedAt); err != nil {
				roomRows.Close()
				return nil, err
			}
			out[i].Rooms = append(out[i].Rooms, room)
		}
		roomRows.Close()
	}

	if out == nil {
		out = []service.OwnedAgent{}
	}
	return out, nil
}

// RevokeOwnedAgent flips status='revoked' + revoked_at on the matching
// (agent_id, room_definition_id) row, but only when owner_user_id matches.
// Returns false (not error) when no row matched — keeps the API idempotent.
func (s *AgentRegistryStore) RevokeOwnedAgent(ctx context.Context, p service.RevokeOwnedAgentParams) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE auth_registry
		   SET status = 'revoked',
		       revoked_at = now()
		 WHERE agent_id = $1
		   AND room_definition_id = $2
		   AND owner_user_id = $3
		   AND status = 'active'`,
		p.AgentID, p.RoomDefinitionID, p.UserID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// GrantOwnedAgent upserts auth_registry stamping owner_user_id.
// Returns "granted" on first INSERT, "updated" on credential/status rotation.
func (s *AgentRegistryStore) GrantOwnedAgent(ctx context.Context, p service.GrantOwnedAgentParams) (string, error) {
	row := s.pool.QueryRow(ctx, `
		INSERT INTO auth_registry (agent_id, room_definition_id, credential_hash, status, owner_user_id)
		VALUES ($1, $2, $3, 'active', $4)
		ON CONFLICT (agent_id, room_definition_id) DO UPDATE
		   SET credential_hash = EXCLUDED.credential_hash,
		       status          = 'active',
		       revoked_at      = NULL,
		       owner_user_id   = COALESCE(auth_registry.owner_user_id, EXCLUDED.owner_user_id)
		RETURNING (xmax = 0) AS inserted`,
		p.AgentID, p.RoomDefinitionID, p.CredentialHash, p.UserID)
	var inserted bool
	if err := row.Scan(&inserted); err != nil {
		return "", err
	}
	if inserted {
		return "granted", nil
	}
	return "updated", nil
}
