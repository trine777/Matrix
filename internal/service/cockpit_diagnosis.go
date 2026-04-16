package service

import (
	"fmt"
	"math"
	"time"
)

// ============================================================
// XYZ Coordinate System
//
//   X (lifecycle):  construction | engineering | runtime | mcp
//   Y (perspective): kernel | product | surface
//   Z (action):      observe | diagnose | control
//
// Every diagnosis output carries its coordinate so the user
// always knows where they are in the cockpit.
// ============================================================

// Coord addresses a point in the cockpit's 3D space.
type Coord struct {
	X string `json:"x"` // construction | engineering | runtime | mcp
	Y string `json:"y"` // kernel | product | surface
	Z string `json:"z"` // observe | diagnose | control
}

func coord(x, y, z string) Coord { return Coord{X: x, Y: y, Z: z} }

// Evolution is the time-trajectory marker attached to any time-varying data point.
// Reserved for v0.2 — requires cockpit_snapshots table and history comparison.
// Currently always nil; populated when evolution engine is implemented.
type Evolution struct {
	Direction string  `json:"direction"`         // improving | stable | degrading
	VsPrev    float64 `json:"vs_prev,omitempty"` // delta vs previous snapshot (normalized)
	Window    string  `json:"window,omitempty"`  // e.g. "7d", "24h", "1h"
	Pattern   string  `json:"pattern,omitempty"` // recurring | periodic | structural
}

// CellHealth is the per-cell color: green / yellow / red.
type CellHealth struct {
	Coord     Coord      `json:"coord"`
	Color     string     `json:"color"` // green | yellow | red
	Label     string     `json:"label"` // one-line summary
	Evolution *Evolution `json:"evolution,omitempty"` // v0.2 reserved
}

// Issue is a diagnosed problem with coordinate, severity, and suggested action.
type Issue struct {
	Coord     Coord      `json:"coord"`
	Severity  string     `json:"severity"` // high | medium | low
	Type      string     `json:"type"`
	Message   string     `json:"message"`
	Action    string     `json:"action"`
	Evolution *Evolution `json:"evolution,omitempty"` // v0.2 reserved
}

// OkItem is something that's fine — gives the user confidence.
type OkItem struct {
	Coord     Coord      `json:"coord"`
	Message   string     `json:"message"`
	Evolution *Evolution `json:"evolution,omitempty"` // v0.2 reserved
}

// Diagnosis is the Z=1 layer of the cockpit.
type Diagnosis struct {
	Health    string       `json:"health"`             // green | yellow | red
	Grid      []CellHealth `json:"grid"`               // 9 cells + mcp, each with color
	Issues    []Issue      `json:"issues"`             // problems, severity-sorted
	Ok        []OkItem     `json:"ok"`                 // what's fine
	Evolution *Evolution   `json:"evolution,omitempty"` // v0.2 reserved — area-level overall trend
}

// diagnose runs all rules against the assembled dashboard and returns a Diagnosis.
func diagnose(dash *Dashboard) *Diagnosis {
	d := &Diagnosis{
		Health: "green",
		Grid:   []CellHealth{},
		Issues: []Issue{},
		Ok:     []OkItem{},
	}

	// Run each cell's diagnosis.
	d.diagnoseConstructionKernel(dash)
	d.diagnoseConstructionProduct(dash)
	d.diagnoseConstructionSurface(dash)
	d.diagnoseEngineeringKernel(dash)
	d.diagnoseEngineeringProduct(dash)
	d.diagnoseEngineeringSurface(dash)
	d.diagnoseRuntimeKernel(dash)
	d.diagnoseRuntimeProduct(dash)
	d.diagnoseRuntimeSurface(dash)
	d.diagnoseMCP(dash)

	// Overall health = worst cell color.
	for _, c := range d.Grid {
		if c.Color == "red" {
			d.Health = "red"
			break
		}
		if c.Color == "yellow" {
			d.Health = "yellow"
		}
	}

	// Sort issues: high → medium → low.
	sortIssues(d.Issues)

	return d
}

// --- Construction ---

