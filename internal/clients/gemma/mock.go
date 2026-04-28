package gemma

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
)

// StaticClient implements Client with deterministic, hardcoded outputs.
// Acts as both:
//   1. Production fallback (tier3 in dispatch_composer's 3-tier strategy)
//      when live Gemma at :11435 is unreachable
//   2. Test mock (deterministic by seed, replay-friendly)
//
// All outputs are intentionally unsurprising — they should not be the
// source of any test flake nor the source of an interesting LLM behavior
// in production. The expectation: dispatch_quality='fallback' is recorded
// when this client serves the request.
type StaticClient struct {
	// Seed prepended to every deterministic generation. Tests set this
	// to vary outputs across cases without losing reproducibility.
	Seed string
}

// NewStaticClient returns a StaticClient with optional seed.
func NewStaticClient(seed string) *StaticClient {
	return &StaticClient{Seed: seed}
}

// GenerateDispatchQuestion returns a per-role canned question, derived
// deterministically from (role, topic, seed) hash.
func (s *StaticClient) GenerateDispatchQuestion(_ context.Context, req DispatchQuestionReq) (*DispatchQuestionResp, error) {
	tmpl, ok := dispatchTemplates[req.Role]
	if !ok {
		tmpl = dispatchTemplates["_default"]
	}
	q := strings.ReplaceAll(tmpl, "{topic}", req.TopicQuestion)
	q = strings.ReplaceAll(q, "{form}", req.MeetingForm)
	if req.Seed != "" || s.Seed != "" {
		// Append a deterministic suffix so callers can verify reproducibility.
		hash := s.deterministicSuffix(req.Role + "|" + req.TopicQuestion + "|" + req.Seed)
		q = q + " (variant: " + hash + ")"
	}
	return &DispatchQuestionResp{
		Question:   q,
		Confidence: 0.5,        // mid-confidence for fallback
		Quality:    "fallback", // canonical marker for tier3 path
	}, nil
}

// PIIScan applies a small set of regex-based detectors. Best-effort —
// not certified. Production should pair with a second-line scanner
// (deferred to γ per R-PII-01 in collections contract).
func (s *StaticClient) PIIScan(_ context.Context, text string) (*PIIReport, error) {
	findings := []PIIFinding{}
	redacted := text
	for kind, pattern := range piiPatterns {
		for _, m := range pattern.FindAllStringIndex(text, -1) {
			rep := redactionToken(kind)
			findings = append(findings, PIIFinding{
				Kind:        kind,
				StartOffset: m[0],
				EndOffset:   m[1],
				Replacement: rep,
			})
			// Apply substitution to redacted (string ops; offsets only valid
			// against original — caller can retain originals separately).
			redacted = strings.Replace(redacted, text[m[0]:m[1]], rep, 1)
		}
	}
	return &PIIReport{
		HasPII:       len(findings) > 0,
		Findings:     findings,
		RedactedText: redacted,
	}, nil
}

// Summarize concatenates the first lines of each turn into a bounded summary.
func (s *StaticClient) Summarize(_ context.Context, req SummarizeReq) (*SummarizeResp, error) {
	max := req.MaxChars
	if max == 0 {
		max = 500
	}
	var b strings.Builder
	keyPoints := []string{}
	for _, t := range req.Turns {
		line := fmt.Sprintf("[round %d %s] %s", t.Round, t.Role, firstLine(t.Content))
		if b.Len()+len(line)+1 > max {
			break
		}
		b.WriteString(line)
		b.WriteString("\n")
		if len(keyPoints) < 3 {
			keyPoints = append(keyPoints, firstLine(t.Content))
		}
	}
	return &SummarizeResp{
		Summary:   strings.TrimSpace(b.String()),
		KeyPoints: keyPoints,
	}, nil
}

func (s *StaticClient) deterministicSuffix(input string) string {
	h := sha256.Sum256([]byte(s.Seed + ":" + input))
	return hex.EncodeToString(h[:3]) // 6 hex chars
}

// --- canned data -------------------------------------------------------------

var dispatchTemplates = map[string]string{
	"backend": "From a backend engineering perspective, what are the load-bearing risks " +
		"in {topic}? Surface ≥1 concrete failure mode and your evidence.",
	"product": "From a product perspective, what user outcome does {topic} target, " +
		"and how would we know if it failed? Cite specific metrics or signals.",
	"dba": "From a data perspective, what schema or data integrity concerns does " +
		"{topic} introduce? Note migration risk + lock duration.",
	"security": "From a security perspective, what's the threat model for {topic}? " +
		"Identify ≥1 attack vector + the trust boundary it crosses.",
	"_default": "What's the most consequential trade-off in {topic} that the rest of the " +
		"room may have missed? Cite evidence.",
}

var piiPatterns = map[PIIKind]*regexp.Regexp{
	PIIEmail: regexp.MustCompile(`[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`),
	PIIPhone: regexp.MustCompile(`\b(?:\+?1[-.\s]?)?\(?\d{3}\)?[-.\s]?\d{3}[-.\s]?\d{4}\b`),
	PIISSN:   regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`),
}

func redactionToken(kind PIIKind) string {
	return "[REDACTED:" + string(kind) + "]"
}

func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return s[:i]
	}
	return s
}
