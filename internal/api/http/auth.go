package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"

	"github.com/windborneos/matrix/internal/service"
)

type authHandler struct {
	svc *service.AuthService
}

// RegisterAuthRoutes registers the bootstrap endpoint (deploy-token protected, not JWT).
// Register and login are registered in main.go with rate limiting middleware.
func RegisterAuthRoutes(mux *http.ServeMux, svc *service.AuthService) {
	if svc == nil {
		return
	}
	h := &authHandler{svc: svc}
	mux.HandleFunc("POST /api/auth/bootstrap", h.bootstrap)
}

// AuthRegisterHandler returns the register handler for middleware wrapping.
func AuthRegisterHandler(svc *service.AuthService) func(http.ResponseWriter, *http.Request) {
	h := &authHandler{svc: svc}
	return h.register
}

// AuthLoginHandler returns the login handler for middleware wrapping.
func AuthLoginHandler(svc *service.AuthService) func(http.ResponseWriter, *http.Request) {
	h := &authHandler{svc: svc}
	return h.login
}

func (h *authHandler) register(w http.ResponseWriter, r *http.Request) {
	var req service.RegisterReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.Register(r.Context(), req)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (h *authHandler) login(w http.ResponseWriter, r *http.Request) {
	var req service.LoginReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.Login(r.Context(), req)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *authHandler) bootstrap(w http.ResponseWriter, r *http.Request) {
	// Protected by MATRIX_DEPLOY_TOKEN.
	deployToken := os.Getenv("MATRIX_DEPLOY_TOKEN")
	if deployToken == "" {
		writeError(w, http.StatusForbidden, "bootstrap disabled (MATRIX_DEPLOY_TOKEN not set)")
		return
	}
	provided := r.Header.Get("X-Deploy-Token")
	if provided == "" || provided != deployToken {
		writeError(w, http.StatusForbidden, "invalid deploy token")
		return
	}

	var req service.BootstrapReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	resp, err := h.svc.Bootstrap(r.Context(), req)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

func writeAuthError(w http.ResponseWriter, err error) {
	var ve *service.ValidationError
	if errors.As(err, &ve) {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if errors.Is(err, service.ErrAuthEmailTaken) {
		writeError(w, http.StatusConflict, "email already registered")
		return
	}
	if errors.Is(err, service.ErrAuthInvalidCredentials) {
		writeError(w, http.StatusUnauthorized, "invalid email or password")
		return
	}
	if errors.Is(err, service.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	writeError(w, http.StatusInternalServerError, "internal error")
}