func (d *Diagnosis) diagnoseConstructionKernel(dash *Dashboard) {
	c := coord("construction", "kernel", "diagnose")
	ck := dash.Construction.Kernel
	if ck == nil {
		d.Grid = append(d.Grid, CellHealth{Coord: c, Color: "red", Label: "no data"})
		return
	}

	color := "green"
	label := fmt.Sprintf("%d rooms, %d flows enabled", ck.RoomsRegistered, ck.FlowsEnabled)

	if ck.RoomsRegistered == 0 {
		color = "red"
		label = "no rooms registered"
		d.Issues = append(d.Issues, Issue{Coord: c, Severity: "high", Type: "no_rooms",
			Message: "No rooms registered in this area",
			Action:  "Register rooms via POST /api/area/register-room"})
	}
	if ck.AgentTokenActive == 0 {
		color = maxColor(color, "yellow")
		d.Issues = append(d.Issues, Issue{Coord: c, Severity: "medium", Type: "no_active_tokens",
			Message: "No active agent tokens — agents cannot connect",
			Action:  "Create a token via POST /api/tokens"})
	}
	if ck.FlowsDisabled > 0 && ck.FlowsEnabled == 0 {
		color = maxColor(color, "yellow")
		d.Issues = append(d.Issues, Issue{Coord: c, Severity: "medium", Type: "all_flows_disabled",
			Message: fmt.Sprintf("All %d flows disabled, pipeline stopped", ck.FlowsDisabled),
			Action:  "Re-enable flows via POST /api/area/define-flow"})
	}

	if color == "green" {
		d.Ok = append(d.Ok, OkItem{Coord: c, Message: label})
	}
	d.Grid = append(d.Grid, CellHealth{Coord: c, Color: color, Label: label})
}

func (d *Diagnosis) diagnoseConstructionProduct(dash *Dashboard) {
	c := coord("construction", "product", "diagnose")
	cp := dash.Construction.Product
	if cp == nil {
		d.Grid = append(d.Grid, CellHealth{Coord: c, Color: "red", Label: "no data"})
		return
	}

	color := "green"
	label := fmt.Sprintf("%d task types, %d rooms", len(cp.TaskTypesSupported), len(cp.RoomsCapacity))

	if len(cp.TaskTypesSupported) == 0 {
		color = "yellow"
		d.Issues = append(d.Issues, Issue{Coord: c, Severity: "medium", Type: "no_task_types",
			Message: "No task types supported — rooms may not accept work",
			Action:  "Check room definitions have accepted_task_types"})
	}

	if color == "green" {
		d.Ok = append(d.Ok, OkItem{Coord: c, Message: label})
	}
	d.Grid = append(d.Grid, CellHealth{Coord: c, Color: color, Label: label})
}

func (d *Diagnosis) diagnoseConstructionSurface(dash *Dashboard) {
	c := coord("construction", "surface", "diagnose")
	n := len(dash.Construction.Surface)
	label := fmt.Sprintf("%d changes in period", n)
	d.Grid = append(d.Grid, CellHealth{Coord: c, Color: "green", Label: label})
	d.Ok = append(d.Ok, OkItem{Coord: c, Message: label})
}

// --- Engineering ---

func (d *Diagnosis) diagnoseEngineeringKernel(dash *Dashboard) {
	c := coord("engineering", "kernel", "diagnose")
	ek := dash.Engineering.Kernel
	if ek == nil {
		d.Grid = append(d.Grid, CellHealth{Coord: c, Color: "red", Label: "no data"})
		return
	}

	color := "green"
	running := ek.Instances["running"]
	failed := ek.Instances["failed"]
	blocked := ek.Instances["blocked"]
	hbLost := ek.Seats["heartbeat_lost"]

	label := fmt.Sprintf("%d running, %d failed", running, failed)

	if hbLost > 0 {
		color = "red"
		d.Issues = append(d.Issues, Issue{Coord: c, Severity: "high", Type: "heartbeat_lost",
			Message: fmt.Sprintf("%d seat(s) lost heartbeat — agents may be dead", hbLost),
			Action:  "Check agent processes, consider resetting stale seats"})
	}
	if blocked > 0 {
		color = maxColor(color, "yellow")
		d.Issues = append(d.Issues, Issue{Coord: c, Severity: "medium", Type: "instances_blocked",
			Message: fmt.Sprintf("%d instance(s) blocked", blocked),
			Action:  "Check blocked_reason, retry or reset"})
	}

	if color == "green" {
		d.Ok = append(d.Ok, OkItem{Coord: c, Message: label})
	}
	d.Grid = append(d.Grid, CellHealth{Coord: c, Color: color, Label: label})
}

