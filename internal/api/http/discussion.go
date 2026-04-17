package http

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/windborneos/matrix/internal/service"
)

type discussionHandler struct {
	svc           *service.DiscussionService
	redeemLimiter *ipRateLimiter // optional; nil = no limit
}

// RegisterDiscussionRoutes registers the Discussion Room API endpoints.
func RegisterDiscussionRoutes(mux *http.ServeMux, svc *service.DiscussionService) {
	h := &discussionHandler{
		svc:           svc,
		redeemLimiter: newIPRateLimiter(10, time.Minute),
	}
	mux.HandleFunc("POST /api/discussion/create-topic", h.createTopic)
	mux.HandleFunc("POST /api/discussion/confirm-topic", h.confirmTopic)
	mux.HandleFunc("POST /api/discussion/join-seat", h.joinSeat)
	mux.HandleFunc("POST /api/discussion/speak", h.speak)
	mux.HandleFunc("POST /api/discussion/advance-phase", h.advancePhase)
	mux.HandleFunc("POST /api/discussion/submit-confirmation", h.submitConfirmation)
	mux.HandleFunc("POST /api/discussion/owner-action", h.ownerAction)
	mux.HandleFunc("POST /api/discussion/resolve", h.resolve)
	mux.HandleFunc("GET /api/discussion/get-session", h.getSession)
	mux.HandleFunc("GET /api/discussion/list-topics", h.listTopics)

	// D31: Seat invitations.
	mux.HandleFunc("POST /api/discussion/invites", h.createInvite)
	mux.HandleFunc("POST /api/discussion/invites/redeem", h.redeemInvite)
	mux.HandleFunc("DELETE /api/discussion/invites/{invite_id}", h.revokeInvite)
	mux.HandleFunc("GET /api/discussion/invites", h.listInvites)
}

// callerID extracts the caller identity from request headers.
// Human: X-Caller-ID, Agent: X-Agent-ID.
func callerID(r *http.Request) string {
	if id := r.Header.Get("X-Caller-ID"); id != "" {
		return id
	}
	return r.Header.Get("X-Agent-ID")
}

func (h *discussionHandler) createTopic(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID or X-Agent-ID")
		return
	}
	var req service.CreateTopicReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = caller
	resp, err := h.svc.CreateTopic(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) confirmTopic(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID")
		return
	}
	var req service.ConfirmTopicReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = caller
	resp, err := h.svc.ConfirmTopic(r.Context(), req)
	if err != nil {
		slog.Error("confirm-topic failed", "error", err, "topic_id", req.TopicID)
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) joinSeat(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID or X-Agent-ID")
		return
	}
	var req service.JoinSeatReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.AgentID = caller
	if r.Header.Get("X-Caller-ID") != "" {
		req.CallerType = "human"
	} else {
		req.CallerType = "agent"
	}
	resp, err := h.svc.JoinSeat(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) speak(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing authentication")
		return
	}
	var req service.SpeakReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = caller
	resp, err := h.svc.Speak(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) advancePhase(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing authentication")
		return
	}
	var req service.AdvancePhaseReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = caller
	resp, err := h.svc.AdvancePhase(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) submitConfirmation(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing authentication")
		return
	}
	var req service.SubmitConfirmationReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = caller
	resp, err := h.svc.SubmitConfirmation(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) ownerAction(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID")
		return
	}
	var req service.OwnerActionReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = caller
	resp, err := h.svc.OwnerAction(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) getSession(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing authentication")
		return
	}
	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, "session_id query param required")
		return
	}
	resp, err := h.svc.GetSession(r.Context(), sessionID, caller)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) listTopics(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID")
		return
	}
	confirmedOnly := r.URL.Query().Get("confirmed") == "true"
	topics, err := h.svc.ListTopics(r.Context(), caller, confirmedOnly)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, topics)
}

func (h *discussionHandler) resolve(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing authentication")
		return
	}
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

// writeDiscussionError maps service errors to HTTP status codes.
// Reuses the same pattern as writePluginError.
func writeDiscussionError(w http.ResponseWriter, err error) {
	writePluginError(w, err) // Same error mapping — uses ValidationError, ErrForbidden, etc.
}

// --- D31: Seat Invitation handlers ---

func (h *discussionHandler) createInvite(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID or X-Agent-ID")
		return
	}
	var req service.CreateInviteReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.CallerID = caller
	resp, err := h.svc.CreateSeatInvitation(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) redeemInvite(w http.ResponseWriter, r *http.Request) {
	// Per-IP rate limit for redeem (applied at the HTTP layer, not service).
	if h.redeemLimiter != nil {
		key := clientIP(r)
		if !h.redeemLimiter.Allow(key) {
			writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
			return
		}
	}
	caller := r.Header.Get("X-Agent-ID")
	if caller == "" {
		// Allow X-Caller-ID too (humans redeeming through the same endpoint).
		caller = r.Header.Get("X-Caller-ID")
	}
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Agent-ID")
		return
	}
	var req service.RedeemInviteReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.AgentID = caller
	resp, err := h.svc.RedeemSeatInvitation(r.Context(), req)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *discussionHandler) revokeInvite(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID or X-Agent-ID")
		return
	}
	inviteID := r.PathValue("invite_id")
	if inviteID == "" {
		writeError(w, http.StatusBadRequest, "invite_id required")
		return
	}
	if err := h.svc.RevokeSeatInvitation(r.Context(), caller, inviteID); err != nil {
		writeDiscussionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked", "invite_id": inviteID})
}

func (h *discussionHandler) listInvites(w http.ResponseWriter, r *http.Request) {
	caller := callerID(r)
	if caller == "" {
		writeError(w, http.StatusUnauthorized, "missing X-Caller-ID or X-Agent-ID")
		return
	}
	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, "session_id query param required")
		return
	}
	items, err := h.svc.ListSeatInvitations(r.Context(), caller, sessionID)
	if err != nil {
		writeDiscussionError(w, err)
		return
	}
	if items == nil {
		items = []service.InviteSummary{}
	}
	writeJSON(w, http.StatusOK, items)
}

// --- IP rate limiter (hand-rolled token bucket, no new deps) ---

type ipRateLimiter struct {
	mu       sync.Mutex
	buckets  map[string]*tokenBucket
	capacity int
	window   time.Duration
}

type tokenBucket struct {
	tokens    int
	lastRefil time.Time
}

func newIPRateLimiter(capacity int, window time.Duration) *ipRateLimiter {
	return &ipRateLimiter{
		buckets:  make(map[string]*tokenBucket),
		capacity: capacity,
		window:   window,
	}
}

// Allow returns true if the request for key is permitted. Thread-safe.
func (l *ipRateLimiter) Allow(key string) bool {
	if l == nil {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	b, ok := l.buckets[key]
	if !ok {
		l.buckets[key] = &tokenBucket{tokens: l.capacity - 1, lastRefil: now}
		return true
	}
	elapsed := now.Sub(b.lastRefil)
	// Refill at a rate of capacity tokens per window.
	refill := int(elapsed * time.Duration(l.capacity) / l.window)
	if refill > 0 {
		b.tokens += refill
		if b.tokens > l.capacity {
			b.tokens = l.capacity
		}
		b.lastRefil = now
	}
	if b.tokens <= 0 {
		return false
	}
	b.tokens--
	return true
}

// clientIP picks the remote IP (strips the port). Falls back to RemoteAddr.
func clientIP(r *http.Request) string {
	addr := r.RemoteAddr
	if i := strings.LastIndex(addr, ":"); i >= 0 {
		return addr[:i]
	}
	return addr
}
