package http_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	handler "github.com/windborneos/matrix/internal/api/http"
)

// adminAuthHarness builds a minimal mux that exposes a single guarded handler
// behind RequireAdminToken. AuditStore left nil — tests focus on auth logic.
func adminAuthHarness(t *testing.T, primary, next string, mode handler.AdminAuthMode) http.Handler {
	t.Helper()
	mw := handler.RequireAdminToken(handler.AdminAuthConfig{
		PrimaryToken: primary,
		NextToken:    next,
		Mode:         mode,
	})
	return mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	}))
}

// withTriple sets the D27 caller×framework×model headers required by the
// middleware. Tests that target token-failure paths must still send these.
func withTriple(r *http.Request) *http.Request {
	r.Header.Set("X-Caller-ID", "test-caller")
	r.Header.Set("X-Framework", "test-framework")
	r.Header.Set("X-Model", "test-model")
	return r
}

func TestAdminAuth_ServerTokenUnset_503(t *testing.T) {
	h := adminAuthHarness(t, "", "", handler.AdminAuthModeEnforce)
	r := withTriple(httptest.NewRequest("GET", "/api/admin/rooms", nil))
	r.Header.Set("Authorization", "Bearer anything")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 (no token configured), got %d", w.Code)
	}
}

func TestAdminAuth_MissingD27Triple_401(t *testing.T) {
	h := adminAuthHarness(t, "secret", "", handler.AdminAuthModeEnforce)
	r := httptest.NewRequest("GET", "/api/admin/rooms", nil)
	r.Header.Set("Authorization", "Bearer secret")
	// no triple headers
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 (missing triple), got %d", w.Code)
	}
}

func TestAdminAuth_MissingHeader_401(t *testing.T) {
	h := adminAuthHarness(t, "secret", "", handler.AdminAuthModeEnforce)
	r := withTriple(httptest.NewRequest("GET", "/api/admin/rooms", nil))
	// no Authorization header
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 (missing Authorization), got %d", w.Code)
	}
}

func TestAdminAuth_WrongToken_401(t *testing.T) {
	h := adminAuthHarness(t, "secret", "", handler.AdminAuthModeEnforce)
	r := withTriple(httptest.NewRequest("GET", "/api/admin/rooms", nil))
	r.Header.Set("Authorization", "Bearer wrong")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 (wrong token), got %d", w.Code)
	}
}

func TestAdminAuth_LowercaseBearer_200(t *testing.T) {
	h := adminAuthHarness(t, "secret", "", handler.AdminAuthModeEnforce)
	r := withTriple(httptest.NewRequest("GET", "/api/admin/rooms", nil))
	r.Header.Set("Authorization", "bearer secret") // lowercase, must work
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 (lowercase bearer accepted), got %d", w.Code)
	}
}

func TestAdminAuth_DualToken_NextAccepted(t *testing.T) {
	h := adminAuthHarness(t, "primary", "next-rotation", handler.AdminAuthModeEnforce)
	r := withTriple(httptest.NewRequest("GET", "/api/admin/rooms", nil))
	r.Header.Set("Authorization", "Bearer next-rotation")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 (NextToken accepted during rotation), got %d", w.Code)
	}
}

func TestAdminAuth_EmptyBearer_401(t *testing.T) {
	h := adminAuthHarness(t, "secret", "", handler.AdminAuthModeEnforce)
	r := withTriple(httptest.NewRequest("GET", "/api/admin/rooms", nil))
	r.Header.Set("Authorization", "Bearer ") // empty token after prefix
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 (empty token), got %d", w.Code)
	}
}

func TestAdminAuth_WarnMode_PassesThroughWithLog(t *testing.T) {
	// In warn mode, wrong-token request still passes through to handler
	// (returns 200), but log emits admin.auth.fail. We can't assert the log
	// here without a custom handler; verifying pass-through is sufficient.
	h := adminAuthHarness(t, "secret", "", handler.AdminAuthModeWarn)
	r := withTriple(httptest.NewRequest("GET", "/api/admin/rooms", nil))
	r.Header.Set("Authorization", "Bearer wrong")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 (warn mode pass-through), got %d", w.Code)
	}
}

func TestAdminAuth_HappyPath_200(t *testing.T) {
	h := adminAuthHarness(t, "secret", "", handler.AdminAuthModeEnforce)
	r := withTriple(httptest.NewRequest("GET", "/api/admin/rooms", nil))
	r.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 (happy path), got %d", w.Code)
	}
}
