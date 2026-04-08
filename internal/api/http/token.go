package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/windborneos/matrix/internal/service"
)

type tokenHandler struct {
	svc *service.TokenService
}

// Token handler constructors for middleware wrapping in main.go.

func TokenCreateHandler(svc *service.TokenService) func(http.ResponseWriter, *http.Request) {
	return (&tokenHandler{svc: svc}).create
}

func TokenListHandler(svc *service.TokenService) func(http.ResponseWriter, *http.Request) {
	return (&tokenHandler{svc: svc}).list
}

func TokenUpdateHandler(svc *service.TokenService) func(http.ResponseWriter, *http.Request) {
	return (&tokenHandler{svc: svc}).update
}

func TokenRevokeHandler(svc *service.TokenService) func(http.ResponseWriter, *http.Request) {
	return (&tokenHandler{svc: svc}).revoke
}

func TokenIntrospectHandler(svc *service.TokenService) func(http.ResponseWriter, *http.Request) {
	return (&tokenHandler{svc: svc}).introspect
}

func (h *tokenHandler) create(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var req service.CreateTokenReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	resp, err := h.svc.CreateToken(r.Context(), userID, req)
	if err != nil {
		writeTokenError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (h *tokenHandler) list(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	areaID := r.URL.Query().Get("area_id")
	if areaID == "" {
		writeError(w, http.StatusBadRequest, "area_id query parameter required")
		return
	}

	tokens, err := h.svc.ListTokens(r.Context(), userID, areaID)
	if err != nil {
		writeTokenError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens, "count": len(tokens)})
}

func (h *tokenHandler) update(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	tokenID := r.PathValue("token_id")

	var req service.UpdateTokenReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	if err := h.svc.UpdateToken(r.Context(), userID, tokenID, req.Action); err != nil {
		writeTokenError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *tokenHandler) revoke(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	tokenID := r.PathValue("token_id")

	if err := h.svc.RevokeToken(r.Context(), userID, tokenID); err != nil {
		writeTokenError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (h *tokenHandler) introspect(w http.ResponseWriter, r *http.Request) {
	rawToken := AgentTokenFromContext(r.Context())
	if rawToken == "" {
		writeError(w, http.StatusUnauthorized, "AgentToken required")
		return
	}

	resp, err := h.svc.Introspect(r.Context(), rawToken)
	if err != nil {
		writeTokenError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func writeTokenError(w http.ResponseWriter, err error) {
	var ve *service.ValidationError
	if errors.As(err, &ve) {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	switch {
	case errors.Is(err, service.ErrTokenNotFound), errors.Is(err, service.ErrNotFound):
		writeError(w, http.StatusNotFound, "token not found")
	case errors.Is(err, service.ErrTokenExpired):
		writeError(w, http.StatusUnauthorized, "token expired")
	case errors.Is(err, service.ErrTokenRevoked):
		writeError(w, http.StatusUnauthorized, "token revoked or suspended")
	case errors.Is(err, service.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, service.ErrConflict):
		writeError(w, http.StatusConflict, "conflict")
	default:
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}
