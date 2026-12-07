// Contract types consumed by the core contract builder.
//
// These used to live in area.go (platform layer), which made the kernel
// depend on a platform type. `MCPBrief` is part of TaskContract, so it
// belongs to the core side of the boundary (see
// docs/_process/ops/2026-12-04-service-boundary-map.md).
package service

import (
	"encoding/json"
	"time"
)

// MCPBrief is the minimal MCP info injected into task contracts.
type MCPBrief struct {
	MCPKey   string          `json:"mcp_key"`
	MCPType  string          `json:"mcp_type"`
	Endpoint string          `json:"endpoint"`
	Config   json.RawMessage `json:"config,omitempty"`
}

// MCPBriefInfo is the public-facing MCP view (no config/credentials).
type MCPBriefInfo struct {
	AreaID    string    `json:"area_id"`
	MCPKey    string    `json:"mcp_key"`
	MCPType   string    `json:"mcp_type"`
	Endpoint  string    `json:"endpoint"`
	Status    string    `json:"status"`
	MountedAt time.Time `json:"mounted_at"`
}
