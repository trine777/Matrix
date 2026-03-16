package domain

import "time"

// --- Auth Registry (§9) ---

type AuthRegistry struct {
	AgentID          string     `json:"agent_id"`
	RoomDefinitionID string     `json:"room_definition_id"`
	CredentialHash   string     `json:"credential_hash"`
	Status           AuthStatus `json:"status"`
	GrantedAt        time.Time  `json:"granted_at"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
}

// --- Review ACL (§10) ---

type ReviewACL struct {
	ReviewerID       string     `json:"reviewer_id"`
	RoomDefinitionID string     `json:"room_definition_id"`
	Status           AuthStatus `json:"status"`
	GrantedAt        time.Time  `json:"granted_at"`
}
