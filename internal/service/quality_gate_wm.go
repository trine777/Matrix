// World-model structural gate (WM → Matrix).
//
// Room manifests may attach a `world_model` block to any quality gate:
//
//	quality_gates:
//	  - gate_id: gate-structure
//	    applies_to: [node-build]
//	    world_model:
//	      domain: windborne            # wm world to consult
//	      mode: soft                   # soft (default) | hard
//	      min_health: 60               # hard: fail when health.score < min_health
//	      block_on: [critical]         # hard: fail when any action has these priorities
//	      max_advisories: 5            # how many wm actions to surface (default 5)
//	      fail_closed: false           # hard: wm unreachable → fail (default: fail-open)
//
// At finish-node, Matrix calls `GET {MATRIX_WM_URL}/api/v1/world/{domain}/guidance`
// forwarding the trace-contract headers (X-Trace-ID / X-Caller-ID / ...).
//
// Semantics:
//   - soft: never blocks. Health + top actions are attached to the finish-node
//     response (`world_model_gate`) and to gate_result for audit, so the agent
//     and the reviewer see the structural advice.
//   - hard: violations (health below min, blocking priorities present) become
//     regular gate reasons → existing BRANCH 4c retry / 4d fail paths.
//   - wm unavailable / not configured: soft → advisory only; hard → fail-open
//     with a warning unless fail_closed=true.
//
// Matrix never interprets the graph itself — wm is the SoR for structure;
// Matrix only enforces the verdict thresholds declared in the manifest.
package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// --- manifest decl ---

type wmGateDecl struct {
	Domain        string   `json:"domain"`
	Mode          string   `json:"mode,omitempty"` // soft | hard
	MinHealth     int      `json:"min_health,omitempty"`
	BlockOn       []string `json:"block_on,omitempty"`
	MaxAdvisories int      `json:"max_advisories,omitempty"`
	FailClosed    bool     `json:"fail_closed,omitempty"`
}

const (
	wmGateModeSoft          = "soft"
	wmGateModeHard          = "hard"
	wmGateDefaultAdvisories = 5
	wmGateMaxAdvisories     = 20
)

// --- wm client ---

// WMGuidance mirrors world-model's ProductionGuidance (src/api/guidance.ts).
type WMGuidance struct {
	Domain string `json:"domain"`
	Health struct {
		Score   int    `json:"score"`
		Label   string `json:"label"`
		Summary string `json:"summary"`
	} `json:"health"`
	Actions []struct {
		Priority string `json:"priority"`
		Title    string `json:"title"`
		Reason   string `json:"reason"`
		Source   string `json:"source"`
	} `json:"actions"`
	Insights      []string `json:"insights"`
	NextIteration *string  `json:"next_iteration"`
}

// WorldModelClient fetches guidance for a wm domain.
type WorldModelClient interface {
	Guidance(ctx context.Context, domain string) (*WMGuidance, error)
}

// HTTPWorldModelClient calls the world-model REST API.
type HTTPWorldModelClient struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// NewWorldModelClientFromEnv returns a client configured by MATRIX_WM_URL /
// MATRIX_WM_API_KEY / MATRIX_WM_TIMEOUT_MS, or nil when MATRIX_WM_URL is unset.
func NewWorldModelClientFromEnv() *HTTPWorldModelClient {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("MATRIX_WM_URL")), "/")
	if base == "" {
		return nil
	}
	timeout := 3 * time.Second
	if v := os.Getenv("MATRIX_WM_TIMEOUT_MS"); v != "" {
		var ms int
		if _, err := fmt.Sscanf(v, "%d", &ms); err == nil && ms > 0 && ms <= 30000 {
			timeout = time.Duration(ms) * time.Millisecond
		}
	}
	return &HTTPWorldModelClient{
		BaseURL: base,
		APIKey:  strings.TrimSpace(os.Getenv("MATRIX_WM_API_KEY")),
		HTTP:    &http.Client{Timeout: timeout},
	}
}

func (c *HTTPWorldModelClient) Guidance(ctx context.Context, domain string) (*WMGuidance, error) {
	u := c.BaseURL + "/api/v1/world/" + url.PathEscape(domain) + "/guidance"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	// trace-contract v1: forward attribution so the three systems line up.
	t := TraceAttributionFrom(ctx)
	setIf := func(k, v string) {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	setIf("X-Trace-ID", t.TraceID)
	setIf("X-Caller-ID", t.CallerID)
	setIf("X-Agent-Framework", t.Framework)
	setIf("X-Agent-Model", t.Model)

	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 3 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wm guidance %s: http %d", domain, resp.StatusCode)
	}
	var g WMGuidance
	if err := json.Unmarshal(body, &g); err != nil {
		return nil, fmt.Errorf("wm guidance %s: decode: %w", domain, err)
	}
	return &g, nil
}

// --- result types ---

// WorldModelGateResult is surfaced on FinishNodeResp.world_model_gate.
type WorldModelGateResult struct {
	Passed bool                `json:"passed"`
	Gates  []WorldModelGateRun `json:"gates"`
}

