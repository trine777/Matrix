// Package gemma is the HTTP client for Stoa's local Gemma elemental MCP
// at :11435. Used for:
//   - Generating per-role dispatch questions (the "wind" facet — what to ask?)
//   - PII scanning evidence/document bodies before T2 Astrolabe writes
//     ("wind" = airflow / surface scan)
//   - Summarizing meeting transcripts every 20 rounds + on close-topic
//     ("earth" = settling / grounding)
//
// Stoa α status: Gemma at :11435 is unverified for trine's dev env.
// The dispatch_composer wraps this client in a 3-tier fallback chain
// (gemma_async → cached_template → static_default) per architecture
// §3 risk register R5. If the live HTTP endpoint is unreachable, the
// composer falls through to the deterministic StaticClient defined here
// and Stoa proceeds with degraded dispatch_quality='fallback'.
//
// HTTP shape: TBD on Phase A spike day 1. The current Client interface
// reflects the semantic operations Stoa needs; HTTPClient.MarshalRequest
// is a stub that the spike validates against live Gemma.
package gemma

// PIIKind is one PII category Gemma identifies in scanned text.
type PIIKind string

const (
	PIIEmail   PIIKind = "email"
	PIIPhone   PIIKind = "phone"
	PIISSN     PIIKind = "ssn"
	PIIName    PIIKind = "name"
	PIIAddress PIIKind = "address"
	PIIOther   PIIKind = "other"
)

// PIIFinding is one identified PII span in the input text.
type PIIFinding struct {
	Kind        PIIKind `json:"kind"`
	StartOffset int     `json:"start_offset"`
	EndOffset   int     `json:"end_offset"`
	Replacement string  `json:"replacement"`
}

// PIIReport is the full result of a Gemma PII scan.
type PIIReport struct {
	HasPII       bool         `json:"has_pii"`
	Findings     []PIIFinding `json:"findings"`
	RedactedText string       `json:"redacted_text"`
}

// DispatchQuestionReq asks Gemma to compose a per-role dispatch question
// given the meeting topic + role + context (recent speeches, evidence).
type DispatchQuestionReq struct {
	Role            string   `json:"role"`             // backend / product / dba / ...
	TopicQuestion   string   `json:"topic_question"`
	MeetingForm     string   `json:"meeting_form"`     // deliberation / debate / ...
	RecentSpeeches  []string `json:"recent_speeches,omitempty"`
	EvidenceSummaries []string `json:"evidence_summaries,omitempty"`
	Seed            string   `json:"seed,omitempty"`   // for deterministic replay
}

// DispatchQuestionResp wraps the Gemma-generated question.
type DispatchQuestionResp struct {
	Question  string  `json:"question"`
	Confidence float64 `json:"confidence"`        // 0..1; <0.5 → low quality, fallback engaged
	Quality    string  `json:"quality"`           // gemma_high | gemma_low | fallback (from composer)
}

// SummarizeReq asks Gemma to summarize a transcript window.
type SummarizeReq struct {
	MeetingID  string  `json:"meeting_id"`
	StartRound int     `json:"start_round"`
	EndRound   int     `json:"end_round"`
	Turns      []Turn  `json:"turns"`
	MaxChars   int     `json:"max_chars,omitempty"` // default 500
}

// Turn is one unit of speech in a transcript.
type Turn struct {
	Round   int    `json:"round"`
	Speaker string `json:"speaker"`
	Role    string `json:"role"`
	Content string `json:"content"`
}

// SummarizeResp wraps the summary text.
type SummarizeResp struct {
	Summary    string `json:"summary"`
	KeyPoints  []string `json:"key_points,omitempty"`
	Disagreements []string `json:"disagreements,omitempty"`
}
