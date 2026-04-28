package recording

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/windborneos/matrix/internal/clients/gemma"
)

// fakeSummarizer lets us drive the recorder without DB.
type fakeSummarizer struct {
	resp *gemma.SummarizeResp
	err  error
}

func (f *fakeSummarizer) GenerateDispatchQuestion(_ context.Context, _ gemma.DispatchQuestionReq) (*gemma.DispatchQuestionResp, error) {
	return nil, errors.New("not used")
}

func (f *fakeSummarizer) PIIScan(_ context.Context, _ string) (*gemma.PIIReport, error) {
	return nil, errors.New("not used")
}

func (f *fakeSummarizer) Summarize(_ context.Context, _ gemma.SummarizeReq) (*gemma.SummarizeResp, error) {
	return f.resp, f.err
}

func TestBroadcastEvery20Rounds_should_skip_when_not_at_boundary(t *testing.T) {
	svc := &Service{pool: nil, gemma: &fakeSummarizer{}}
	for _, r := range []int{0, 1, 5, 19, 21, 39} {
		got, err := svc.BroadcastEvery20Rounds(context.Background(), "m1", r)
		if err != nil || got != nil {
			t.Errorf("round=%d: got=%v err=%v; want nil/nil", r, got, err)
		}
	}
}

func TestBroadcastEvery20Rounds_should_return_summary_at_boundary(t *testing.T) {
	svc := &Service{
		pool:  nil,
		gemma: &fakeSummarizer{resp: &gemma.SummarizeResp{Summary: "rounds 0-20 summary", KeyPoints: []string{"a"}}},
	}
	got, err := svc.BroadcastEvery20Rounds(context.Background(), "m1", 20)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("expected non-nil summary")
	}
	if got.IsFinal {
		t.Error("expected IsFinal=false on broadcast")
	}
	if got.Text != "rounds 0-20 summary" {
		t.Errorf("text: %q", got.Text)
	}
}

func TestFinalOnClose_should_mark_summary_as_final(t *testing.T) {
	svc := &Service{
		pool:  nil,
		gemma: &fakeSummarizer{resp: &gemma.SummarizeResp{Summary: "final"}},
	}
	got, err := svc.FinalOnClose(context.Background(), "m1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !got.IsFinal {
		t.Error("expected IsFinal=true")
	}
}

func TestSummarize_should_use_fallback_when_gemma_errors(t *testing.T) {
	svc := &Service{
		pool:  nil,
		gemma: &fakeSummarizer{err: errors.New("gemma down")},
	}
	got, err := svc.summarize(context.Background(), "m1", 0, 0, true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Text == "" {
		t.Error("expected fallback text")
	}
	// Fallback marker — empty turn list returns the canned text.
	if got.Text != "(no speeches recorded)" {
		t.Errorf("expected canned fallback for empty turns; got %q", got.Text)
	}
}

func TestFallbackSummary_should_concat_first_lines(t *testing.T) {
	turns := []gemma.Turn{
		{Round: 1, Role: "backend", Content: "First risk\nelaboration"},
		{Round: 2, Role: "product", Content: "Counter-point"},
	}
	got := fallbackSummary(turns)
	if !strings.Contains(got, "First risk") || !strings.Contains(got, "Counter-point") {
		t.Errorf("unexpected fallback: %q", got)
	}
	if strings.Contains(got, "elaboration") {
		t.Error("fallback should keep only first line per turn")
	}
}

func TestFallbackKeyPoints_should_cap_at_max(t *testing.T) {
	turns := []gemma.Turn{
		{Content: "A"}, {Content: "B"}, {Content: "C"}, {Content: "D"}, {Content: "E"},
	}
	got := fallbackKeyPoints(turns, 3)
	if len(got) != 3 {
		t.Errorf("want 3; got %d", len(got))
	}
}
