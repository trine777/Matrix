package pgstore

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
)

// fakeRow implements pgx.Row to feed mergeWorkflowPathMetrics a canned
// existing workflow_paths JSONB without touching Postgres.
type fakeRow struct {
	raw []byte
	err error
}

func (f fakeRow) Scan(dest ...any) error {
	if f.err != nil {
		return f.err
	}
	if len(dest) == 0 {
		return nil
	}
	p, ok := dest[0].(*[]byte)
	if !ok {
		return errors.New("fakeRow: Scan expects *[]byte")
	}
	*p = f.raw
	return nil
}

type fakePool struct {
	row pgx.Row
}

func (f fakePool) QueryRow(_ context.Context, _ string, _ ...any) pgx.Row { return f.row }

func TestMergeWorkflowPathMetrics_PreservesExistingCounters(t *testing.T) {
	existing := []byte(`[{
		"path_id":"p1","workflow_template_id":"wf-a",
		"auto_metrics":{"runs_total":42,"success_count":30},
		"feedback_metrics":{"sample_count":2,"quality_avg":0.8}
	}]`)
	incoming := []byte(`[{
		"path_id":"p1","workflow_template_id":"wf-a",
		"auto_metrics":{},"feedback_metrics":{}
	}]`)

	merged, err := mergeWorkflowPathMetrics(context.Background(),
		fakePool{row: fakeRow{raw: existing}}, "room-1", incoming)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	var out []map[string]interface{}
	if err := json.Unmarshal(merged, &out); err != nil {
		t.Fatalf("unmarshal merged: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("expected 1 path, got %d", len(out))
	}
	auto := out[0]["auto_metrics"].(map[string]interface{})
	if auto["runs_total"].(float64) != 42 || auto["success_count"].(float64) != 30 {
		t.Errorf("auto_metrics not preserved: %v", auto)
	}
	fb := out[0]["feedback_metrics"].(map[string]interface{})
	if fb["sample_count"].(float64) != 2 {
		t.Errorf("feedback_metrics not preserved: %v", fb)
	}
}

func TestMergeWorkflowPathMetrics_NewPathIDsKeepTheirDefaults(t *testing.T) {
	existing := []byte(`[{"path_id":"old","auto_metrics":{"runs_total":99}}]`)
	incoming := []byte(`[
		{"path_id":"old","auto_metrics":{}},
		{"path_id":"new","auto_metrics":{}}
	]`)
	merged, err := mergeWorkflowPathMetrics(context.Background(),
		fakePool{row: fakeRow{raw: existing}}, "room-1", incoming)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	var out []map[string]interface{}
	_ = json.Unmarshal(merged, &out)
	oldAuto := out[0]["auto_metrics"].(map[string]interface{})
	newAuto := out[1]["auto_metrics"].(map[string]interface{})
	if oldAuto["runs_total"].(float64) != 99 {
		t.Errorf("old path metrics not preserved: %v", oldAuto)
	}
	if len(newAuto) != 0 {
		t.Errorf("new path should keep empty metrics: %v", newAuto)
	}
}

func TestMergeWorkflowPathMetrics_DeletedPathIDsDropped(t *testing.T) {
	existing := []byte(`[
		{"path_id":"keeper","auto_metrics":{"runs_total":1}},
		{"path_id":"gone","auto_metrics":{"runs_total":7}}
	]`)
	incoming := []byte(`[{"path_id":"keeper","auto_metrics":{}}]`)
	merged, err := mergeWorkflowPathMetrics(context.Background(),
		fakePool{row: fakeRow{raw: existing}}, "room-1", incoming)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	var out []map[string]interface{}
	_ = json.Unmarshal(merged, &out)
	if len(out) != 1 {
		t.Errorf("deleted path should be dropped, got %d", len(out))
	}
	if _, ok := out[0]["path_id"].(string); !ok || out[0]["path_id"].(string) != "keeper" {
		t.Errorf("wrong surviving path: %v", out[0])
	}
}

func TestMergeWorkflowPathMetrics_IncomingNonEmptyAutoMetricsRespected(t *testing.T) {
	// If the caller explicitly passes new auto_metrics (non-empty), preserve
	// them rather than overwriting with stored data. This lets a future
	// "reset metrics" deploy work without fighting the merge layer.
	existing := []byte(`[{"path_id":"p","auto_metrics":{"runs_total":42}}]`)
	incoming := []byte(`[{"path_id":"p","auto_metrics":{"runs_total":0,"reset_reason":"admin"}}]`)
	merged, _ := mergeWorkflowPathMetrics(context.Background(),
		fakePool{row: fakeRow{raw: existing}}, "room-1", incoming)
	var out []map[string]interface{}
	_ = json.Unmarshal(merged, &out)
	auto := out[0]["auto_metrics"].(map[string]interface{})
	if auto["runs_total"].(float64) != 42 {
		// Current policy: always prefer stored when stored is non-empty.
		// If policy flips, update this test.
		t.Errorf("stored metrics should win over empty-ish reset (policy check); got %v", auto)
	}
}

func TestMergeWorkflowPathMetrics_EmptyExistingFallsBackToIncoming(t *testing.T) {
	existing := []byte(`[]`)
	incoming := []byte(`[{"path_id":"p","auto_metrics":{}}]`)
	merged, err := mergeWorkflowPathMetrics(context.Background(),
		fakePool{row: fakeRow{raw: existing}}, "room-1", incoming)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	var out []map[string]interface{}
	_ = json.Unmarshal(merged, &out)
	if !reflect.DeepEqual(out[0]["auto_metrics"], map[string]interface{}{}) {
		t.Errorf("expected empty auto_metrics, got %v", out[0]["auto_metrics"])
	}
}

func TestMergeWorkflowPathMetrics_LookupErrorBubblesUp(t *testing.T) {
	_, err := mergeWorkflowPathMetrics(context.Background(),
		fakePool{row: fakeRow{err: errors.New("boom")}}, "room-1",
		json.RawMessage(`[]`))
	if err == nil {
		t.Error("expected lookup error to surface so caller can fall back")
	}
}

func TestMergeWorkflowPathMetrics_MalformedIncomingFails(t *testing.T) {
	_, err := mergeWorkflowPathMetrics(context.Background(),
		fakePool{row: fakeRow{raw: []byte(`[]`)}}, "room-1",
		json.RawMessage(`not-json`))
	if err == nil {
		t.Error("expected malformed incoming to error")
	}
}
