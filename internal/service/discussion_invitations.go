package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// --- D31 Seat Invitation Protocol ---
//
// Enables independent agents (Claude Code instances, Cursor, humans via web,
// other LLM backends) to each take one seat in a discussion room. Matrix stays
// model-agnostic — it only stores coordination state; Persona spec is metadata
// the joining agent uses to configure its own runtime.

// Persona is the joiner-side configuration spec. Matrix only stores + passes
// through; it never interprets the fields.
type Persona struct {
	Name         string            `json:"name"`
	ShortDesc    string            `json:"short_description,omitempty"`
	SystemPrompt string            `json:"system_prompt"`
	ModelHint    string            `json:"model_hint,omitempty"`
	Biases       []string          `json:"biases,omitempty"`
	DomainTags   []string          `json:"domain_tags,omitempty"`
	Extras       map[string]string `json:"extras,omitempty"`
}

// CreateInviteReq is the request to create a new seat invitation.
type CreateInviteReq struct {
	SessionID        string  `json:"session_id"`
	SeatRole         string  `json:"seat_role"`
	Persona          Persona `json:"persona"`
	ExpiresInSeconds int64   `json:"expires_in_seconds"`
	CallerID         string  // from X-Caller-ID header, not JSON
}

// CreateInviteResp includes the plain invite_token which is returned ONLY at
// creation time; the server only stores sha256(raw).
type CreateInviteResp struct {
	InviteID    string    `json:"invite_id"`
	InviteToken string    `json:"invite_token"`
	SeatRole    string    `json:"seat_role"`
	Persona     Persona   `json:"persona"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// RedeemInviteReq is the request to redeem an invite. AgentID comes from
// X-Agent-ID header.
type RedeemInviteReq struct {
	InviteToken string `json:"invite_token"`
	AgentID     string // from X-Agent-ID header, not JSON
}

// RedeemInviteResp is returned after successful redemption.
type RedeemInviteResp struct {
	SessionID       string   `json:"session_id"`
	SeatID          string   `json:"seat_id"`
	LeaseID         string   `json:"lease_id"`
	LeaseGeneration int      `json:"lease_generation"`
	Persona         Persona  `json:"persona"`
	SeatRole        string   `json:"seat_role"`
	InitialPowers   []string `json:"initial_powers"`
}

// InviteSummary is a redacted invite representation (no token) for listing.
type InviteSummary struct {
	InviteID    string    `json:"invite_id"`
	SeatRole    string    `json:"seat_role"`
	Status      string    `json:"status"`
	PersonaName string    `json:"persona_name,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	RedeemedBy  string    `json:"redeemed_by,omitempty"`
}

// CreateSeatInvitationParams is the store-layer DTO for creating an invite.
type CreateSeatInvitationParams struct {
	InviteID  string
	SessionID string
	SeatRole  string
	Persona   json.RawMessage
	CreatedBy string
	TokenHash string
	ExpiresAt time.Time
}

// SeatInvitationInfo is the store-layer representation of a stored invite row.
type SeatInvitationInfo struct {
	InviteID   string
	SessionID  string
	SeatRole   string
	Persona    json.RawMessage
	CreatedBy  string
	Status     string
	ExpiresAt  time.Time
	RedeemedBy string
	RedeemedAt *time.Time
	CreatedAt  time.Time
}

// Limits for persona and invite expiry.
const (
	maxPersonaBytes        = 8192
	minInviteExpirySeconds = 60
	maxInviteExpirySeconds = 7 * 24 * 60 * 60 // 7 days
	inviteTokenPrefix      = "inv_"
	inviteTokenRawBytes    = 32
)

// --- Service methods ---

