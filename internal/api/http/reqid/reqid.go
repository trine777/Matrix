package reqid

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
)

// FromRequest returns the X-Request-ID header value, or generates a short random ID.
func FromRequest(r *http.Request) string {
	if id := r.Header.Get("X-Request-ID"); id != "" {
		return id
	}
	b := make([]byte, 4)
	rand.Read(b)
	return hex.EncodeToString(b)
}
