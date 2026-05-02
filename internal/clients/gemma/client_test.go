package gemma

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// --- HTTPClient tests --------------------------------------------------------

func fakeServer(t *testing.T, h http.HandlerFunc) (*HTTPClient, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	cli := NewHTTPClient(Config{
		BaseURL:    srv.URL,
		HTTPClient: &http.Client{Timeout: 1 * time.Second},
	})
	return cli, srv
}

func TestHTTPClient_GenerateDispatchQuestion_should_post_role_and_decode(t *testing.T) {
	var seen DispatchQuestionReq
	cli, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&seen)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(DispatchQuestionResp{
			Question:   "What's the load risk?",
			Confidence: 0.85,
			Quality:    "gemma_high",
		})
	})
	got, err := cli.GenerateDispatchQuestion(context.Background(), DispatchQuestionReq{
		Role:          "backend",
		TopicQuestion: "deploy strategy",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Quality != "gemma_high" {
		t.Errorf("quality: %q", got.Quality)
	}
	if seen.Role != "backend" {
		t.Errorf("role roundtrip: %q", seen.Role)
	}
}

func TestHTTPClient_PIIScan_should_decode_findings(t *testing.T) {
	cli, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(PIIReport{
			HasPII:       true,
			Findings:     []PIIFinding{{Kind: PIIEmail, StartOffset: 0, EndOffset: 10, Replacement: "[REDACTED:email]"}},
			RedactedText: "[REDACTED:email] said something",
		})
	})
	got, err := cli.PIIScan(context.Background(), "x@y.com said something")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !got.HasPII || len(got.Findings) != 1 || got.Findings[0].Kind != PIIEmail {
		t.Errorf("PIIScan response wrong: %+v", got)
	}
}

func TestHTTPClient_should_return_unexpected_status_on_5xx(t *testing.T) {
	cli, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(503)
		_, _ = w.Write([]byte("nope"))
	})
	_, err := cli.PIIScan(context.Background(), "anything")
	if err == nil {
		t.Fatal("expected error")
	}
	var unexp *ErrUnexpectedStatus
	if !errors.As(err, &unexp) || unexp.StatusCode != 503 {
		t.Errorf("expected ErrUnexpectedStatus 503; got %v", err)
	}
}

// --- StaticClient tests ------------------------------------------------------

func TestStaticClient_DispatchQuestion_should_use_role_template_and_substitute_topic(t *testing.T) {
	cli := NewStaticClient("seed-1")
	got, err := cli.GenerateDispatchQuestion(context.Background(), DispatchQuestionReq{
		Role:          "backend",
		TopicQuestion: "deploy strategy",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(got.Question, "deploy strategy") {
		t.Errorf("expected topic substitution; got %q", got.Question)
	}
	if !strings.Contains(got.Question, "backend engineering") {
		t.Errorf("expected backend template; got %q", got.Question)
	}
	if got.Quality != "fallback" {
		t.Errorf("quality must be 'fallback' for static client; got %q", got.Quality)
	}
}

func TestStaticClient_DispatchQuestion_should_default_template_for_unknown_role(t *testing.T) {
	cli := NewStaticClient("")
	got, err := cli.GenerateDispatchQuestion(context.Background(), DispatchQuestionReq{
		Role:          "philosopher", // not in dispatchTemplates
		TopicQuestion: "the good life",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(got.Question, "trade-off") {
		t.Errorf("expected default template; got %q", got.Question)
	}
}

func TestStaticClient_DispatchQuestion_should_be_deterministic_with_same_seed(t *testing.T) {
	cli := NewStaticClient("trace-id-X")
	req := DispatchQuestionReq{Role: "backend", TopicQuestion: "ABC", Seed: "S"}
	a, _ := cli.GenerateDispatchQuestion(context.Background(), req)
	b, _ := cli.GenerateDispatchQuestion(context.Background(), req)
	if a.Question != b.Question {
		t.Errorf("expected identical question; got %q vs %q", a.Question, b.Question)
	}
}

func TestStaticClient_PIIScan_should_redact_email(t *testing.T) {
	cli := NewStaticClient("")
	got, err := cli.PIIScan(context.Background(), "contact bob@example.com please")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !got.HasPII {
		t.Error("expected has_pii=true")
	}
	if !strings.Contains(got.RedactedText, "[REDACTED:email]") {
		t.Errorf("expected redaction in output; got %q", got.RedactedText)
	}
	if got.Findings[0].Kind != PIIEmail {
		t.Errorf("expected email finding; got %v", got.Findings[0].Kind)
	}
}

func TestStaticClient_PIIScan_should_redact_ssn(t *testing.T) {
	cli := NewStaticClient("")
	got, _ := cli.PIIScan(context.Background(), "id 123-45-6789 attached")
	if !got.HasPII {
		t.Error("expected has_pii=true for ssn")
	}
}

func TestStaticClient_PIIScan_should_return_clean_when_no_findings(t *testing.T) {
	cli := NewStaticClient("")
	got, _ := cli.PIIScan(context.Background(), "no sensitive content here at all")
	if got.HasPII {
		t.Errorf("expected has_pii=false; got %+v", got)
	}
	if got.RedactedText != "no sensitive content here at all" {
		t.Errorf("expected text unchanged; got %q", got.RedactedText)
	}
}

func TestStaticClient_Summarize_should_bound_by_max_chars(t *testing.T) {
	cli := NewStaticClient("")
	turns := make([]Turn, 0, 100)
	for i := 0; i < 100; i++ {
		turns = append(turns, Turn{Round: i, Role: "backend", Speaker: "agent_a", Content: "this is a turn"})
	}
	got, _ := cli.Summarize(context.Background(), SummarizeReq{
		Turns:    turns,
		MaxChars: 200,
	})
	if len(got.Summary) > 200 {
		t.Errorf("summary exceeds max_chars=200; got len=%d", len(got.Summary))
	}
}

func TestStaticClient_Summarize_should_extract_first_3_key_points(t *testing.T) {
	cli := NewStaticClient("")
	turns := []Turn{
		{Round: 1, Role: "backend", Content: "Point A"},
		{Round: 2, Role: "product", Content: "Point B"},
		{Round: 3, Role: "dba", Content: "Point C"},
		{Round: 4, Role: "security", Content: "Point D"},
	}
	got, _ := cli.Summarize(context.Background(), SummarizeReq{Turns: turns})
	if len(got.KeyPoints) != 3 {
		t.Errorf("expected exactly 3 key points; got %d", len(got.KeyPoints))
	}
}

// Compile-time interface assertions.
var (
	_ Client = (*HTTPClient)(nil)
	_ Client = (*StaticClient)(nil)
)
