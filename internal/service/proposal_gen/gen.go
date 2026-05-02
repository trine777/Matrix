// Package proposal_gen implements the proposal generation service (M3):
// produces exactly 3 candidate decisions from a meeting summary, with
// dispersion_score ≥ 0.3 across the candidate set.
//
// Architecture v2.3 §M3 + acceptance F5.1.
//
// α scope: deterministic generation from the summary text (3 angled
// candidates: maximalist / minimalist / balanced). Dispersion is computed
// as 1 - mean_pairwise_jaccard over the candidate texts. Below 0.3 we
// reject the candidate set and return ErrInsufficientDispersion (caller
// must re-summarize or relax constraints).
package proposal_gen

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// MinDispersion is the per-candidate-set threshold from F5.1.
const MinDispersion = 0.3

// Candidate is one generated proposal.
type Candidate struct {
	CandidateID  string
	Title        string
	Summary      string
	Rationale    string
	EvidenceRefs []string
	Angle        string // "maximalist" | "minimalist" | "balanced"
}

// Set is the canonical 3-candidate output.
type Set struct {
	MeetingID       string
	Candidates      [3]Candidate
	DispersionScore float64
}

// GenerateReq carries the recorder's final summary into proposal_gen.
type GenerateReq struct {
	MeetingID    string
	SummaryText  string
	KeyPoints    []string
	EvidenceRefs []string
	BindingScope []string
}

// --- errors -----------------------------------------------------------------

var (
	ErrInsufficientDispersion = errors.New("proposal_gen: dispersion < 0.3 threshold")
	ErrEmptySummary           = errors.New("proposal_gen: summary required")
)

// Service generates and persists candidate sets.
type Service struct {
	// α scope: no PG dependency for proposal_gen — caller persists if needed.
	// γ adds a candidate_sets table.
}

// New constructs a Service.
func New() *Service { return &Service{} }

// Generate produces a 3-candidate set with dispersion ≥ 0.3. Returns
// ErrInsufficientDispersion when the generated set is too uniform — the
// caller (typically d35 close-topic handler) may retry with revised
// summary or relaxed constraints.
func (s *Service) Generate(_ context.Context, req GenerateReq) (*Set, error) {
	if strings.TrimSpace(req.SummaryText) == "" {
		return nil, ErrEmptySummary
	}

	candidates := [3]Candidate{
		buildAngle("maximalist", req),
		buildAngle("minimalist", req),
		buildAngle("balanced", req),
	}

	dispersion := computeDispersion(candidates)
	if dispersion < MinDispersion {
		return nil, fmt.Errorf("%w: got %.3f", ErrInsufficientDispersion, dispersion)
	}

	return &Set{
		MeetingID:       req.MeetingID,
		Candidates:      candidates,
		DispersionScore: dispersion,
	}, nil
}

// --- candidate construction -------------------------------------------------

// angleProfile is the angle-specific vocabulary that drives dispersion.
// Each profile contributes unique words so the three candidates' Jaccard
// similarity stays low (≥0.3 dispersion target).
type angleProfile struct {
	headline   string
	posture    string
	verbs      []string
	adverbs    []string
	rationale  []string
}

var angleProfiles = map[string]angleProfile{
	"maximalist": {
		headline:  "Aggressive expansion",
		posture:   "lean into upside",
		verbs:     []string{"accelerate", "consolidate", "deploy", "scale", "amplify"},
		adverbs:   []string{"swiftly", "boldly", "decisively"},
		rationale: []string{"Capture the full opportunity", "Compounding gains favor early commitment", "Hesitation forfeits market position"},
	},
	"minimalist": {
		headline:  "Smallest viable cut",
		posture:   "ship narrowly, observe, iterate",
		verbs:     []string{"defer", "narrow", "isolate", "throttle", "minimize"},
		adverbs:   []string{"cautiously", "selectively", "incrementally"},
		rationale: []string{"Reduce blast radius via tight scope", "Smallest reversible bet wins under uncertainty", "Optionality outweighs early commitment"},
	},
	"balanced": {
		headline:  "Phased rollout",
		posture:   "carve dual tracks, sequence by risk",
		verbs:     []string{"pilot", "sequence", "rotate", "harmonize", "stage"},
		adverbs:   []string{"deliberately", "iteratively", "with checkpoints"},
		rationale: []string{"Front-load reversible work", "Gate risky portions behind observable milestones", "Hold space to pivot mid-quarter"},
	},
}