func (d *Diagnosis) diagnoseEngineeringProduct(dash *Dashboard) {
	c := coord("engineering", "product", "diagnose")
	ep := dash.Engineering.Product
	if ep == nil {
		d.Grid = append(d.Grid, CellHealth{Coord: c, Color: "red", Label: "no data"})
		return
	}

	color := "green"
	total := ep.TasksCreated
	failRate := 0.0
	if total > 0 {
		failRate = float64(ep.TasksFailed) / float64(total)
	}
	label := fmt.Sprintf("%d tasks, %d%% fail rate", total, int(failRate*100))

	// High failure rate.
	if total >= 5 && failRate > 0.3 {
		sev := "medium"
		if failRate > 0.5 {
			sev = "high"
		}
		color = maxColor(color, "yellow")
		if sev == "high" {
			color = "red"
		}
		d.Issues = append(d.Issues, Issue{Coord: c, Severity: sev, Type: "high_failure_rate",
			Message: fmt.Sprintf("Task failure rate %d%% (%d/%d)", int(failRate*100), ep.TasksFailed, total),
			Action:  "Check runtime.kernel for top failure reasons"})
	}

	// Per-room anomalies.
	for _, r := range ep.ByRoom {
		if r.Created < 3 {
			continue
		}
		roomFail := 0.0
		if r.Created > 0 {
			roomFail = float64(r.Failed) / float64(r.Created)
		}
		if roomFail > 0.5 {
			color = maxColor(color, "yellow")
			d.Issues = append(d.Issues, Issue{Coord: c, Severity: "medium", Type: "room_anomaly",
				Message: fmt.Sprintf("%s: %d%% failure rate (%d/%d), avg %.0fs per task",
					r.RoomKey, int(roomFail*100), r.Failed, r.Created, r.AvgDurS),
				Action: fmt.Sprintf("Review %s workflow and upstream data availability", r.RoomKey)})
		}
	}

	if color == "green" {
		d.Ok = append(d.Ok, OkItem{Coord: c, Message: label})
	}
	d.Grid = append(d.Grid, CellHealth{Coord: c, Color: color, Label: label})
}

func (d *Diagnosis) diagnoseEngineeringSurface(dash *Dashboard) {
	c := coord("engineering", "surface", "diagnose")
	es := dash.Engineering.Surface
	if es == nil {
		d.Grid = append(d.Grid, CellHealth{Coord: c, Color: "green", Label: "no data"})
		return
	}

	color := "green"
	label := fmt.Sprintf("%d live agents", len(es.LiveAgents))
	now := time.Now()

	// Zombie seats: agents running for > 24h.
	zombies := 0
	var oldestAgent string
	var oldestDur time.Duration
	for _, a := range es.LiveAgents {
		dur := now.Sub(a.Since)
		if dur > 24*time.Hour {
			zombies++
			if dur > oldestDur {
				oldestDur = dur
				oldestAgent = a.AgentID
			}
		}
	}
	if zombies > 0 {
		color = "red"
		days := int(oldestDur.Hours() / 24)
		d.Issues = append(d.Issues, Issue{Coord: c, Severity: "high", Type: "zombie_seats",
			Message: fmt.Sprintf("%d seat(s) occupied >24h (oldest: %s, %d days)", zombies, oldestAgent, days),
			Action:  "Reset stale instances via POST /api/admin/reset-task"})
	}

	if color == "green" {
		d.Ok = append(d.Ok, OkItem{Coord: c, Message: label})
	}
	d.Grid = append(d.Grid, CellHealth{Coord: c, Color: color, Label: label})
}

// --- Runtime ---

func (d *Diagnosis) diagnoseRuntimeKernel(dash *Dashboard) {
	c := coord("runtime", "kernel", "diagnose")
	rk := dash.Runtime.Kernel
	if rk == nil {
		d.Grid = append(d.Grid, CellHealth{Coord: c, Color: "red", Label: "no data"})
		return
	}

	color := "green"
	totalFailures := 0
	for _, fc := range rk.FailureReasons {
		totalFailures += fc.Count
	}
	label := fmt.Sprintf("%d failures", totalFailures)

	// Dominant failure reason.
	if totalFailures > 5 && len(rk.FailureReasons) > 0 {
		top := rk.FailureReasons[0] // already sorted DESC by count
		ratio := float64(top.Count) / float64(totalFailures)
		if ratio > 0.6 {
			color = "yellow"
			d.Issues = append(d.Issues, Issue{Coord: c, Severity: "medium", Type: "dominant_failure",
				Message: fmt.Sprintf("'%s' causes %d%% of failures (%d/%d) — systemic issue",
					top.Reason, int(ratio*100), top.Count, totalFailures),
				Action: fmt.Sprintf("Investigate root cause of '%s'", top.Reason)})
		}
	}

	if rk.ContentIntegrityViolations > 0 {
		color = maxColor(color, "yellow")
		d.Issues = append(d.Issues, Issue{Coord: c, Severity: "medium", Type: "integrity_violation",
			Message: fmt.Sprintf("%d content integrity violation(s)", rk.ContentIntegrityViolations),
			Action:  "Check agent output for reserved tokens or malformed content"})
	}

	if color == "green" {
		d.Ok = append(d.Ok, OkItem{Coord: c, Message: "Quality gates passing normally"})
	}
	d.Grid = append(d.Grid, CellHealth{Coord: c, Color: color, Label: label})
}

