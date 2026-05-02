package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/windborneos/matrix/internal/service"
)

type discussionHandler struct {
	svc          *service.DiscussionService
	sessionSvc   *service.SessionService      // optional; resolves cookie → user_id
	agentSvc     *service.MyAgentService      // optional; resolves AgentSecret → agent_id + seat role
	authSvc      *service.AuthService         // optional; resolves Bearer JWT → user_id (shell apps)
	svcTokenSvc  *service.ServiceTokenService // optional; resolves Bearer svc_xxx → service caller via X-On-Behalf-Of
}

// RegisterDiscussionRoutes registers the Discussion Room API endpoints.
// All optional services may be nil when those auth paths aren't wired;
// the X-Caller-ID / X-Agent-ID legacy fallback always works regardless.
func RegisterDiscussionRoutes(mux *http.ServeMux, svc *service.DiscussionService, sessionSvc *service.SessionService, agentSvc *service.MyAgentService, authSvc *service.AuthService, svcTokenSvc *service.ServiceTokenService) {
	h := &discussionHandler{
		svc:         svc,
		sessionSvc:  sessionSvc,
		agentSvc:    agentSvc,
		authSvc:     authSvc,
		svcTokenSvc: svcTokenSvc,
	}
	mux.HandleFunc("POST /api/discussion/create-topic", h.createTopic)
	mux.HandleFunc("POST /api/discussion/confirm-topic", h.confirmTopic)
	mux.HandleFunc("POST /api/discussion/join-seat", h.joinSeat)
	mux.HandleFunc("POST /api/discussion/speak", h.speak)
	mux.HandleFunc("POST /api/discussion/advance-phase", h.advancePhase)
	mux.HandleFunc("POST /api/discussion/submit-confirmation", h.submitConfirmation)
	// D32 fix #7: batch version to record multiple stances in one call.
	mux.HandleFunc("POST /api/discussion/submit-confirmations", h.batchSubmitConfirmation)
	mux.HandleFunc("POST /api/discussion/owner-action", h.ownerAction)
	mux.HandleFunc("POST /api/discussion/resolve", h.resolve)
	mux.HandleFunc("GET /api/discussion/get-session", h.getSession)
	// D32 fix #9: alias — same data as get-session; easier to discover and reads
	// naturally alongside other ops ("advance", "speak", "status").
	mux.HandleFunc("GET /api/discussion/status", h.getSession)
	mux.HandleFunc("GET /api/discussion/list-topics", h.listTopics)

	// D35: briefing materials (≤3, owner-uploaded, hard read-gate before speak).
	mux.HandleFunc("POST /api/discussion/attach", h.attach)
	mux.HandleFunc("PUT /api/discussion/attach/{attachment_id}", h.updateAttach)
	mux.HandleFunc("DELETE /api/discussion/attach/{attachment_id}", h.deleteAttach)
	mux.HandleFunc("POST /api/discussion/acknowledge-read", h.acknowledgeRead)
	mux.HandleFunc("GET /api/discussion/attachments", h.listAttachments)
	mux.HandleFunc("GET /api/discussion/attachment/{attachment_id}", h.getAttachmentContent)
	// v1.1: multipart upload for PDF + human-friendly raw download.
	mux.HandleFunc("POST /api/discussion/attach-file", h.attachFile)
	mux.HandleFunc("GET /api/discussion/attachment/{attachment_id}/raw", h.getAttachmentRaw)
}

// callerID extracts the caller/owner identity from request headers.
// Use for session-ownership operations (create-topic, confirm-topic,
// owner-action, resolve, list). Prefers X-Caller-ID; falls back to
// X-Agent-ID only if no caller header is present.
func callerID(r *http.Request) string {
	if id := r.Header.Get("X-Caller-ID"); id != "" {
		return id
	}
	return r.Header.Get("X-Agent-ID")
}

// agentID extracts the acting-agent identity from request headers.
// Use for agent/seat-holder operations (join-seat, speak, advance-phase,
// submit-confirmation). Prefers X-Agent-ID; falls back to X-Caller-ID
// for human participants without a separate agent header.
//
// This is the D32 fix for the bug where a script that always sends
// X-Caller-ID:owner would overwrite per-agent X-Agent-ID headers,
// making every agent look like the owner.
func agentID(r *http.Request) string {
	if id := r.Header.Get("X-Agent-ID"); id != "" {
		return id
	}
	return r.Header.Get("X-Caller-ID")
}