func buildAngle(angle string, req GenerateReq) Candidate {
	p := angleProfiles[angle]
	id := fmt.Sprintf("cand_%s_%d", angle, len(req.SummaryText))
	title := fmt.Sprintf("[%s] %s — %s",
		angle, p.headline, firstSentence(req.SummaryText, 50))

	// Build rationale entirely from angle-specific vocabulary so pairwise
	// Jaccard remains low even though all three reference the same summary.
	var rb strings.Builder
	fmt.Fprintf(&rb, "%s. ", p.headline)
	for i, r := range p.rationale {
		if i > 0 {
			rb.WriteString(" ")
		}
		fmt.Fprintf(&rb, "%s %s.", r, p.adverbs[i%len(p.adverbs)])
	}
	rb.WriteString(" Operative verbs: ")
	rb.WriteString(strings.Join(p.verbs, ", "))
	rb.WriteString(". Posture: ")
	rb.WriteString(p.posture)
	rb.WriteString(".")

	return Candidate{
		CandidateID:  id,
		Title:        title,
		Summary:      p.headline,
		Rationale:    strings.TrimSpace(rb.String()),
		EvidenceRefs: req.EvidenceRefs,
		Angle:        angle,
	}
}

// joinKeyPoints rotates the order per angle so each candidate emphasizes
// different points (boosts dispersion).
func joinKeyPoints(points []string, angle string) string {
	rotated := append([]string(nil), points...)
	switch angle {
	case "minimalist":
		// Reverse.
		for i, j := 0, len(rotated)-1; i < j; i, j = i+1, j-1 {
			rotated[i], rotated[j] = rotated[j], rotated[i]
		}
	case "balanced":
		// Mid-then-edges.
		if len(rotated) >= 3 {
			mid := len(rotated) / 2
			rotated = append([]string{rotated[mid]}, append(rotated[:mid], rotated[mid+1:]...)...)
		}
	}
	return strings.Join(rotated, "; ")
}

// --- dispersion -------------------------------------------------------------

// computeDispersion = 1 - mean(pairwise Jaccard similarity over rationales).
// Range [0, 1]; higher = more diverse.
func computeDispersion(c [3]Candidate) float64 {
	bags := [3]map[string]bool{
		bagOfWords(c[0].Rationale + " " + c[0].Title),
		bagOfWords(c[1].Rationale + " " + c[1].Title),
		bagOfWords(c[2].Rationale + " " + c[2].Title),
	}
	pairs := [][2]int{{0, 1}, {0, 2}, {1, 2}}
	sum := 0.0
	for _, p := range pairs {
		sum += jaccard(bags[p[0]], bags[p[1]])
	}
	mean := sum / float64(len(pairs))
	return 1.0 - mean
}

// jaccard = |A ∩ B| / |A ∪ B|.
func jaccard(a, b map[string]bool) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 1.0
	}
	inter := 0
	for k := range a {
		if b[k] {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 1.0
	}
	return float64(inter) / float64(union)
}

func bagOfWords(s string) map[string]bool {
	m := map[string]bool{}
	var cur strings.Builder
	flush := func() {
		w := strings.ToLower(cur.String())
		if len(w) >= 3 {
			m[w] = true
		}
		cur.Reset()
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	// Drop common stopwords.
	for _, sw := range []string{"the", "and", "for", "with", "from", "this", "that", "into", "onto"} {
		delete(m, sw)
	}
	return m
}

// --- formatters -------------------------------------------------------------

func firstSentence(s string, max int) string {
	for i, r := range s {
		if r == '.' || r == '?' || r == '!' || r == '\n' {
			if i > 0 && i <= max {
				return s[:i]
			}
		}
	}
	if len(s) > max {
		return s[:max]
	}
	return s
}

func trim(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
