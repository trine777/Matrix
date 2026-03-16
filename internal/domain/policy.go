package domain

// SeatPolicy controls seat allocation for a Room Definition.
type SeatPolicy struct {
	MaxSeats      int  `json:"max_seats"`
	AllowTakeover bool `json:"allow_takeover"`
	TTL           int  `json:"ttl"`           // heartbeat timeout (seconds)
	GracePeriod   int  `json:"grace_period"`  // heartbeat_lost grace (seconds)
}

// DefaultSeatPolicy returns v1 defaults per spec.
func DefaultSeatPolicy() SeatPolicy {
	return SeatPolicy{
		MaxSeats:      1,
		AllowTakeover: true,
		TTL:           300,
		GracePeriod:   30,
	}
}

// InstancePolicy controls room instance lifecycle.
type InstancePolicy struct {
	MaxRetries          int  `json:"max_retries"`
	MaxRevisionRounds   int  `json:"max_revision_rounds"`
	MaxBlockedDuration  int  `json:"max_blocked_duration"` // seconds
	HumanReviewRequired bool `json:"human_review_required"`
}

// DefaultInstancePolicy returns v1 defaults per spec.
func DefaultInstancePolicy() InstancePolicy {
	return InstancePolicy{
		MaxRetries:          3,
		MaxRevisionRounds:   3,
		MaxBlockedDuration:  3600,
		HumanReviewRequired: false,
	}
}

// ReviewPolicy controls who may review artifacts from a Room.
type ReviewPolicy struct {
	AllowedReviewers []string `json:"allowed_reviewers"`
}
