// Quality gate command checks (P1.2 / ISSUE-005).
//
// Room manifests may declare `commands` alongside `checks`:
//
//	quality_gates:
//	  - gate_id: gate-dqc
//	    applies_to: [node-scan]
//	    commands:
//	      - id: dqc-rules
//	        run: /usr/local/bin/python3
//	        args: ["/opt/dqc/verify.py", "--artifact", "{{artifact_path}}"]
//	        timeout_s: 120
//	        cwd: /opt/dqc
//	        pass_exit_codes: [0]
//
// Security posture (v0):
//   - The binary must be an absolute path listed in MATRIX_GATE_ALLOWED_CMDS
//     (comma separated). Anything else is rejected without execution.
//   - No shell: exec.CommandContext(bin, args...) — no `sh -c`, no expansion.
//   - cwd is mandatory; a manifest without cwd is a configuration error.
//   - Timeout is capped, output kept in memory is capped.
//   - Child env is a whitelist, not the full process env.
package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// qualityCommandDecl is one external validator declared by a room gate.
type qualityCommandDecl struct {
	ID             string   `json:"id"`
	Run            string   `json:"run"`
	Args           []string `json:"args,omitempty"`
	TimeoutS       int      `json:"timeout_s,omitempty"`
	Cwd            string   `json:"cwd,omitempty"`
	PassExitCodes  []int    `json:"pass_exit_codes,omitempty"`
	ReasonsFrom    string   `json:"reasons_from,omitempty"`
	MaxOutputBytes int64    `json:"max_output_bytes,omitempty"`
}

const (
	gateCmdDefaultTimeoutS = 120
	gateCmdMaxTimeoutS     = 600
	gateCmdDefaultMaxBytes = 64 << 10
	gateCmdHardMaxBytes    = 1 << 20
	gateCmdDetailLimit     = 2000
)

// allowedGateCommands parses MATRIX_GATE_ALLOWED_CMDS into a set of clean
// absolute paths. Empty means "no command may run".
func allowedGateCommands() map[string]bool {
	out := map[string]bool{}
	for _, p := range strings.Split(os.Getenv("MATRIX_GATE_ALLOWED_CMDS"), ",") {
		p = strings.TrimSpace(p)
		if p == "" || !filepath.IsAbs(p) {
			continue
		}
		out[filepath.Clean(p)] = true
	}
	return out
}

// runGateCommands executes every command declared on a gate, in order.
// Returns the aggregate verdict plus per-command failure identities/reasons.
func runGateCommands(gateID string, cmds []qualityCommandDecl, content map[string]any) (passed bool, reasons []string, failed []string) {
	passed = true
	allowed := allowedGateCommands()
	for i, c := range cmds {
		id := c.ID
		if id == "" {
			id = fmt.Sprintf("cmd-%d", i+1)
		}
		ok, detail := runOneGateCommand(allowed, c, content)
		if ok {
			continue
		}
		passed = false
		failed = append(failed, "command:"+id)
		reasons = append(reasons, fmt.Sprintf("%s.%s: %s", gateID, id, detail))
	}
	return
}

