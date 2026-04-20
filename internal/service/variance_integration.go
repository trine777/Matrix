// F1 variance integration bridge.
//
// Bridges PluginService (kernel routing + node lifecycle) to the pure
// variance package (chooser / aggregator / evolution_requests) without the
// plugin layer depending on the variance service internals.
//
// Both hooks are NIL-SAFE and OFF-BY-DEFAULT. Two env flags gate them:
//
//   MATRIX_VARIANCE_CHOOSER_ENABLED=true   → EnterRoom consults chooser
//                                            when the room's evolution
//                                            block sets pre_route_enabled.
//   MATRIX_VARIANCE_METRICS_ENABLED=true   → FinishNode records outcomes
//                                            into the aggregator.
//
// Rollback: unset either env var, or call the Set* methods with nil to
// unwire the bridge at runtime.
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/windborneos/matrix/internal/service/variance"
)

// VarianceBridge is the plugin-layer façade over the variance package.
// Keep this small — the plugin layer should only ever call these methods.
type VarianceBridge struct {
	ChooserEnabled bool
	MetricsEnabled bool

	ER  *variance.EvolutionRequestService
	Agg *variance.Aggregator
}

// PreRouteDecision is the output of the chooser bridge.
// ChosenPath == "" means the caller must fall back to legacy selection.
type PreRouteDecision struct {
	ChosenPath        string
	VerdictSnapshot   []byte // JSON; persisted in task_instances.audit_meta
	FallbackApplied   string // marginal | fail | ""
	EvolutionRequestID string
	// FailReason is populated when on_request_fallback=fail and the verdict
	// was request_evolution. Caller should refuse EnterRoom.
	FailReason string
}

// PreRoute consults the chooser when all gates allow it:
//   1. bridge is non-nil AND ChooserEnabled
//   2. room has a non-empty evolution block with pre_route_enabled=true
// Otherwise returns a zero-value decision (ChosenPath == "") — caller
// falls back to its existing path-dispatch logic.
//
// If verdict == request_evolution:
//   - logs an evolution_request via ER (idempotent on gap_hash)
//   - applies on_request_fallback:
//       "marginal" (default) → ChosenPath = top-scored binding, FallbackApplied="marginal"
//       "fail"               → FailReason populated, caller must reject
func (b *VarianceBridge) PreRoute(
	ctx context.Context,
	room *RoomDefinition,
	pathRefs []RoomPathRef,
	pathHint string,
	taskTags []string,
	taskID string,
) PreRouteDecision {
	if b == nil || !b.ChooserEnabled {
		return PreRouteDecision{}
	}
	ev := extractEvolutionConfig(room)
	if ev == nil || !ev.PreRouteEnabled {
		return PreRouteDecision{}
	}

	bindings := bindingsFromRoom(pathRefs)
	cfg := variance.DefaultConfig()
	if ev.ChooserAgentTier != "" {
		cfg.Tier = ev.ChooserAgentTier
	}
	dec := variance.Choose(
		variance.TaskContext{Tags: taskTags, PathHint: pathHint},
		bindings,
		cfg,
	)
	snap, _ := json.Marshal(dec)

	out := PreRouteDecision{VerdictSnapshot: snap}

	switch dec.Verdict {
	case variance.VerdictRoute, variance.VerdictMarginalRoute:
		if wfID, ok := workflowTemplateIDFor(pathRefs, dec.ChosenPathID); ok {
			out.ChosenPath = wfID
		}
		if dec.Verdict == variance.VerdictMarginalRoute {
			out.FallbackApplied = "marginal"
		}

	case variance.VerdictRequestEvolution:
		// Persist the gap so the admin dashboard + future auto-loop can see it.
		if b.ER != nil {
			if req, err := b.ER.Ingest(ctx, variance.UpsertEvolutionRequestInput{
				IDGenerator:         nil, // service falls back to default
				RoomDefinitionID:    room.RoomDefinitionID,
				GapHash:             variance.GapHash(dec.ChosenPathID, dec.Reason, ""),
				GapDescription:      dec.Reason,
				ClosestPathID:       topScoredPathID(dec.ScoredBindings),
				RecommendedKind:     "",
				MetaWorkerReasoning: "",
				SourceTaskID:        taskID,
			}); err == nil && req != nil {
				out.EvolutionRequestID = req.RequestID
			}
		}

		fallback := strings.ToLower(strings.TrimSpace(ev.OnRequestFallback))
		if fallback == "" {
			fallback = "marginal"
		}
		switch fallback {
		case "fail":
			out.FailReason = fmt.Sprintf("request_evolution_pending: %s", dec.Reason)
			out.FallbackApplied = "fail"
		default: // marginal
			if top := topScoredPathID(dec.ScoredBindings); top != "" {
				if wfID, ok := workflowTemplateIDFor(pathRefs, top); ok {
					out.ChosenPath = wfID
				}
			}
			out.FallbackApplied = "marginal"
		}
	}
	return out
}

