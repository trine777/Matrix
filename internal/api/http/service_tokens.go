package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/windborneos/matrix/internal/service"
)

// L1 product · admin endpoints for managing service tokens used by
// trusted proxies (FYD, other shell backends) to call Matrix on behalf
// of their own end users.
//
//   POST   /api/admin/service-tokens               create + return raw token (once)
//   GET    /api/admin/service-tokens               list (no token values)
//   DELETE /api/admin/service-tokens/{name}        revoke (soft; keeps audit row)

type serviceTokenHandler struct {
	svc *service.ServiceTokenService
}

// RegisterServiceTokenAdminRoutes wires the admin-only service-token
// endpoints. adminMW must be the same RequireAdminToken middleware used
// by /api/admin/* — it carries the deploy/admin token check.
func RegisterServiceTokenAdminRoutes(mux *http.ServeMux, svc *service.ServiceTokenService, adminMW func(http.Handler) http.Handler) {
	if svc == nil {
		return
	}
	h := &serviceTokenHandler{svc: svc}
	mux.Handle("POST /api/admin/service-tokens", adminMW(http.HandlerFunc(h.create)))
	mux.Handle("GET /api/admin/service-tokens", adminMW(http.HandlerFunc(h.list)))
	mux.Handle("DELETE /api/admin/service-tokens/{name}", adminMW(http.HandlerFunc(h.revoke)))
}

func (h *serviceTokenHandler) create(w http.ResponseWriter, r *http.Request) {
	var req service.CreateServiceTokenReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	// CreatedBy left empty — admin middleware doesn't surface a
	// user identity. Could be tagged with the calling IP if needed later.
	resp, err := h.svc.CreateServiceToken(r.Context(), req)
	if err != nil {
		writeServiceTokenError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (h *serviceTokenHandler) list(w http.ResponseWriter, r *http.Request) {
	tokens, err := h.svc.ListServiceTokens(r.Context())
	if err != nil {
		writeServiceTokenError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"service_tokens": tokens,
	})
}

func (h *serviceTokenHandler) revoke(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" {
		writeError(w, http.StatusBadRequest, "name required")
		return
	}
	if err := h.svc.RevokeServiceToken(r.Context(), name); err != nil {
		writeServiceTokenError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeServiceTokenError(w http.ResponseWriter, err error) {
	var ve *service.ValidationError
	if errors.As(err, &ve) {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if errors.Is(err, service.ErrAlreadyExists) {
		writeError(w, http.StatusConflict, "name already taken")
		return
	}
	if errors.Is(err, service.ErrNotFound) {
		writeError(w, http.StatusNotFound, "service token not found")
		return
	}
	writeError(w, http.StatusInternalServerError, "internal error")
}