// WorldModelGateRun is the outcome of one gate's world_model block.
type WorldModelGateRun struct {
	GateID      string            `json:"gate_id"`
	Domain      string            `json:"domain"`
	Mode        string            `json:"mode"`
	Passed      bool              `json:"passed"`
	Available   bool              `json:"available"`
	HealthScore *int              `json:"health_score,omitempty"`
	HealthLabel string            `json:"health_label,omitempty"`
	Summary     string            `json:"summary,omitempty"`
	Violations  []string          `json:"violations,omitempty"`
	Advisories  []WMGateAdvisory  `json:"advisories,omitempty"`
	Warning     string            `json:"warning,omitempty"`
	Counts      map[string]int    `json:"action_counts,omitempty"`
}

// WMGateAdvisory is one wm action surfaced to the agent.
type WMGateAdvisory struct {
	Priority string `json:"priority"`
	Title    string `json:"title"`
	Reason   string `json:"reason,omitempty"`
	Source   string `json:"source,omitempty"`
}

var errWMNotConfigured = errors.New("world-model client not configured (set MATRIX_WM_URL)")

// RunWorldModelGates evaluates every gate in qualityGatesRaw that applies to
// nodeID and declares a world_model block. Returns nil when no such gate
// exists (zero overhead for rooms that don't opt in).
//
// passed=false only when a hard gate is violated; reasons are formatted as
// "<gate_id>.wm: ..." and feed the existing retry/fail branches.
func RunWorldModelGates(
	ctx context.Context,
	client WorldModelClient,
	nodeID string,
	qualityGatesRaw json.RawMessage,
) (result *WorldModelGateResult, reasons []string) {
	if len(qualityGatesRaw) == 0 {
		return nil, nil
	}
	var gates []qualityGateDecl
	if err := json.Unmarshal(qualityGatesRaw, &gates); err != nil {
		return nil, nil
	}
	for _, g := range gates {
		if g.WorldModel == nil || !stringInList(g.AppliesTo, nodeID) {
			continue
		}
		if result == nil {
			result = &WorldModelGateResult{Passed: true}
		}
		run, rs := evalWorldModelGate(ctx, client, g.GateID, *g.WorldModel)
		result.Gates = append(result.Gates, run)
		if !run.Passed {
			result.Passed = false
			reasons = append(reasons, rs...)
		}
	}
	return result, reasons
}

func evalWorldModelGate(ctx context.Context, client WorldModelClient, gateID string, d wmGateDecl) (WorldModelGateRun, []string) {
	mode := strings.ToLower(strings.TrimSpace(d.Mode))
	if mode != wmGateModeHard {
		mode = wmGateModeSoft
	}
	run := WorldModelGateRun{GateID: gateID, Domain: d.Domain, Mode: mode, Passed: true}
	prefix := gateID + ".wm"

	if strings.TrimSpace(d.Domain) == "" {
		run.Warning = "world_model.domain missing in manifest"
		if mode == wmGateModeHard && d.FailClosed {
			run.Passed = false
			return run, []string{prefix + ": domain missing in manifest"}
		}
		return run, nil
	}

	var (
		g   *WMGuidance
		err error
	)
	if client == nil {
		err = errWMNotConfigured
	} else {
		g, err = client.Guidance(ctx, d.Domain)
	}
	if err != nil {
		run.Warning = "world-model unavailable: " + err.Error()
		if mode == wmGateModeHard && d.FailClosed {
			run.Passed = false
			return run, []string{prefix + ": world-model unavailable (fail_closed)"}
		}
		return run, nil
	}

	run.Available = true
	score := g.Health.Score
	run.HealthScore = &score
	run.HealthLabel = g.Health.Label
	run.Summary = g.Health.Summary

	maxAdv := d.MaxAdvisories
	if maxAdv <= 0 {
		maxAdv = wmGateDefaultAdvisories
	}
	if maxAdv > wmGateMaxAdvisories {
		maxAdv = wmGateMaxAdvisories
	}
	counts := map[string]int{}
	for _, a := range g.Actions {
		counts[a.Priority]++
		if len(run.Advisories) < maxAdv {
			run.Advisories = append(run.Advisories, WMGateAdvisory{
				Priority: a.Priority, Title: a.Title, Reason: truncateRunes(a.Reason, 300), Source: a.Source,
			})
		}
	}
	if len(counts) > 0 {
		run.Counts = counts
	}

	// Violations are computed for both modes (soft shows what *would* block),
	// but only hard mode turns them into failures.
	if d.MinHealth > 0 && score < d.MinHealth {
		run.Violations = append(run.Violations,
			fmt.Sprintf("health %d < min_health %d (%s)", score, d.MinHealth, g.Health.Label))
	}
	blockOn := d.BlockOn
	if mode == wmGateModeHard && len(blockOn) == 0 {
		blockOn = []string{"critical"}
	}
	for _, p := range blockOn {
		if n := counts[p]; n > 0 {
			run.Violations = append(run.Violations, fmt.Sprintf("%d %s action(s) open", n, p))
		}
	}

	if mode == wmGateModeHard && len(run.Violations) > 0 {
		run.Passed = false
		reasons := make([]string, 0, len(run.Violations))
		for _, v := range run.Violations {
			reasons = append(reasons, fmt.Sprintf("%s: %s [domain=%s]", prefix, v, d.Domain))
		}
		return run, reasons
	}
	return run, nil
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