// RecordWorkflowOutcome is called by the plugin layer when an instance
// reaches a terminal branch. No-op when the bridge is off.
func (b *VarianceBridge) RecordWorkflowOutcome(
	ctx context.Context,
	roomDefID, pathID string,
	success bool,
	failureKind variance.FailureKind,
	failureReason string,
	durationMS int64,
	taskID, instanceID string,
) {
	if b == nil || !b.MetricsEnabled || b.Agg == nil {
		return
	}
	// Best-effort: logging is the caller's concern. Errors here shouldn't
	// block the request path; we swallow.
	_ = b.Agg.RecordWorkflowRun(ctx, variance.RunOutcome{
		RoomDefinitionID: roomDefID,
		PathID:           pathID,
		Success:          success,
		DurationMS:       durationMS,
		FailureKind:      failureKind,
		FailureReason:    failureReason,
		TaskID:           taskID,
		InstanceID:       instanceID,
	})
}

// --- helpers ---

// RoomPathRef mirrors the fields plugin.go parses from workflow_paths; kept
// here to avoid duplicating the anonymous struct shape.
type RoomPathRef struct {
	PathID             string  `json:"path_id"`
	WorkflowTemplateID string  `json:"workflow_template_id"`
	Priority           *int    `json:"priority"`
	Tags               []string `json:"tags"`
	Maturity           string  `json:"maturity"`
	IsDefault          bool    `json:"is_default"`
	AutoMetrics        map[string]interface{} `json:"auto_metrics"`
	FeedbackMetrics    map[string]interface{} `json:"feedback_metrics"`
}

// evolutionConfig mirrors the emitter's room.evolution JSON.
type evolutionConfig struct {
	PreRouteEnabled    bool   `json:"pre_route_enabled"`
	ChooserAgentTier   string `json:"chooser_agent_tier"`
	MetaWorkerURL      string `json:"meta_worker_url"`
	OnRequestFallback  string `json:"on_request_fallback"`
	HibernateOnRequest bool   `json:"hibernate_on_request"`
}

// extractEvolutionConfig reads the evolution block from dispatch_rules.variance.
// Until we promote evolution to a first-class column, the emitter parks the
// block here so register-room can carry it through unchanged. Malformed data
// at any level is treated as "feature absent" rather than an error.
func extractEvolutionConfig(room *RoomDefinition) *evolutionConfig {
	if room == nil || len(room.DispatchRules) == 0 {
		return nil
	}
	var wrapper struct {
		Variance struct {
			Evolution evolutionConfig `json:"evolution"`
		} `json:"variance"`
	}
	if err := json.Unmarshal(room.DispatchRules, &wrapper); err != nil {
		return nil
	}
	return &wrapper.Variance.Evolution
}

// bindingsFromRoom builds chooser inputs from the parsed workflow_paths entries.
func bindingsFromRoom(refs []RoomPathRef) []variance.PathBinding {
	out := make([]variance.PathBinding, len(refs))
	for i, r := range refs {
		priority := 10
		if r.Priority != nil {
			priority = *r.Priority
		}
		b := variance.PathBinding{
			PathID:             r.PathID,
			WorkflowTemplateID: r.WorkflowTemplateID,
			Priority:           priority,
			Tags:               r.Tags,
			Maturity:           r.Maturity,
			IsDefault:          r.IsDefault,
		}
		if m := r.AutoMetrics; m != nil {
			b.RunsTotal = intField(m, "runs_total")
			b.SuccessCount = intField(m, "success_count")
			b.DesignFailCount = intField(m, "design_failure_count")
			b.ExternalFailCount = intField(m, "external_failure_count")
			b.UnknownFailCount = intField(m, "unknown_failure_count")
		}
		if m := r.FeedbackMetrics; m != nil {
			b.QualityAvg = floatField(m, "quality_avg")
			b.UsefulnessAvg = floatField(m, "usefulness_avg")
			b.SampleCount = intField(m, "sample_count")
		}
		out[i] = b
	}
	return out
}

func workflowTemplateIDFor(refs []RoomPathRef, pathID string) (string, bool) {
	for _, r := range refs {
		if r.PathID == pathID {
			return r.WorkflowTemplateID, true
		}
	}
	return "", false
}

func topScoredPathID(scored []variance.ScoredBinding) string {
	if len(scored) == 0 {
		return ""
	}
	return scored[0].PathID
}

func intField(m map[string]interface{}, key string) int {
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	}
	return 0
}

func floatField(m map[string]interface{}, key string) float64 {
	switch v := m[key].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	}
	return 0
}

// elapsedMS converts a started-at / ended-at pair to duration ms. Returns 0
// when either side is zero — used to avoid reporting bogus latencies for
// restored instances.
func elapsedMS(started, ended time.Time) int64 {
	if started.IsZero() || ended.IsZero() || !ended.After(started) {
		return 0
	}
	return ended.Sub(started).Milliseconds()
}