// CreateSeatInvitation creates a new invitation for a seat. Caller must be
// the active chair agent of the session or the session's topic owner.
func (s *DiscussionService) CreateSeatInvitation(ctx context.Context, req CreateInviteReq) (*CreateInviteResp, error) {
	if req.SessionID == "" {
		return nil, validationErr("session_id", "required")
	}
	if req.SeatRole == "" {
		return nil, validationErr("seat_role", "required")
	}
	if req.Persona.SystemPrompt == "" {
		return nil, validationErr("persona.system_prompt", "required")
	}
	if req.Persona.Name == "" {
		return nil, validationErr("persona.name", "required")
	}
	if req.CallerID == "" {
		return nil, ErrUnauthorized
	}
	if req.ExpiresInSeconds < minInviteExpirySeconds || req.ExpiresInSeconds > maxInviteExpirySeconds {
		return nil, validationErr("expires_in_seconds", "must be between 60 and 604800")
	}

	// Marshal persona + size cap.
	personaJSON, err := json.Marshal(req.Persona)
	if err != nil {
		return nil, validationErr("persona", "failed to marshal: "+err.Error())
	}
	if len(personaJSON) > maxPersonaBytes {
		return nil, validationErr("persona", "exceeds 8KB")
	}

	// Session must exist and not be terminal.
	session, err := s.store.GetDiscussionSession(ctx, req.SessionID)
	if err != nil {
		return nil, err
	}
	if isTerminal(session.Status) {
		return nil, ErrConflict
	}

	// Authorization: caller must be chair agent OR topic owner.
	if err := s.authorizeInviteManagement(ctx, req.SessionID, req.CallerID, session); err != nil {
		return nil, err
	}

	// Generate token.
	raw := make([]byte, inviteTokenRawBytes)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	plain := inviteTokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256(raw)
	tokenHash := hex.EncodeToString(sum[:])

	inviteID := generateID("inv-")
	expiresAt := time.Now().Add(time.Duration(req.ExpiresInSeconds) * time.Second).UTC()

	if err := s.store.CreateSeatInvitation(ctx, CreateSeatInvitationParams{
		InviteID:  inviteID,
		SessionID: req.SessionID,
		SeatRole:  req.SeatRole,
		Persona:   personaJSON,
		CreatedBy: req.CallerID,
		TokenHash: tokenHash,
		ExpiresAt: expiresAt,
	}); err != nil {
		return nil, err
	}

	return &CreateInviteResp{
		InviteID:    inviteID,
		InviteToken: plain,
		SeatRole:    req.SeatRole,
		Persona:     req.Persona,
		ExpiresAt:   expiresAt,
	}, nil
}

// RedeemSeatInvitation atomically redeems an invite and joins the agent to the seat.
// On any failure after redeem but before join succeeds, the invite is reverted to
// pending (compensation path). See D31 protocol doc for ordering guarantees.
func (s *DiscussionService) RedeemSeatInvitation(ctx context.Context, req RedeemInviteReq) (*RedeemInviteResp, error) {
	if req.InviteToken == "" {
		return nil, validationErr("invite_token", "required")
	}
	if req.AgentID == "" {
		return nil, ErrUnauthorized
	}

	// Decode token.
	if !strings.HasPrefix(req.InviteToken, inviteTokenPrefix) {
		return nil, ErrConflict
	}
	b64 := strings.TrimPrefix(req.InviteToken, inviteTokenPrefix)
	raw, err := base64.RawURLEncoding.DecodeString(b64)
	if err != nil {
		return nil, ErrConflict
	}
	sum := sha256.Sum256(raw)
	tokenHash := hex.EncodeToString(sum[:])

	// Atomic store-side update: only pending + not expired matches.
	info, err := s.store.RedeemSeatInvitation(ctx, tokenHash, req.AgentID)
	if err != nil {
		return nil, err
	}
	if info == nil {
		// No eligible row → token is wrong, already used, expired, or revoked.
		return nil, ErrConflict
	}

	// Decode persona.
	var persona Persona
	if err := json.Unmarshal(info.Persona, &persona); err != nil {
		// Revert invite (compensation).
		_ = s.revertInvite(ctx, info.InviteID)
		return nil, err
	}

	// Look up seat policy to compute seat_id / powers / cardinality.
	session, err := s.store.GetDiscussionSession(ctx, info.SessionID)
	if err != nil {
		_ = s.revertInvite(ctx, info.InviteID)
		return nil, err
	}
	if session.Status != "seating" && session.Status != "running" {
		_ = s.revertInvite(ctx, info.InviteID)
		return nil, ErrConflict
	}

	seatDef, err := findSeatInPolicy(session.RoomDefinitionID, info.SeatRole, s.store)
	if err != nil {
		_ = s.revertInvite(ctx, info.InviteID)
		return nil, &ValidationError{Field: "seat_role", Message: "role not found in seat_policy: " + err.Error()}
	}
	readiness := map[string]interface{}{"level": "full", "gaps": []string{}}

	runtimeID := generateID("rt-")
	leaseID := generateID("lease-")

	_, leaseInfo, err := s.store.JoinSeatAtomic(ctx, req.AgentID,
		CreateAgentRuntimeParams{
			RuntimeID:     runtimeID,
			AgentID:       req.AgentID,
			ActiveRoom:    session.RoomDefinitionID,
			ActiveSession: info.SessionID,
			ActiveLeaseID: leaseID,
		},
		CreateSeatLeaseParams{
			LeaseID:           leaseID,
			RuntimeID:         runtimeID,
			SessionID:         info.SessionID,
			SeatID:            seatDef.SeatID,
			SeatRole:          info.SeatRole,
			SeatVersion:       seatDef.SeatVersion,
			Powers:            seatDef.Powers,
			ReadinessProfile:  readiness,
			TTL:               1800,
			GracePeriod:       300,
			MaxCardinality:    seatDef.MaxCardinality,
		},
	)
	if err != nil {
		// Compensation: revert invite to pending so user can retry.
		_ = s.revertInvite(ctx, info.InviteID)
		return nil, err
	}

	// If this was the chair seat and we're still in seating, trigger seat_ready.
	if info.SeatRole == "chair" && session.Status == "seating" {
		_ = s.store.PersistDiscussionTransition(ctx, DiscussionTransition{
			Branch:    "seat_ready",
			SessionID: info.SessionID,
			TaskID:    session.TaskID,
			EventID:   generateID("evt-"),
			FromPhase: "seating",
			ToPhase:   "running",
		})
	}

	return &RedeemInviteResp{
		SessionID:       info.SessionID,
		SeatID:          seatDef.SeatID,
		LeaseID:         leaseInfo.LeaseID,
		LeaseGeneration: leaseInfo.SeatInstanceIndex,
		Persona:         persona,
		SeatRole:        info.SeatRole,
		InitialPowers:   seatDef.Powers,
	}, nil
}