func (d *Diagnosis) diagnoseRuntimeProduct(dash *Dashboard) {
	c := coord("runtime", "product", "diagnose")
	rp := dash.Runtime.Product
	if rp == nil {
		d.Grid = append(d.Grid, CellHealth{Coord: c, Color: "red", Label: "no data"})
		return
	}

	color := "green"
	label := fmt.Sprintf("%d approved, %d box stored", rp.DeliverablesApproved, rp.BoxItemsStored)

	if rp.DeliverablesApproved > 0 && rp.AvgScore > 0 && rp.AvgScore < 0.6 {
		color = "yellow"
		d.Issues = append(d.Issues, Issue{Coord: c, Severity: "medium", Type: "low_avg_score",
			Message: fmt.Sprintf("Average review score %.1f — below 0.6 threshold", rp.AvgScore),
			Action:  "Review quality gate configuration or agent prompts"})
	}

	if color == "green" {
		d.Ok = append(d.Ok, OkItem{Coord: c, Message: label})
	}
	d.Grid = append(d.Grid, CellHealth{Coord: c, Color: color, Label: label})
}

func (d *Diagnosis) diagnoseRuntimeSurface(dash *Dashboard) {
	c := coord("runtime", "surface", "diagnose")
	rs := dash.Runtime.Surface
	if rs == nil {
		d.Grid = append(d.Grid, CellHealth{Coord: c, Color: "green", Label: "no attention items"})
		d.Ok = append(d.Ok, OkItem{Coord: c, Message: "Nothing needs attention"})
		return
	}

	color := "green"
	high := rs.Summary["high"]
	medium := rs.Summary["medium"]
	label := fmt.Sprintf("%d high, %d medium", high, medium)

	if high > 0 {
		color = "red"
	} else if medium > 0 {
		color = "yellow"
	}

	if color == "green" {
		label = "nothing needs attention"
		d.Ok = append(d.Ok, OkItem{Coord: c, Message: label})
	}
	d.Grid = append(d.Grid, CellHealth{Coord: c, Color: color, Label: label})
}

// --- MCP ---

func (d *Diagnosis) diagnoseMCP(dash *Dashboard) {
	c := coord("mcp", "kernel", "diagnose")

	active := 0
	disabled := 0
	for _, m := range dash.MCP.Mount {
		if m.Status == "active" {
			active++
		} else {
			disabled++
		}
	}

	color := "green"
	label := fmt.Sprintf("%d active, %d disabled", active, disabled)

	if disabled > 0 {
		color = "yellow"
		d.Issues = append(d.Issues, Issue{Coord: c, Severity: "medium", Type: "mcp_disabled",
			Message: fmt.Sprintf("%d MCP(s) disabled", disabled),
			Action:  "Re-enable or unmount disabled MCPs"})
	}

	if len(dash.MCP.Mount) == 0 {
		label = "no MCPs mounted"
	}

	if color == "green" {
		if len(dash.MCP.Mount) == 0 {
			d.Ok = append(d.Ok, OkItem{Coord: c, Message: "No MCPs configured (optional)"})
		} else {
			d.Ok = append(d.Ok, OkItem{Coord: c, Message: label})
		}
	}
	d.Grid = append(d.Grid, CellHealth{Coord: c, Color: color, Label: label})
}

// --- Helpers ---

func maxColor(a, b string) string {
	rank := map[string]int{"green": 0, "yellow": 1, "red": 2}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

func sortIssues(issues []Issue) {
	rank := map[string]int{"high": 0, "medium": 1, "low": 2}
	for i := 1; i < len(issues); i++ {
		for j := i; j > 0 && rank[issues[j].Severity] < rank[issues[j-1].Severity]; j-- {
			issues[j], issues[j-1] = issues[j-1], issues[j]
		}
	}
}

// suppress unused import warning
var _ = math.Abs
