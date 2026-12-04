package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeValidator drops an executable /bin/sh script into a temp dir and
// returns its absolute path.
func writeValidator(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "validator")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatalf("write validator: %v", err)
	}
	return path
}

func TestGateCommand_PassesViaStdoutJSON(t *testing.T) {
	v := writeValidator(t, `echo '{"passed":true,"reasons":[],"metrics":{"rows":10}}'
exit 0`)
	t.Setenv("MATRIX_GATE_ALLOWED_CMDS", v)

	ok, detail := runOneGateCommand(allowedGateCommands(), qualityCommandDecl{
		ID: "dqc", Run: v, Cwd: t.TempDir(), TimeoutS: 10,
	}, map[string]any{"rows": 10})
	if !ok {
		t.Fatalf("expected pass, got %q", detail)
	}
}

func TestGateCommand_FailsWithReasons(t *testing.T) {
	v := writeValidator(t, `echo '{"passed":false,"reasons":["R42-05 占位价 code=110 value=999999"]}'
exit 1`)
	t.Setenv("MATRIX_GATE_ALLOWED_CMDS", v)

	ok, detail := runOneGateCommand(allowedGateCommands(), qualityCommandDecl{
		ID: "dqc", Run: v, Cwd: t.TempDir(),
	}, map[string]any{})
	if ok {
		t.Fatal("expected failure")
	}
	if !strings.Contains(detail, "R42-05") {
		t.Fatalf("reason should carry rule id, got %q", detail)
	}
}

func TestGateCommand_PassesViaExitCode(t *testing.T) {
	v := writeValidator(t, `echo "no json here"
exit 3`)
	t.Setenv("MATRIX_GATE_ALLOWED_CMDS", v)

	ok, detail := runOneGateCommand(allowedGateCommands(), qualityCommandDecl{
		ID: "legacy", Run: v, Cwd: t.TempDir(), PassExitCodes: []int{3},
	}, map[string]any{})
	if !ok {
		t.Fatalf("exit 3 should pass when declared, got %q", detail)
	}
}

func TestGateCommand_RejectsNonAllowlisted(t *testing.T) {
	v := writeValidator(t, `echo '{"passed":true}'`)
	// Deliberately allowlist something else.
	t.Setenv("MATRIX_GATE_ALLOWED_CMDS", "/bin/echo")

	ok, detail := runOneGateCommand(allowedGateCommands(), qualityCommandDecl{
		ID: "evil", Run: v, Cwd: t.TempDir(),
	}, map[string]any{})
	if ok {
		t.Fatal("non-allowlisted command must not run")
	}
	if !strings.Contains(detail, "not allowed") {
		t.Fatalf("expected allowlist rejection, got %q", detail)
	}
}

func TestGateCommand_RequiresCwd(t *testing.T) {
	v := writeValidator(t, `echo '{"passed":true}'`)
	t.Setenv("MATRIX_GATE_ALLOWED_CMDS", v)

	ok, detail := runOneGateCommand(allowedGateCommands(), qualityCommandDecl{
		ID: "nocwd", Run: v,
	}, map[string]any{})
	if ok || !strings.Contains(detail, "cwd") {
		t.Fatalf("cwd must be mandatory, got ok=%v detail=%q", ok, detail)
	}
}

func TestGateCommand_Timeout(t *testing.T) {
	v := writeValidator(t, `sleep 5
echo '{"passed":true}'`)
	t.Setenv("MATRIX_GATE_ALLOWED_CMDS", v)

	start := time.Now()
	ok, detail := runOneGateCommand(allowedGateCommands(), qualityCommandDecl{
		ID: "slow", Run: v, Cwd: t.TempDir(), TimeoutS: 1,
	}, map[string]any{})
	elapsed := time.Now().Sub(start)
	if ok {
		t.Fatal("timeout must fail")
	}
	if !strings.Contains(detail, "timeout") {
		t.Fatalf("expected timeout reason, got %q", detail)
	}
	if elapsed.Seconds() > 4 {
		t.Fatalf("timeout not enforced, took %s", elapsed)
	}
}

func TestRunGateCommands_AggregatesFailures(t *testing.T) {
	pass := writeValidator(t, `echo '{"passed":true}'`)
	fail := writeValidator(t, `echo '{"passed":false,"reasons":["bad"]}'`)
	t.Setenv("MATRIX_GATE_ALLOWED_CMDS", pass+","+fail)

	ok, reasons, failed := runGateCommands("gate-dqc", []qualityCommandDecl{
		{ID: "one", Run: pass, Cwd: t.TempDir()},
		{ID: "two", Run: fail, Cwd: t.TempDir()},
	}, map[string]any{})

	if ok {
		t.Fatal("aggregate must fail")
	}
	if len(failed) != 1 || failed[0] != "command:two" {
		t.Fatalf("failed ids = %v", failed)
	}
	if len(reasons) != 1 || !strings.Contains(reasons[0], "gate-dqc.two") {
		t.Fatalf("reasons = %v", reasons)
	}
}

func TestRunQualityGateChecks_CommandAfterNamedChecks(t *testing.T) {
	v := writeValidator(t, `echo '{"passed":false,"reasons":["content too thin"]}'`)
	t.Setenv("MATRIX_GATE_ALLOWED_CMDS", v)

	// No named checks: command runs and fails.
	gates := json.RawMessage(`[{"gate_id":"gate-x","applies_to":["node-1"],
		"commands":[{"id":"c1","run":"` + v + `","cwd":"` + t.TempDir() + `"}]}]`)

	ok, reasons, evals := RunQualityGateChecks("node-1", gates, map[string]any{"text": ""})
	if ok {
		t.Fatal("expected gate failure")
	}
	if len(evals) != 1 || evals[0].Passed {
		t.Fatalf("evals = %+v", evals)
	}
	if len(reasons) == 0 || !strings.Contains(reasons[0], "content too thin") {
		t.Fatalf("reasons = %v", reasons)
	}
}

func TestRunQualityGateChecks_NoCommandsKeepsOldBehavior(t *testing.T) {
	gates := json.RawMessage(`[{"gate_id":"gate-old","applies_to":["node-1"],"checks":[]}]`)
	ok, _, evals := RunQualityGateChecks("node-1", gates, map[string]any{})
	if !ok || len(evals) != 1 || !evals[0].Passed {
		t.Fatalf("old behavior changed: ok=%v evals=%+v", ok, evals)
	}
}
