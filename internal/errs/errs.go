// Package errs holds Matrix's shared domain errors.
//
// They live outside internal/service so that extracted packages (identity,
// discussion, platform) can reference the same sentinels without importing
// the whole service package. internal/service keeps thin aliases so existing
// call sites (errors.Is(err, service.ErrNotFound)) are unchanged.
package errs

import "errors"

// Domain errors shared across services.
var (
	ErrNotFound        = errors.New("not found")
	ErrAlreadyExists   = errors.New("already exists")
	ErrUnauthorized    = errors.New("unauthorized")
	ErrForbidden       = errors.New("forbidden")
	ErrGone            = errors.New("gone")
	ErrConflict        = errors.New("conflict")
	ErrTaskIDConflict  = errors.New("task_id already exists")
	ErrPayloadMismatch = errors.New("idempotency_key reused with different payload")
	ErrIdempotencyHit  = errors.New("idempotency hit")
	ErrIdempotencyMiss = errors.New("idempotency conflict")
)

// ValidationError indicates a client-supplied value is invalid.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	if e.Field != "" {
		return e.Field + ": " + e.Message
	}
	return e.Message
}

// NewValidation builds a ValidationError.
func NewValidation(field, msg string) error {
	return &ValidationError{Field: field, Message: msg}
}