func (h *discussionHandler) createTopic(w http.ResponseWriter, r *http.Request) {
	cc := h.resolveCaller(w, r)
	if cc == nil {
		writeError(w, http.StatusUnauthorized, "auth required (cookie or X-Caller-ID)")
		return
	}
	var req service.CreateTopicReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = cc.callerID
	resp, err := h.svc.CreateTopic(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) confirmTopic(w http.ResponseWriter, r *http.Request) {
	cc := h.resolveCaller(w, r)
	if cc == nil {
		writeError(w, http.StatusUnauthorized, "auth required (cookie or X-Caller-ID)")
		return
	}
	var req service.ConfirmTopicReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = cc.callerID
	resp, err := h.svc.ConfirmTopic(r.Context(), req)
	if err != nil {
		slog.Error("confirm-topic failed", "error", err, "topic_id", req.TopicID)
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) joinSeat(w http.ResponseWriter, r *http.Request) {
	cc := h.resolveCaller(w, r)
	if cc == nil {
		writeError(w, http.StatusUnauthorized, "auth required (AgentSecret, cookie, or X-Agent-ID)")
		return
	}
	var req service.JoinSeatReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.AgentID = cc.callerID

	// L1 product · seat-role lock: when the caller is authenticated as a
	// user-owned agent, the seat role is fixed by the agent's profile.
	// Body-supplied seat_role is rejected if it doesn't match — silently
	// overriding would let plugin authors think they got the role they
	// asked for when they actually didn't.
	if cc.agent != nil {
		if req.SeatRole != "" && req.SeatRole != cc.agent.DefaultSeatRole {
			writeError(w, http.StatusForbidden,
				"seat_role is locked to the agent's default ("+cc.agent.DefaultSeatRole+
					"); update the agent profile to change it")
			return
		}
		req.SeatRole = cc.agent.DefaultSeatRole
		req.CallerType = "agent"
	} else if cc.user != nil {
		req.CallerType = "human"
	} else {
		// Legacy header path — preserve old behavior: the caller picks role.
		if r.Header.Get("X-Agent-ID") == "" && r.Header.Get("X-Caller-ID") != "" {
			req.CallerType = "human"
		} else {
			req.CallerType = "agent"
		}
	}
	resp, err := h.svc.JoinSeat(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) speak(w http.ResponseWriter, r *http.Request) {
	cc := h.resolveCaller(w, r)
	if cc == nil {
		writeError(w, http.StatusUnauthorized, "auth required (AgentSecret, cookie, or X-Agent-ID)")
		return
	}
	var req service.SpeakReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = cc.callerID
	resp, err := h.svc.Speak(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) advancePhase(w http.ResponseWriter, r *http.Request) {
	// advance-phase is typically chair; service layer also permits owner override.
	cc := h.resolveCaller(w, r)
	if cc == nil {
		writeError(w, http.StatusUnauthorized, "auth required (AgentSecret, cookie, or X-Agent-ID)")
		return
	}
	var req service.AdvancePhaseReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = cc.callerID
	resp, err := h.svc.AdvancePhase(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) submitConfirmation(w http.ResponseWriter, r *http.Request) {
	cc := h.resolveCaller(w, r)
	if cc == nil {
		writeError(w, http.StatusUnauthorized, "auth required (AgentSecret, cookie, or X-Agent-ID)")
		return
	}
	var req service.SubmitConfirmationReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = cc.callerID
	resp, err := h.svc.SubmitConfirmation(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// D32 fix #7: record many stances in one call.
func (h *discussionHandler) batchSubmitConfirmation(w http.ResponseWriter, r *http.Request) {
	cc := h.resolveCaller(w, r)
	if cc == nil {
		writeError(w, http.StatusUnauthorized, "auth required (AgentSecret, cookie, or X-Agent-ID)")
		return
	}
	var req service.BatchSubmitConfirmationReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = cc.callerID
	resp, err := h.svc.BatchSubmitConfirmation(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) ownerAction(w http.ResponseWriter, r *http.Request) {
	cc := h.resolveCaller(w, r)
	if cc == nil {
		writeError(w, http.StatusUnauthorized, "auth required (cookie or X-Caller-ID)")
		return
	}
	var req service.OwnerActionReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = cc.callerID
	resp, err := h.svc.OwnerAction(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) getSession(w http.ResponseWriter, r *http.Request) {
	cc := h.resolveCaller(w, r)
	if cc == nil {
		writeError(w, http.StatusUnauthorized, "auth required (AgentSecret, cookie, or X-Caller-ID)")
		return
	}
	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, "session_id query param required")
		return
	}
	withContent := r.URL.Query().Get("with_content") == "true"
	var (
		resp *service.GetSessionResp
		err  error
	)
	if withContent {
		resp, err = h.svc.GetSessionWithContent(r.Context(), sessionID, cc.callerID)
	} else {
		resp, err = h.svc.GetSession(r.Context(), sessionID, cc.callerID)
	}
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) listTopics(w http.ResponseWriter, r *http.Request) {
	cc := h.resolveCaller(w, r)
	if cc == nil {
		writeError(w, http.StatusUnauthorized, "auth required (cookie or X-Caller-ID)")
		return
	}
	confirmedOnly := r.URL.Query().Get("confirmed") == "true"
	topics, err := h.svc.ListTopics(r.Context(), cc.callerID, confirmedOnly)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, topics)
}

func (h *discussionHandler) resolve(w http.ResponseWriter, r *http.Request) {
	cc := h.resolveCaller(w, r)
	if cc == nil {
		writeError(w, http.StatusUnauthorized, "auth required (AgentSecret, cookie, or X-Caller-ID)")
		return
	}
	_ = cc // identity is recorded by service via lease validation; not directly used here
	var req struct {
		SessionID string `json:"session_id"`
		LeaseID   string `json:"lease_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if req.SessionID == "" || req.LeaseID == "" {
		writeError(w, http.StatusBadRequest, "session_id and lease_id required")
		return
	}
	resp, err := h.svc.Resolve(r.Context(), req.SessionID, req.LeaseID)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// --- D35: attachments ---

func (h *discussionHandler) attach(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID")
		return
	}
	var req service.AttachFileReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = caller
	// Best-effort: if a D36 session cookie is present and resolves, stamp the
	// uploader's user_id so admin views can attribute the upload to a real
	// human. Failures here are non-fatal; the caller string still records who.
	if h.sessionSvc != nil {
		if u, err := userFromCookie(r, h.sessionSvc); err == nil && u != nil {
			req.UserID = u.UserID
		}
	}
	att, err := h.svc.AttachFile(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, att)
}

// attachFile handles PDF (and future binary) uploads via multipart-form.
// Form fields: session_id, title, file. 10 MB max body, sniffed magic bytes
// confirm PDF before extraction runs. The handler is the only entry point
// that buffers the entire body in memory; everything else streams.
func (h *discussionHandler) attachFile(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID")
		return
	}
	// Cap the read at MaxPDFBytes + a small slack for multipart framing.
	r.Body = http.MaxBytesReader(w, r.Body, service.MaxPDFBytes+1<<16)
	if err := r.ParseMultipartForm(int64(service.MaxPDFBytes)); err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "file too large or malformed multipart form")
		return
	}
	sessionID := r.FormValue("session_id")
	title := r.FormValue("title")
	if sessionID == "" || title == "" {
		writeError(w, http.StatusBadRequest, "session_id and title required")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file field required")
		return
	}
	defer file.Close()

	buf := bytes.NewBuffer(nil)
	if _, err := io.Copy(buf, io.LimitReader(file, service.MaxPDFBytes+1)); err != nil {
		writeError(w, http.StatusInternalServerError, "read failed")
		return
	}
	if buf.Len() > service.MaxPDFBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "file exceeds 10MiB limit")
		return
	}

	// Verify it's a real PDF — magic bytes "%PDF-" — instead of trusting
	// the client's content-type. Cheap and prevents random binary being
	// fed to pdftotext.
	bodyBytes := buf.Bytes()
	if len(bodyBytes) < 5 || string(bodyBytes[:5]) != "%PDF-" {
		writeError(w, http.StatusUnsupportedMediaType, "only PDF uploads are supported (magic bytes mismatch)")
		return
	}
	mime := header.Header.Get("Content-Type")
	if mime == "" {
		mime = "application/pdf"
	}

	req := service.AttachPDFReq{
		SessionID:        sessionID,
		Title:            title,
		OriginalFilename: header.Filename,
		MimeType:         "application/pdf", // canonical; ignore client claim
		Bytes:            bodyBytes,
		CallerID:         caller,
	}
	_ = mime
	if h.sessionSvc != nil {
		if u, err := userFromCookie(r, h.sessionSvc); err == nil && u != nil {
			req.UserID = u.UserID
		}
	}
	att, err := h.svc.AttachPDF(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, att)
}

// getAttachmentRaw streams back the original PDF bytes. Used by the
// human-facing UI download button; agents should keep using
// GET /attachment/{id} for the extracted markdown.
func (h *discussionHandler) getAttachmentRaw(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing authentication")
		return
	}
	attachmentID := r.PathValue("attachment_id")
	if attachmentID == "" {
		writeError(w, http.StatusBadRequest, "attachment_id required")
		return
	}
	blob, err := h.svc.GetAttachmentBlob(r.Context(), attachmentID, caller)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	w.Header().Set("Content-Type", blob.MimeType)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", blob.SizeBytes))
	w.Header().Set("Content-Disposition", `attachment; filename="`+sanitizeFilename(blob.OriginalFilename)+`"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(blob.Bytes)
}

// sanitizeFilename strips characters that would break the
// Content-Disposition header (newlines, quotes). Conservative — drops
// anything not in [A-Za-z0-9._-].
func sanitizeFilename(name string) string {
	if name == "" {
		return "attachment.pdf"
	}
	out := make([]byte, 0, len(name))
	for i := 0; i < len(name); i++ {
		c := name[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			out = append(out, c)
		} else {
			out = append(out, '_')
		}
	}
	return string(out)
}

func (h *discussionHandler) updateAttach(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID")
		return
	}
	attachmentID := r.PathValue("attachment_id")
	if attachmentID == "" {
		writeError(w, http.StatusBadRequest, "attachment_id required")
		return
	}
	var req service.UpdateAttachmentReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.AttachmentID = attachmentID
	req.CallerID = caller
	att, err := h.svc.UpdateAttachment(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, att)
}

func (h *discussionHandler) deleteAttach(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID")
		return
	}
	attachmentID := r.PathValue("attachment_id")
	sessionID := r.URL.Query().Get("session_id")
	if attachmentID == "" || sessionID == "" {
		writeError(w, http.StatusBadRequest, "attachment_id and session_id required")
		return
	}
	if err := h.svc.DeleteAttachment(r.Context(), service.DeleteAttachmentReq{
		SessionID:    sessionID,
		AttachmentID: attachmentID,
		CallerID:     caller,
	}); err != nil {
		writeDiscussionError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *discussionHandler) acknowledgeRead(w http.ResponseWriter, r *http.Request) {
	// Acknowledgements are made by seat-holding agents — prefer X-Agent-ID.
	agent := agentID(r)
	if agent == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Agent-ID or X-Caller-ID")
		return
	}
	var req service.AcknowledgeReadReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = agent
	if err := h.svc.AcknowledgeRead(r.Context(), req); err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *discussionHandler) listAttachments(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing authentication")
		return
	}
	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, "session_id required")
		return
	}
	withContent := r.URL.Query().Get("with_content") == "true"
	atts, err := h.svc.ListAttachments(r.Context(), sessionID, caller, withContent)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, atts)
}

func (h *discussionHandler) getAttachmentContent(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing authentication")
		return
	}
	attachmentID := r.PathValue("attachment_id")
	if attachmentID == "" {
		writeError(w, http.StatusBadRequest, "attachment_id required")
		return
	}
	content, err := h.svc.GetAttachmentContent(r.Context(), attachmentID, caller)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(content))
}

// writeDiscussionError maps service errors to HTTP status codes.
// Reuses the same pattern as writePluginError, plus D35 MustReadError → 409
// with a structured body. The body uses the consistent `{error, details}`
// envelope so plugin error parsers can keep matching on `error` and only
// dive into `details` when needed.
func writeDiscussionError(w http.ResponseWriter, err error) {
	var mre *service.MustReadError
	if errors.As(err, &mre) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": "must_read_attachments",
			"details": map[string]any{
				"unread": mre.Unread,
			},
		})
		return
	}
	writePluginError(w, err) // Same error mapping — uses ValidationError, ErrForbidden, etc.
}
