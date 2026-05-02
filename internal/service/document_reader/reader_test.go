package document_reader

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRoute_should_return_T1_for_small_body(t *testing.T) {
	tier, err := Route(RouteIn{Body: []byte("small")})
	if err != nil || tier != TierT1 {
		t.Errorf("got tier=%s err=%v", tier, err)
	}
}

func TestRoute_should_return_T2_for_medium_body(t *testing.T) {
	body := make([]byte, 5*1024) // 5KB > T1MaxBytes (2K), < T2MaxBytes (10MB)
	tier, err := Route(RouteIn{Body: body})
	if err != nil || tier != TierT2 {
		t.Errorf("got tier=%s err=%v", tier, err)
	}
}

func TestRoute_should_return_T3_for_oversized_body(t *testing.T) {
	body := make([]byte, 11*1024*1024) // > T2MaxBytes
	tier, err := Route(RouteIn{Body: body})
	if err != nil || tier != TierT3 {
		t.Errorf("got tier=%s err=%v", tier, err)
	}
}

func TestRoute_should_return_T3_for_blob_ref(t *testing.T) {
	tier, err := Route(RouteIn{BlobRef: "fly-volume://x"})
	if err != nil || tier != TierT3 {
		t.Errorf("got tier=%s err=%v", tier, err)
	}
}

func TestRoute_should_return_T4_for_url(t *testing.T) {
	tier, err := Route(RouteIn{URL: "https://example.test/doc"})
	if err != nil || tier != TierT4 {
		t.Errorf("got tier=%s err=%v", tier, err)
	}
}

func TestRoute_should_reject_empty_input(t *testing.T) {
	_, err := Route(RouteIn{})
	if err == nil || !strings.Contains(err.Error(), "required") {
		t.Errorf("expected required error; got %v", err)
	}
}

// --- token budget -----------------------------------------------------------

func TestBudget_should_reject_negative_tokens(t *testing.T) {
	b := NewBudget()
	_, err := b.Charge("m1", "a1", -10)
	if err == nil {
		t.Error("expected error on negative tokens")
	}
}

func TestBudget_should_accumulate_per_agent_per_meeting(t *testing.T) {
	b := NewBudget()
	if _, err := b.Charge("m1", "a1", 100); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Charge("m1", "a1", 200); err != nil {
		t.Fatal(err)
	}
	if got := b.Used("m1", "a1"); got != 300 {
		t.Errorf("got %d, want 300", got)
	}
	if got := b.Used("m1", "a2"); got != 0 {
		t.Errorf("isolation: got %d for other agent, want 0", got)
	}
	if got := b.Used("m2", "a1"); got != 0 {
		t.Errorf("isolation: got %d for other meeting, want 0", got)
	}
}

func TestBudget_should_warn_at_90k_under_95k(t *testing.T) {
	b := NewBudget()
	if _, err := b.Charge("m1", "a1", 90_000); err != nil {
		t.Fatal(err)
	}
	if !b.ShouldWarn("m1", "a1") {
		t.Error("expected ShouldWarn=true at 90k")
	}
}

func TestBudget_should_NOT_warn_under_90k(t *testing.T) {
	b := NewBudget()
	if _, err := b.Charge("m1", "a1", 89_999); err != nil {
		t.Fatal(err)
	}
	if b.ShouldWarn("m1", "a1") {
		t.Error("expected ShouldWarn=false at 89999")
	}
}

func TestBudget_should_reject_at_95k_with_typed_error(t *testing.T) {
	b := NewBudget()
	if _, err := b.Charge("m1", "a1", 90_000); err != nil {
		t.Fatal(err)
	}
	_, err := b.Charge("m1", "a1", 5_000) // 95_000 = exceed
	if !errors.Is(err, ErrTokenBudgetExceeded) {
		t.Errorf("expected ErrTokenBudgetExceeded; got %v", err)
	}
}

func TestBudget_should_reject_subsequent_reads_after_exceed(t *testing.T) {
	b := NewBudget()
	if _, err := b.Charge("m1", "a1", BudgetExceedAt); err == nil {
		t.Fatal("expected error on first 95k charge")
	}
	// Subsequent attempts must also fail without further accumulation.
	used := b.Used("m1", "a1")
	_, err := b.Charge("m1", "a1", 100)
	if !errors.Is(err, ErrTokenBudgetExceeded) {
		t.Errorf("expected ErrTokenBudgetExceeded; got %v", err)
	}
	if b.Used("m1", "a1") != used {
		t.Errorf("budget should not move past exceed; got %d", b.Used("m1", "a1"))
	}
}

func TestBudget_Reset_should_clear_agent_meeting_budget(t *testing.T) {
	b := NewBudget()
	_, _ = b.Charge("m1", "a1", 50_000)
	b.Reset("m1", "a1")
	if got := b.Used("m1", "a1"); got != 0 {
		t.Errorf("after reset, used=%d, want 0", got)
	}
}

func TestEstimateTokens_should_be_quarter_of_byte_length(t *testing.T) {
	if EstimateTokens([]byte("")) != 0 {
		t.Error("empty should be 0")
	}
	if got := EstimateTokens([]byte("abcd")); got != 1 {
		t.Errorf("4 bytes → 1 token; got %d", got)
	}
	if got := EstimateTokens([]byte("abcde")); got != 2 {
		t.Errorf("5 bytes → 2 tokens; got %d", got)
	}
}

// --- ReadAll integration ----------------------------------------------------

func TestReadAll_should_charge_estimated_tokens(t *testing.T) {
	b := NewBudget()
	_, err := b.ReadAll(context.Background(), "m1", "a1", Document{
		Tier:      TierT1,
		Inline:    "hello world",
		SizeBytes: 11,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if b.Used("m1", "a1") == 0 {
		t.Error("expected tokens to be charged")
	}
}

func TestReadAll_should_reject_when_budget_already_exceeded(t *testing.T) {
	b := NewBudget()
	_, _ = b.Charge("m1", "a1", BudgetExceedAt)
	_, err := b.ReadAll(context.Background(), "m1", "a1", Document{
		Tier: TierT1, Inline: "x",
	})
	if !errors.Is(err, ErrTokenBudgetExceeded) {
		t.Errorf("expected ErrTokenBudgetExceeded; got %v", err)
	}
}