// RevokeSeatInvitation marks a pending invite as revoked. Caller must be the
// invite creator OR the active chair OR the topic owner.
func (s *DiscussionService) RevokeSeatInvitation(ctx context.Context, callerID, inviteID string) error {
	if inviteID == "" {
		return validationErr("invite_id", "required")
	}
	if callerID == "" {
		return ErrUnauthorized
	}
	info, err := s.store.GetSeatInvitation(ctx, inviteID)
	if err != nil {
		return err
	}
	if info == nil {
		return ErrNotFound
	}

	// Auth: creator OR chair/owner.
	if info.CreatedBy != callerID {
		session, err := s.store.GetDiscussionSession(ctx, info.SessionID)
		if err != nil {
			return err
		}
		if err := s.authorizeInviteManagement(ctx, info.SessionID, callerID, session); err != nil {
			return err
		}
	}

	if info.Status != "pending" {
		return ErrConflict
	}
	return s.store.RevokeSeatInvitation(ctx, inviteID)
}

// ListSeatInvitations returns redacted summaries. Caller must be chair or owner.
func (s *DiscussionService) ListSeatInvitations(ctx context.Context, callerID, sessionID string) ([]InviteSummary, error) {
	if sessionID == "" {
		return nil, validationErr("session_id", "required")
	}
	if callerID == "" {
		return nil, ErrUnauthorized
	}
	session, err := s.store.GetDiscussionSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeInviteManagement(ctx, sessionID, callerID, session); err != nil {
		return nil, err
	}

	rows, err := s.store.ListSeatInvitationsBySession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	out := make([]InviteSummary, 0, len(rows))
	for _, r := range rows {
		name := ""
		var p Persona
		if err := json.Unmarshal(r.Persona, &p); err == nil {
			name = p.Name
		}
		out = append(out, InviteSummary{
			InviteID:    r.InviteID,
			SeatRole:    r.SeatRole,
			Status:      r.Status,
			PersonaName: name,
			CreatedAt:   r.CreatedAt,
			ExpiresAt:   r.ExpiresAt,
			RedeemedBy:  r.RedeemedBy,
		})
	}
	return out, nil
}

// --- helpers ---

// authorizeInviteManagement permits the caller iff they are the active chair
// agent for the session OR the topic owner. session may be nil; if nil, is
// fetched. Used by create/revoke/list.
func (s *DiscussionService) authorizeInviteManagement(ctx context.Context, sessionID, callerID string, session *DiscussionSessionInfo) error {
	if callerID == "" {
		return ErrUnauthorized
	}
	if session == nil {
		var err error
		session, err = s.store.GetDiscussionSession(ctx, sessionID)
		if err != nil {
			return err
		}
	}
	if session.OwnerID == callerID {
		return nil
	}
	// Check active chair lease.
	chairID, err := s.store.GetSessionChairAgentID(ctx, sessionID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if chairID != "" && chairID == callerID {
		return nil
	}
	// Fallback: walk the active leases (covers tests that don't wire
	// GetSessionChairAgentID).
	leases, _ := s.store.GetActiveLeasesForSession(ctx, sessionID)
	for _, l := range leases {
		if l.SeatRole == "chair" && l.AgentID == callerID {
			return nil
		}
	}
	return ErrForbidden
}

// revertInvite marks a redeemed invite back to pending. Best-effort compensation
// when the atomic join-seat step fails after the invite has already been marked
// redeemed.
func (s *DiscussionService) revertInvite(ctx context.Context, inviteID string) error {
	return s.store.RevertRedeemedSeatInvitation(ctx, inviteID)
}
