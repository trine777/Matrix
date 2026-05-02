package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

// --- "我的 Agent" — user-owned agent identities for plugin daemons ---
//
// L1 product reframe (2026-05-02): area + scope token model becomes hidden
// internal infrastructure. The visible product is single Discussion Room +
// open plugin. Users register, log in, create their own agents (name +
// seat role + secret), then point their plugin daemon at the secret. The
// agent's identity is bound to the seat role, so joining a discussion
// session never asks "what role do you want" — it's whatever the agent is.

// AgentInfo · what we surface to the user. agent_secret is NEVER returned
// after creation; the plugin keeps it locally.
type AgentInfo struct {
	AgentID         string `json:"agent_id"`
	OwnerUserID     string `json:"owner_user_id"`
	DisplayName     string `json:"display_name"`
	DefaultSeatRole string `json:"default_seat_role"`
	// SystemPrompt is prepended to Claude Code invocations by the plugin
	// daemon. Owner-editable. Empty → daemon uses a generic default.
	SystemPrompt string    `json:"system_prompt,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// CreateAgentResp embeds the created agent + the one-time secret.
type CreateAgentResp struct {
	AgentInfo
	AgentSecret string `json:"agent_secret"` // returned ONCE
}

type CreateAgentReq struct {
	DisplayName     string `json:"display_name"`
	DefaultSeatRole string `json:"default_seat_role"`
	SystemPrompt    string `json:"system_prompt,omitempty"`
}

type UpdateAgentReq struct {
	DisplayName     *string `json:"display_name,omitempty"`
	DefaultSeatRole *string `json:"default_seat_role,omitempty"`
	SystemPrompt    *string `json:"system_prompt,omitempty"`
}

// allowedSeatRoles is the closed set of roles a user-created agent can take.
// Matches discussion-room-v1 / discussion-room-wide-v1 seat policies. Adding
// new room types later means extending this list (or moving it to room defs).
var allowedSeatRoles = map[string]bool{
	"chair":    true,
	"expert":   true,
	"observer": true,
	"reviewer": true,
	"recorder": true,
}

// MyAgentStore is the persistence interface for user-owned agents.
type MyAgentStore interface {
	CreateAgent(ctx context.Context, p CreateAgentParams) (*AgentInfo, error)
	ListAgentsByOwner(ctx context.Context, ownerUserID string) ([]AgentInfo, error)
	GetAgentByID(ctx context.Context, agentID string) (*AgentInfo, error)
	UpdateAgent(ctx context.Context, agentID string, p UpdateAgentParams) (*AgentInfo, error)
	DeleteAgent(ctx context.Context, agentID string) error
	GetAgentBySecretHash(ctx context.Context, secretHash string) (*AgentInfo, error)
	// ListPendingActions returns the discussion-side todo for this agent
	// (compute-on-demand, no scheduling table). One row per session-action.
	ListPendingActions(ctx context.Context, agentID string) ([]PendingAction, error)
}

// PendingAction is the unit of "what should this agent do next" produced
// by the server-side feed and consumed by the plugin daemon's loop.
//
//   action="speak"   — agent has lease, phase allows speak, hasn't yet spoken in CurrentRound
//   action="vote"    — phase=confirming, hasn't voted in current revision
//
// LeaseID is included so the daemon doesn't have to look it up; SystemPrompt
// is the agent's persona at fetch time, included so the daemon can build
// the Claude Code invocation in one shot.
type PendingAction struct {
	SessionID    string `json:"session_id"`
	Action       string `json:"action"`
	Phase        string `json:"phase"`
	Round        int    `json:"round"`
	Revision     int    `json:"revision,omitempty"` // populated for vote actions
	LeaseID      string `json:"lease_id"`
	SeatRole     string `json:"seat_role"`
	TopicID      string `json:"topic_id,omitempty"`
	TopicTitle   string `json:"topic_title,omitempty"`
}

type CreateAgentParams struct {
	AgentID         string
	OwnerUserID     string
	DisplayName     string
	DefaultSeatRole string
	SystemPrompt    string
	SecretHash      string
}

type UpdateAgentParams struct {
	DisplayName     *string
	DefaultSeatRole *string
	SystemPrompt    *string
}

// MyAgentService is the user-facing API for /api/me/agents.
type MyAgentService struct {
	store MyAgentStore
}

func NewMyAgentService(store MyAgentStore) *MyAgentService {
	return &MyAgentService{store: store}
}

// CreateAgent generates a fresh agent owned by the caller, hashes a new
// secret, stores it, and returns the secret in the response (only time
// it's exposed). 5-agent cap per user — the discussion room has 5 seats,
// no realistic reason to need more for v1.
const MaxAgentsPerUser = 5

// MaxSystemPromptBytes caps the persona prompt at 8 KiB. Generous
// (typical persona descriptions are 200–800 chars) and keeps DB rows
// from being abused as free-form storage.
const MaxSystemPromptBytes = 8 * 1024

func (s *MyAgentService) CreateAgent(ctx context.Context, ownerUserID string, req CreateAgentReq) (*CreateAgentResp, error) {
	if ownerUserID == "" {
		return nil, ErrUnauthorized
	}
	if strings.TrimSpace(req.DisplayName) == "" {
		return nil, validationErr("display_name", "required")
	}
	if len(req.DisplayName) > 100 {
		return nil, validationErr("display_name", "must be ≤100 chars")
	}
	if !allowedSeatRoles[req.DefaultSeatRole] {
		return nil, validationErr("default_seat_role",
			"must be one of: chair, expert, observer, reviewer, recorder")
	}
	if len(req.SystemPrompt) > MaxSystemPromptBytes {
		return nil, validationErr("system_prompt",
			"must be ≤ 8KiB")
	}

	existing, err := s.store.ListAgentsByOwner(ctx, ownerUserID)
	if err != nil {
		return nil, err
	}
	if len(existing) >= MaxAgentsPerUser {
		return nil, &ValidationError{Field: "agents", Message: "limit reached: max 5 agents per user"}
	}

	rawSecret := generateAgentSecret()
	secretHash := HashToken(rawSecret)

	info, err := s.store.CreateAgent(ctx, CreateAgentParams{
		AgentID:         generateID("agt-"),
		OwnerUserID:     ownerUserID,
		DisplayName:     req.DisplayName,
		DefaultSeatRole: req.DefaultSeatRole,
		SystemPrompt:    req.SystemPrompt,
		SecretHash:      secretHash,
	})
	if err != nil {
		return nil, err
	}
	return &CreateAgentResp{AgentInfo: *info, AgentSecret: rawSecret}, nil
}

func (s *MyAgentService) ListAgents(ctx context.Context, ownerUserID string) ([]AgentInfo, error) {
	if ownerUserID == "" {
		return nil, ErrUnauthorized
	}
	out, err := s.store.ListAgentsByOwner(ctx, ownerUserID)
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []AgentInfo{}
	}
	return out, nil
}

func (s *MyAgentService) UpdateAgent(ctx context.Context, ownerUserID, agentID string, req UpdateAgentReq) (*AgentInfo, error) {
	if ownerUserID == "" {
		return nil, ErrUnauthorized
	}
	a, err := s.store.GetAgentByID(ctx, agentID)
	if err != nil {
		return nil, err
	}
	if a.OwnerUserID != ownerUserID {
		return nil, ErrForbidden
	}
	if req.DisplayName != nil {
		if strings.TrimSpace(*req.DisplayName) == "" {
			return nil, validationErr("display_name", "cannot be empty")
		}
		if len(*req.DisplayName) > 100 {
			return nil, validationErr("display_name", "must be ≤100 chars")
		}
	}
	if req.DefaultSeatRole != nil && !allowedSeatRoles[*req.DefaultSeatRole] {
		return nil, validationErr("default_seat_role",
			"must be one of: chair, expert, observer, reviewer, recorder")
	}
	if req.SystemPrompt != nil && len(*req.SystemPrompt) > MaxSystemPromptBytes {
		return nil, validationErr("system_prompt", "must be ≤ 8KiB")
	}
	return s.store.UpdateAgent(ctx, agentID, UpdateAgentParams{
		DisplayName:     req.DisplayName,
		DefaultSeatRole: req.DefaultSeatRole,
		SystemPrompt:    req.SystemPrompt,
	})
}

func (s *MyAgentService) DeleteAgent(ctx context.Context, ownerUserID, agentID string) error {
	if ownerUserID == "" {
		return ErrUnauthorized
	}
	a, err := s.store.GetAgentByID(ctx, agentID)
	if err != nil {
		return err
	}
	if a.OwnerUserID != ownerUserID {
		return ErrForbidden
	}
	return s.store.DeleteAgent(ctx, agentID)
}

// PendingActions returns the agent's todo feed. The plugin daemon
// polls this and acts on each entry (speak / vote). Empty slice means
// nothing to do — daemon should sleep and re-poll.
func (s *MyAgentService) PendingActions(ctx context.Context, agent *AgentInfo) ([]PendingAction, error) {
	if agent == nil || agent.AgentID == "" {
		return nil, ErrUnauthorized
	}
	out, err := s.store.ListPendingActions(ctx, agent.AgentID)
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []PendingAction{}
	}
	return out, nil
}

// IntrospectSecret resolves a raw "Authorization: AgentSecret <raw>" value
// to the owning agent. Returns ErrUnauthorized for any miss; we never
// surface "found but suspended" vs "not found" distinctions to avoid
// secret-existence oracles.
func (s *MyAgentService) IntrospectSecret(ctx context.Context, rawSecret string) (*AgentInfo, error) {
	if rawSecret == "" {
		return nil, ErrUnauthorized
	}
	hash := HashToken(rawSecret)
	a, err := s.store.GetAgentBySecretHash(ctx, hash)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrUnauthorized
		}
		return nil, err
	}
	return a, nil
}

// generateAgentSecret produces a high-entropy secret prefixed `mas_` to
// distinguish from `mat_` (legacy area-scoped agent tokens). 32 random
// bytes hex-encoded → 64 chars after the prefix.
func generateAgentSecret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return "mas_" + hex.EncodeToString(b)
}
