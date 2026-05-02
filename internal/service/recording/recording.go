// Package recording implements the meeting recorder (M2).
//
// Two trigger points:
//
//	BroadcastEvery20Rounds — every 20-round mark during running phase
//	FinalOnClose          — when close_topic transitions integrating
//
// The recorder reads recent speeches + evidence summaries, composes a
// structured summary via gemma.Summarize (with StaticClient fallback),
// and persists the summary so the proposal_gen service can consume it.
//
// α scope: summary persistence is in-memory + log; γ adds an
// independent room_instance for the recording itself per architecture
// (every D35 meeting has a paired recording-room).
package recording

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/windborneos/matrix/internal/clients/gemma"
)

// Summary captures one recorder output.
type Summary struct {
	MeetingID    string
	StartRound   int
	EndRound     int
	Text         string
	KeyPoints    []string
	GeneratedAt  time.Time
	IsFinal      bool // true on close_topic; false on every-20 broadcast
	TurnCount    int
}

// Service composes Gemma + PG to produce + persist summaries.
type Service struct {
	pool  *pgxpool.Pool
	gemma gemma.Client
}

// New constructs a recording Service. gemma may be StaticClient for α.
func New(pool *pgxpool.Pool, g gemma.Client) *Service {
	return &Service{pool: pool, gemma: g}
}

// BroadcastEvery20Rounds produces a non-final summary when round % 20 == 0.
// Returns the summary; service layer broadcasts to seats via SSE.
// Returns nil + nil if not at a 20-round boundary.
func (s *Service) BroadcastEvery20Rounds(ctx context.Context, meetingID string, currentRound int) (*Summary, error) {
	if currentRound == 0 || currentRound%20 != 0 {
		return nil, nil
	}
	return s.summarize(ctx, meetingID, currentRound-20, currentRound, false)
}

// FinalOnClose produces the final summary that proposal_gen consumes.
// Caller is the close_topic handler in d35.Service.
func (s *Service) FinalOnClose(ctx context.Context, meetingID string) (*Summary, error) {
	turns, err := s.fetchTurns(ctx, meetingID)
	if err != nil {
		return nil, err
	}
	endRound := 0
	for _, t := range turns {
		if t.Round > endRound {
			endRound = t.Round
		}
	}
	return s.summarize(ctx, meetingID, 0, endRound, true)
}

// --- internals --------------------------------------------------------------

func (s *Service) summarize(ctx context.Context, meetingID string, startRound, endRound int, final bool) (*Summary, error) {
	turns, err := s.fetchTurns(ctx, meetingID)
	if err != nil {
		return nil, err
	}
	// Filter to the round window when not final.
	if !final {
		filtered := turns[:0]
		for _, t := range turns {
			if t.Round >= startRound && t.Round < endRound {
				filtered = append(filtered, t)
			}
		}
		turns = filtered
	}

	// Compose summary via gemma client. Fall back to a structural summary
	// if gemma errors (StaticClient never errors but HTTPClient may).
	resp, err := s.gemma.Summarize(ctx, gemma.SummarizeReq{
		MeetingID:  meetingID,
		StartRound: startRound,
		EndRound:   endRound,
		Turns:      turns,
		MaxChars:   500,
	})
	var (
		text      string
		keyPoints []string
	)
	if err != nil || resp == nil {
		text = fallbackSummary(turns)
		keyPoints = fallbackKeyPoints(turns, 3)
	} else {
		text = resp.Summary
		keyPoints = resp.KeyPoints
	}

	return &Summary{
		MeetingID:   meetingID,
		StartRound:  startRound,
		EndRound:    endRound,
		Text:        text,
		KeyPoints:   keyPoints,
		GeneratedAt: time.Now(),
		IsFinal:     final,
		TurnCount:   len(turns),
	}, nil
}

func (s *Service) fetchTurns(ctx context.Context, meetingID string) ([]gemma.Turn, error) {
	if s.pool == nil {
		return []gemma.Turn{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT round, seat_role, lease_id, content
		  FROM discussion_speeches
		 WHERE session_id = $1
		 ORDER BY round, created_at
	`, meetingID)
	if err != nil {
		return nil, fmt.Errorf("recording: fetch turns: %w", err)
	}
	defer rows.Close()
	var out []gemma.Turn
	for rows.Next() {
		var t gemma.Turn
		if err := rows.Scan(&t.Round, &t.Role, &t.Speaker, &t.Content); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func fallbackSummary(turns []gemma.Turn) string {
	if len(turns) == 0 {
		return "(no speeches recorded)"
	}
	var b strings.Builder
	for _, t := range turns {
		first := t.Content
		if i := strings.IndexAny(first, "\r\n"); i >= 0 {
			first = first[:i]
		}
		fmt.Fprintf(&b, "[round %d %s] %s\n", t.Round, t.Role, first)
		if b.Len() > 480 {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

func fallbackKeyPoints(turns []gemma.Turn, max int) []string {
	out := make([]string, 0, max)
	for _, t := range turns {
		first := t.Content
		if i := strings.IndexAny(first, "\r\n"); i >= 0 {
			first = first[:i]
		}
		if first != "" {
			out = append(out, first)
			if len(out) == max {
				break
			}
		}
	}
	return out
}
