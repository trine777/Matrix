package dispatch_composer

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/windborneos/matrix/internal/clients/gemma"
)

// flakyGemma always returns the configured response/error. Used to test
// each tier path in isolation.
type flakyGemma struct {
	resp     *gemma.DispatchQuestionResp
	err      error
	calls    int32
	delay    time.Duration
}

func (f *flakyGemma) GenerateDispatchQuestion(ctx context.Context, _ gemma.DispatchQuestionReq) (*gemma.DispatchQuestionResp, error) {
	atomic.AddInt32(&f.calls, 1)
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return f.resp, f.err
}

func (f *flakyGemma) PIIScan(_ context.Context, _ string) (*gemma.PIIReport, error) {
	return nil, errors.New("not used")
}

func (f *flakyGemma) Summarize(_ context.Context, _ gemma.SummarizeReq) (*gemma.SummarizeResp, error) {
	return nil, errors.New("not used")
}

func newComposerWith(g gemma.Client) *Composer {
	return New(Config{GemmaTimeout: 100 * time.Millisecond, CacheSize: 8, CacheTTL: 1 * time.Minute},
		g, gemma.NewStaticClient("test-seed"))
}

func reqOf(role, topic string) gemma.DispatchQuestionReq {
	return gemma.DispatchQuestionReq{Role: role, TopicQuestion: topic, MeetingForm: "deliberation"}
}

// --- tier1 path -------------------------------------------------------------

func TestCompose_should_use_tier1_when_gemma_returns_high_confidence(t *testing.T) {
	g := &flakyGemma{resp: &gemma.DispatchQuestionResp{
		Question: "what is the load risk?", Confidence: 0.9, Quality: "gemma_high",
	}}
	c := newComposerWith(g)
	got, err := c.Compose(context.Background(), reqOf("backend", "topic"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Quality != QualityGemmaHigh {
		t.Errorf("quality: got %s, want gemma_high", got.Quality)
	}
	if got.Question != "what is the load risk?" {
		t.Errorf("question mismatch: %q", got.Question)
	}
}

func TestCompose_should_mark_low_quality_when_gemma_low_confidence(t *testing.T) {
	g := &flakyGemma{resp: &gemma.DispatchQuestionResp{
		Question: "ok", Confidence: 0.3,
	}}
	c := newComposerWith(g)
	got, _ := c.Compose(context.Background(), reqOf("r", "t"))
	if got.Quality != QualityGemmaLow {
		t.Errorf("expected gemma_low; got %s", got.Quality)
	}
}

// --- tier2 cache fallback ---------------------------------------------------

func TestCompose_should_fall_through_to_static_when_gemma_fails_and_cache_empty(t *testing.T) {
	g := &flakyGemma{err: errors.New("gemma down")}
	c := newComposerWith(g)
	got, err := c.Compose(context.Background(), reqOf("backend", "topic"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Quality != QualityFallback {
		t.Errorf("expected fallback; got %s", got.Quality)
	}
	if got.Question == "" {
		t.Error("expected non-empty static question")
	}
}

func TestCompose_should_use_cache_when_gemma_recovers_then_fails(t *testing.T) {
	g := &flakyGemma{resp: &gemma.DispatchQuestionResp{
		Question: "Q1", Confidence: 0.8,
	}}
	c := newComposerWith(g)

	// First call: tier1 succeeds and caches.
	r := reqOf("backend", "topic")
	if _, err := c.Compose(context.Background(), r); err != nil {
		t.Fatalf("first call: %v", err)
	}

	// Now flip Gemma to fail; expect tier2 cache hit.
	g.err = errors.New("transient outage")
	g.resp = nil
	got, err := c.Compose(context.Background(), r)
	if err != nil {
		t.Fatalf("cache fallback: %v", err)
	}
	if got.Quality != QualityFallback {
		t.Errorf("expected fallback (cache hit); got %s", got.Quality)
	}
	if got.Question != "Q1" {
		t.Errorf("expected cached Q1; got %q", got.Question)
	}
}

// --- tier1 timeout → tier3 --------------------------------------------------

func TestCompose_should_fall_through_when_gemma_times_out(t *testing.T) {
	g := &flakyGemma{
		delay: 200 * time.Millisecond, // > 100ms timeout
		resp:  &gemma.DispatchQuestionResp{Question: "too late", Confidence: 0.9},
	}
	c := newComposerWith(g)
	got, err := c.Compose(context.Background(), reqOf("backend", "topic"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Quality != QualityFallback {
		t.Errorf("expected fallback; got %s", got.Quality)
	}
}

// --- nil gemma client -------------------------------------------------------

func TestCompose_should_use_tier3_when_gemma_client_is_nil(t *testing.T) {
	c := New(Config{}, nil, gemma.NewStaticClient(""))
	got, err := c.Compose(context.Background(), reqOf("backend", "topic"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Quality != QualityFallback {
		t.Errorf("expected fallback; got %s", got.Quality)
	}
}

// --- cache invalidation -----------------------------------------------------

func TestInvalidateRole_should_drop_cached_entries(t *testing.T) {
	g := &flakyGemma{resp: &gemma.DispatchQuestionResp{
		Question: "Q1", Confidence: 0.9,
	}}
	c := newComposerWith(g)

	r := reqOf("backend", "topic")
	_, _ = c.Compose(context.Background(), r) // populates cache

	c.InvalidateRole("backend")

	// Switch Gemma to error so we see whether cache served.
	g.err = errors.New("down")
	g.resp = nil
	got, _ := c.Compose(context.Background(), r)
	// Cache was invalidated → must hit tier3 static, not stale Q1.
	if got.Question == "Q1" {
		t.Errorf("expected fresh static after invalidate; got cached Q1")
	}
}

// --- determinism ------------------------------------------------------------

func TestComposeCacheKey_should_be_stable_across_speech_order(t *testing.T) {
	a := reqOf("backend", "topic")
	a.RecentSpeeches = []string{"foo", "bar"}
	b := reqOf("backend", "topic")
	b.RecentSpeeches = []string{"bar", "foo"}
	if makeCacheKey(a) != makeCacheKey(b) {
		t.Error("cache key should be stable across speech ordering")
	}
}

func TestComposeCacheKey_should_differ_per_role(t *testing.T) {
	if makeCacheKey(reqOf("backend", "t")) == makeCacheKey(reqOf("product", "t")) {
		t.Error("different roles must produce different cache keys")
	}
}