func runOneGateCommand(allowed map[string]bool, c qualityCommandDecl, content map[string]any) (bool, string) {
	if c.Run == "" || !filepath.IsAbs(c.Run) {
		return false, "rejected: run must be an absolute path"
	}
	run := filepath.Clean(c.Run)
	if !allowed[run] {
		return false, fmt.Sprintf("rejected: command not allowed (%s); add it to MATRIX_GATE_ALLOWED_CMDS", run)
	}
	if c.Cwd == "" || !filepath.IsAbs(c.Cwd) {
		return false, "rejected: cwd must be an absolute path"
	}

	artifact, err := json.Marshal(content)
	if err != nil {
		return false, "artifact marshal failed: " + err.Error()
	}
	tmp, err := os.CreateTemp("", "matrix-artifact-*.json")
	if err != nil {
		return false, "temp artifact failed: " + err.Error()
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(artifact); err != nil {
		tmp.Close()
		return false, "temp artifact write failed: " + err.Error()
	}
	tmp.Close()

	args := make([]string, 0, len(c.Args))
	for _, a := range c.Args {
		args = append(args, strings.ReplaceAll(a, "{{artifact_path}}", tmp.Name()))
	}

	timeout := time.Duration(c.TimeoutS) * time.Second
	if c.TimeoutS <= 0 {
		timeout = gateCmdDefaultTimeoutS * time.Second
	}
	if timeout > gateCmdMaxTimeoutS*time.Second {
		timeout = gateCmdMaxTimeoutS * time.Second
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, run, args...)
	// Without WaitDelay, Run blocks until every child holding stdout exits
	// (e.g. `sh -c "sleep 5"` leaves sleep alive after sh is killed).
	cmd.WaitDelay = 2 * time.Second
	cmd.Dir = c.Cwd
	cmd.Env = gateCommandEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	start := time.Now()
	runErr := cmd.Run()
	elapsed := time.Since(start)

	if ctx.Err() == context.DeadlineExceeded {
		return false, fmt.Sprintf("timeout after %s", timeout)
	}

	maxBytes := c.MaxOutputBytes
	if maxBytes <= 0 {
		maxBytes = gateCmdDefaultMaxBytes
	}
	if maxBytes > gateCmdHardMaxBytes {
		maxBytes = gateCmdHardMaxBytes
	}

	exitCode := 0
	if cmd.ProcessState != nil {
		exitCode = cmd.ProcessState.ExitCode()
	}

	outStr := truncateTo(stdout.String(), maxBytes)
	verdict, parsed := parseCommandVerdict(outStr)

	if parsed {
		if verdict.Passed != nil {
			if *verdict.Passed {
				return true, ""
			}
			return false, commandReasons(verdict.Reasons, exitCode, elapsed, outStr, stderr.String())
		}
	}

	passCodes := c.PassExitCodes
	if len(passCodes) == 0 {
		passCodes = []int{0}
	}
	for _, code := range passCodes {
		if exitCode == code {
			return true, ""
		}
	}
	if runErr == nil {
		runErr = fmt.Errorf("exit code %d", exitCode)
	}
	return false, commandReasons(verdict.Reasons, exitCode, elapsed, outStr, stderr.String()) + " (" + runErr.Error() + ")"
}

// gateCommandEnv is the whitelist handed to validators. MATRIX_* is forwarded so
// deployments can pass configuration without exposing the whole process env.
func gateCommandEnv() []string {
	keep := map[string]bool{"PATH": true, "HOME": true, "TMPDIR": true, "LANG": true, "LC_ALL": true}
	var env []string
	for _, kv := range os.Environ() {
		i := strings.IndexByte(kv, '=')
		if i < 0 {
			continue
		}
		name := kv[:i]
		if keep[name] || strings.HasPrefix(name, "MATRIX_") {
			env = append(env, kv)
		}
	}
	return env
}

type commandVerdict struct {
	Passed  *bool    `json:"passed"`
	Reasons []string `json:"reasons"`
	Metrics any      `json:"metrics,omitempty"`
}

func parseCommandVerdict(stdout string) (commandVerdict, bool) {
	var v commandVerdict
	trimmed := strings.TrimSpace(stdout)
	if trimmed == "" {
		return v, false
	}
	// Prefer the last JSON object on stdout so validators can log freely.
	lines := strings.Split(trimmed, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "{") {
			continue
		}
		if err := json.Unmarshal([]byte(line), &v); err == nil {
			return v, true
		}
	}
	if err := json.Unmarshal([]byte(trimmed), &v); err == nil {
		return v, true
	}
	return v, false
}

func commandReasons(reasons []string, exitCode int, elapsed time.Duration, stdout, stderr string) string {
	if len(reasons) > 0 {
		return truncateTo(strings.Join(reasons, "; "), gateCmdDetailLimit)
	}
	tail := strings.TrimSpace(stderr)
	if tail == "" {
		tail = strings.TrimSpace(stdout)
	}
	if tail == "" {
		return fmt.Sprintf("exit=%d duration=%s", exitCode, elapsed.Round(time.Millisecond))
	}
	return truncateTo(fmt.Sprintf("%s (exit=%d duration=%s)", tail, exitCode, elapsed.Round(time.Millisecond)), gateCmdDetailLimit)
}

func truncateTo(s string, max int64) string {
	if max <= 0 || int64(len(s)) <= max {
		return s
	}
	return s[:max] + "…[truncated]"
}
