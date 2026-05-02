package service

import (
	"context"
	"encoding/json"
	"time"
)

// D36 P1 · per-user agent registry view.
//
// Reads from agent_lineages (discussion lineage) + auth_registry (plugin grants),
// joined by owner_user_id (NULL → system/legacy agents, not surfaced here).

// --- Store ---

type AgentRegistryStore interface {
	ListAgentsByOwner(ctx context.Context, userID string) ([]OwnedAgent, error)

	// GrantOwnedAgent upserts an auth_registry row stamped with owner_user_id.
	// Called by the cookie-authenticated self-service grant endpoint.
	GrantOwnedAgent(ctx context.Context, p GrantOwnedAgentParams) (status string, err error)

	// RevokeOwnedAgent flips status='revoked' + revoked_at on the
	// (agent_id, room_definition_id) row but only when owner_user_id matches.
	// Returns true if a row was modified, false if not found / not owned.
	RevokeOwnedAgent(ctx context.Context, p RevokeOwnedAgentParams) (modified bool, err error)
}

type GrantOwnedAgentParams struct {
	UserID           string
	AgentID          string
	RoomDefinitionID string
	CredentialHash   string
}

type RevokeOwnedAgentParams struct {
	UserID           string
	AgentID          string
	RoomDefinitionID string
}

type OwnedAgent struct {
	AgentID            string             `json:"agent_id"`
	Capabilities       json.RawMessage    `json:"capabilities,omitempty"`
	SeatQualifications json.RawMessage    `json:"seat_qualifications,omitempty"`
	Capacity           int                `json:"capacity"`
	UpdatedAt          time.Time          `json:"updated_at"`
	Rooms              []OwnedAgentRoom   `json:"rooms"`
}

type OwnedAgentRoom struct {
	RoomDefinitionID string    `json:"room_definition_id"`
	Status           string    `json:"status"`
	GrantedAt        time.Time `json:"granted_at"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
}

// --- Service ---

type AgentRegistryService struct {
	store AgentRegistryStore
}

func NewAgentRegistryService(store AgentRegistryStore) *AgentRegistryService {
	return &AgentRegistryService{store: store}
}

// ListMine returns all agents owned by the given user, with their per-room
// plugin grants joined in. Empty list (not error) when user owns no agents.
func (s *AgentRegistryService) ListMine(ctx context.Context, userID string) ([]OwnedAgent, error) {
	if userID == "" {
		return nil, ErrUnauthorized
	}
	return s.store.ListAgentsByOwner(ctx, userID)
}

// GrantMineReq is the body for self-service "register my agent into a room".
type GrantMineReq struct {
	AgentID          string `json:"agent_id"`
	RoomDefinitionID string `json:"room_definition_id"`
	CredentialHash   string `json:"credential_hash"` // 64-char lowercase hex (sha256)
}

type GrantMineResp struct {
	Status string `json:"status"` // granted | updated
}

// GrantMine registers an agent_id × room_definition_id under the current
// user's ownership. Idempotent: same agent+room+credential yields "updated"
// (no-op SQL upsert). Different credential rotates.
//
// Differs from AreaService.GrantPluginAuth: that one is admin-flow + checks
// area ownership; this one is user-flow + stamps owner_user_id so the agent
// shows up in /api/agents/mine.
func (s *AgentRegistryService) GrantMine(ctx context.Context, userID string, req GrantMineReq) (*GrantMineResp, error) {
	if userID == "" {
		return nil, ErrUnauthorized
	}
	if req.AgentID == "" {
		return nil, validationErr("agent_id", "required")
	}
	if len(req.AgentID) > 128 {
		return nil, validationErr("agent_id", "must be <= 128 chars")
	}
	if req.RoomDefinitionID == "" {
		return nil, validationErr("room_definition_id", "required")
	}
	if !isLowerHex64(req.CredentialHash) {
		return nil, validationErr("credential_hash", "must be 64-char lowercase hex (sha256)")
	}
	status, err := s.store.GrantOwnedAgent(ctx, GrantOwnedAgentParams{
		UserID:           userID,
		AgentID:          req.AgentID,
		RoomDefinitionID: req.RoomDefinitionID,
		CredentialHash:   req.CredentialHash,
	})
	if err != nil {
		return nil, err
	}
	return &GrantMineResp{Status: status}, nil
}

// RevokeMineReq carries inputs for soft-revoking an agent's plugin grant.
type RevokeMineReq struct {
	AgentID          string `json:"agent_id"`
	RoomDefinitionID string `json:"room_definition_id"`
}

type RevokeMineResp struct {
	Status string `json:"status"` // revoked | already_revoked_or_not_found
}

// RevokeMine flips an auth_registry row to status='revoked' for an agent the
// caller owns. Idempotent: revoking an already-revoked / non-existent row is
// not an error, it returns "already_revoked_or_not_found".
func (s *AgentRegistryService) RevokeMine(ctx context.Context, userID string, req RevokeMineReq) (*RevokeMineResp, error) {
	if userID == "" {
		return nil, ErrUnauthorized
	}
	if req.AgentID == "" {
		return nil, validationErr("agent_id", "required")
	}
	if req.RoomDefinitionID == "" {
		return nil, validationErr("room_definition_id", "required")
	}
	modified, err := s.store.RevokeOwnedAgent(ctx, RevokeOwnedAgentParams{
		UserID:           userID,
		AgentID:          req.AgentID,
		RoomDefinitionID: req.RoomDefinitionID,
	})
	if err != nil {
		return nil, err
	}
	if modified {
		return &RevokeMineResp{Status: "revoked"}, nil
	}
	return &RevokeMineResp{Status: "already_revoked_or_not_found"}, nil
}

func isLowerHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9') && !(r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}
