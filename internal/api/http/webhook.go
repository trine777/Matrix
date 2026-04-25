package http

import (
	"errors"
	"io"
	"net/http"

	"github.com/windborneos/matrix/internal/service"
)

type webhookHandler struct {
	svc *service.WebhookService
}

// RegisterWebhookRoutes registers inbound CI/deploy webhook receivers and
// the read-side admin endpoint for cross-machine state reconstruction.
// adminMW gates only the /api/admin/* route; the public /api/webhook/github
// endpoint authenticates via X-Hub-Signature-256 and is not adminMW-gated.
func RegisterWebhookRoutes(mux *http.ServeMux, svc *service.WebhookService, adminMW func(http.Handler) http.Handler) {
	h := &webhookHandler{svc: svc}
	mux.HandleFunc("POST /api/webhook/github", h.github)
	if adminMW == nil {
		mux.Handle("GET /api/admin/tasks/{task_id}/webhook-events", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusServiceUnavailable, "admin endpoint disabled: no auth middleware configured")
		}))
		return
	}
	mux.Handle("GET /api/admin/tasks/{task_id}/webhook-events", adminMW(http.HandlerFunc(h.listByTask)))
}

func (h *webhookHandler) github(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "cannot read body")
		return
	}
	sig := r.Header.Get("X-Hub-Signature-256")
	if err := h.svc.VerifyGithubSignature(body, sig); err != nil {
		if errors.Is(err, service.ErrWebhookSecretMissing) {
			writeError(w, http.StatusServiceUnavailable, "webhook secret not configured")
			return
		}
		writeError(w, http.StatusUnauthorized, "invalid signature")
		return
	}
	req := service.GithubWebhookReq{
		RawBody:    body,
		Signature:  sig,
		DeliveryID: r.Header.Get("X-GitHub-Delivery"),
		EventType:  r.Header.Get("X-GitHub-Event"),
	}
	resp, err := h.svc.HandleGithub(r.Context(), req)
	if err != nil {
		writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *webhookHandler) listByTask(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		notImplemented(w, r)
		return
	}
	taskID := r.PathValue("task_id")
	events, err := h.svc.ListWebhookEventsByTask(r.Context(), taskID)
	if err != nil {
		writePluginError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"task_id": taskID,
		"events":  events,
	})
}
