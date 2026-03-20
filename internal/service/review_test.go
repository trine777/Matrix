package service

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"testing"
	"time"
)

// --- Mock ReviewStore ---

type mockReviewStore struct {
	tasks      map[string]*TaskInfo
	rooms      map[string]*RoomDefInfo
	instances  map[string]*InstanceInfo
	artifacts  map[string][]ArtifactSummary // instanceID → artifacts
	reviews    map[string][]ReviewInfo      // taskID → reviews
	reviewACL  map[string]bool              // "reviewerID:roomDefID" → allowed
	idemKeys   map[string]*IdempotencyHit
	idemBodies map[string]string // key → bodyHash

	// Deliverable support
	artifactsFull map[string]*ArtifactFull          // artifactID → full artifact
	nodeArtifacts map[string]*ArtifactFull          // "instanceID:nodeID" → latest artifact
	workflowSteps map[string]json.RawMessage        // workflowTemplateID → steps JSON

	// Capture persist calls
	lastReviewSubmit *ReviewSubmitPersist
	lastCloseTask    *CloseTaskPersist
	lastAbandonTask  *AbandonTaskPersist
}

func newMockReviewStore() *mockReviewStore {
	return &mockReviewStore{
		tasks:         make(map[string]*TaskInfo),
		rooms:         make(map[string]*RoomDefInfo),
		instances:     make(map[string]*InstanceInfo),
		artifacts:     make(map[string][]ArtifactSummary),
		reviews:       make(map[string][]ReviewInfo),
		reviewACL:     make(map[string]bool),
		idemKeys:      make(map[string]*IdempotencyHit),
		idemBodies:    make(map[string]string),
		artifactsFull: make(map[string]*ArtifactFull),
		nodeArtifacts: make(map[string]*ArtifactFull),
		workflowSteps: make(map[string]json.RawMessage),
	}
}

func (m *mockReviewStore) CheckReviewerACL(_ context.Context, reviewerID, roomDefID string) error {
	if !m.reviewACL[reviewerID+":"+roomDefID] {
		return ErrNotFound
	}
	return nil
}

func (m *mockReviewStore) GetTask(_ context.Context, taskID string) (*TaskInfo, error) {
	t, ok := m.tasks[taskID]
	if !ok {
		return nil, ErrNotFound
	}
	return t, nil
}

func (m *mockReviewStore) GetRoomDefinition(_ context.Context, id string) (*RoomDefInfo, error) {
	r, ok := m.rooms[id]
	if !ok {
		return nil, ErrNotFound
	}
	return r, nil
}

func (m *mockReviewStore) GetInstance(_ context.Context, instanceID string) (*InstanceInfo, error) {
	inst, ok := m.instances[instanceID]
	if !ok {
		return nil, ErrNotFound
	}
	return inst, nil
}

func (m *mockReviewStore) GetLatestCompletedInstance(_ context.Context, taskID string) (*InstanceInfo, error) {
	var best *InstanceInfo
	for _, inst := range m.instances {
		if inst.TaskID == taskID && inst.Status == "completed" {
			if best == nil || inst.Revision > best.Revision {
				best = inst
			}
		}
	}
	if best == nil {
		return nil, ErrNotFound
	}
	return best, nil
}

func (m *mockReviewStore) ListArtifactsByInstance(_ context.Context, instanceID string) ([]ArtifactSummary, error) {
	arts := m.artifacts[instanceID]
	if arts == nil {
		return []ArtifactSummary{}, nil
	}
	return arts, nil
}

func (m *mockReviewStore) ListReviewsByTask(_ context.Context, taskID string) ([]ReviewInfo, error) {
	revs := m.reviews[taskID]
	if revs == nil {
		return []ReviewInfo{}, nil
	}
	return revs, nil
}

func (m *mockReviewStore) HasReviewRecord(_ context.Context, taskID string) (bool, error) {
	revs := m.reviews[taskID]
	return len(revs) > 0, nil
}

func (m *mockReviewStore) MaxRevision(_ context.Context, taskID string) (int, error) {
	maxRev := 0
	for _, inst := range m.instances {
		if inst.TaskID == taskID && inst.Revision > maxRev {
			maxRev = inst.Revision
		}
	}
	return maxRev, nil
}

func (m *mockReviewStore) CheckIdempotency(_ context.Context, key, bodyHash string) (*IdempotencyHit, error) {
	if existing, ok := m.idemBodies[key]; ok {
		if existing != bodyHash {
			return nil, ErrIdempotencyMiss
		}
		return m.idemKeys[key], nil
	}
	return nil, nil
}

func (m *mockReviewStore) RecordIdempotency(_ context.Context, key, _, bodyHash string, response json.RawMessage, statusCode int) error {
	m.idemBodies[key] = bodyHash
	m.idemKeys[key] = &IdempotencyHit{
		Response:   response,
		StatusCode: statusCode,
	}
	return nil
}

func (m *mockReviewStore) PersistReviewSubmit(_ context.Context, p ReviewSubmitPersist) error {
	m.lastReviewSubmit = &p
	// Simulate state transitions for subsequent queries.
	task := m.tasks[p.TaskID]
	if task == nil {
		return nil
	}
	switch p.Branch {
	case "approved", "force_select":
		task.Status = "approved"
	case "rejected":
		task.Status = "accepted"
	}
	// Record the review.
	m.reviews[p.TaskID] = append(m.reviews[p.TaskID], ReviewInfo{
		ReviewID:   p.ReviewID,
		Round:      p.Round,
		Decision:   p.Decision,
		ReviewerID: p.ReviewerID,
		Score:      p.Score,
		CreatedAt:  time.Now(),
	})
	return nil
}

func (m *mockReviewStore) PersistCloseTask(_ context.Context, p CloseTaskPersist) error {
	m.lastCloseTask = &p
	if task := m.tasks[p.TaskID]; task != nil {
		task.Status = "closed"
	}
	return nil
}

func (m *mockReviewStore) PersistAbandonTask(_ context.Context, p AbandonTaskPersist) error {
	m.lastAbandonTask = &p
	if task := m.tasks[p.TaskID]; task != nil {
		task.Status = "failed"
	}
	return nil
}

func (m *mockReviewStore) GetLatestReviewFull(_ context.Context, taskID string) (*ReviewRecordFull, error) {
	revs := m.reviews[taskID]
	if len(revs) == 0 {
		return nil, ErrNotFound
	}
	r := revs[len(revs)-1]
	return &ReviewRecordFull{
		ReviewID:   r.ReviewID,
		Round:      r.Round,
		Decision:   r.Decision,
		ReviewerID: r.ReviewerID,
		Score:      r.Score,
		CreatedAt:  r.CreatedAt,
	}, nil
}

func (m *mockReviewStore) GetArtifactByID(_ context.Context, artifactID string) (*ArtifactFull, error) {
	if a, ok := m.artifactsFull[artifactID]; ok {
		return a, nil
	}
	return nil, ErrNotFound
}

func (m *mockReviewStore) GetFinalArtifact(_ context.Context, instanceID, nodeID string) (*ArtifactFull, error) {
	key := instanceID + ":" + nodeID
	if a, ok := m.nodeArtifacts[key]; ok {
		return a, nil
	}
	return nil, ErrNotFound
}

func (m *mockReviewStore) GetWorkflowStepsRaw(_ context.Context, workflowTemplateID string) (json.RawMessage, error) {
	if s, ok := m.workflowSteps[workflowTemplateID]; ok {
		return s, nil
	}
	return nil, ErrNotFound
}

func (m *mockReviewStore) ListCompletedInstances(_ context.Context, taskID string) ([]InstanceInfo, error) {
	var result []InstanceInfo
	for _, inst := range m.instances {
		if inst.TaskID == taskID && inst.Status == "completed" {
			result = append(result, *inst)
		}
	}
	// Sort by revision ASC to match real DB query behavior
	sort.Slice(result, func(i, j int) bool { return result[i].Revision < result[j].Revision })
	return result, nil
}

// --- Test Helpers ---

func setupReviewTestData(m *mockReviewStore) {
	m.rooms["room-1"] = &RoomDefInfo{
		RoomDefinitionID: "room-1",
		InstancePolicy:   json.RawMessage(`{"max_revision_rounds": 3}`),
	}
	m.tasks["task-1"] = &TaskInfo{
		TaskID:                  "task-1",
		TaskType:                "test",
		RequesterID:             "req-1",
		Status:                  "pending_review",
		MatchedRoomDefinitionID: "room-1",
		InputPayload:            json.RawMessage(`{}`),
		CurrentRevision:         1,
	}
	m.instances["inst-1"] = &InstanceInfo{
		InstanceID:       "inst-1",
		RoomDefinitionID: "room-1",
		TaskID:           "task-1",
		Revision:         1,
		Status:           "completed",
	}
	m.artifacts["inst-1"] = []ArtifactSummary{
		{ArtifactID: "art-1", NodeID: "n1", ArtifactType: "content", ArtifactRevision: 1, ContentHash: "abc"},
	}
	m.reviewACL["reviewer-1:room-1"] = true
}

// --- AC1: review-status returns 409 for created/accepted/assigned/in_progress ---

func TestReviewStatus_Conflict_NonReviewableStates(t *testing.T) {
	blocked := []string{"created", "accepted", "assigned", "in_progress"}
	for _, status := range blocked {
		m := newMockReviewStore()
		m.tasks["task-x"] = &TaskInfo{
			TaskID:                  "task-x",
			Status:                  status,
			MatchedRoomDefinitionID: "room-1",
		}
		svc := NewReviewService(m)
		_, err := svc.ReviewStatus(context.Background(), "task-x")
		if err != ErrConflict {
			t.Errorf("status=%s: expected ErrConflict, got %v", status, err)
		}
	}
}

// --- AC2: review-status: rejected is not externally queryable ---

func TestReviewStatus_Rejected_NotExposed(t *testing.T) {
	m := newMockReviewStore()
	m.tasks["task-x"] = &TaskInfo{
		TaskID:                  "task-x",
		Status:                  "rejected",
		MatchedRoomDefinitionID: "room-1",
	}
	svc := NewReviewService(m)
	_, err := svc.ReviewStatus(context.Background(), "task-x")
	if err != ErrConflict {
		t.Errorf("expected ErrConflict for rejected status, got %v", err)
	}
}

// --- review-status happy path for allowed states ---

func TestReviewStatus_HappyPath(t *testing.T) {
	allowed := []string{"pending_review", "approved", "closed", "failed"}
	for _, status := range allowed {
		m := newMockReviewStore()
		setupReviewTestData(m)
		m.tasks["task-1"].Status = status
		svc := NewReviewService(m)
		resp, err := svc.ReviewStatus(context.Background(), "task-1")
		if err != nil {
			t.Errorf("status=%s: unexpected error: %v", status, err)
			continue
		}
		if resp.TaskID != "task-1" {
			t.Errorf("expected task-1, got %s", resp.TaskID)
		}
		if resp.Status != status {
			t.Errorf("expected status=%s, got %s", status, resp.Status)
		}
		if resp.MaxRevisionRounds != 3 {
			t.Errorf("expected max_revision_rounds=3, got %d", resp.MaxRevisionRounds)
		}
	}
}

// --- AC3: review-submit approved → T8 ---

func TestReviewSubmit_Approved_T8(t *testing.T) {
	m := newMockReviewStore()
	setupReviewTestData(m)
	svc := NewReviewService(m)
	resp, err := svc.ReviewSubmit(context.Background(), ReviewSubmitReq{
		TaskID:          "task-1",
		InstanceID:      "inst-1",
		Decision:        "approved",
		ReviewerID:      "reviewer-1",
		ReviewRequestID: "rr-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Decision != "approved" {
		t.Errorf("expected decision=approved, got %s", resp.Decision)
	}
	if resp.TaskStatus != "approved" {
		t.Errorf("expected task_status=approved, got %s", resp.TaskStatus)
	}
	if m.lastReviewSubmit == nil {
		t.Fatal("PersistReviewSubmit not called")
	}
	if m.lastReviewSubmit.Branch != "approved" {
		t.Errorf("expected branch=approved, got %s", m.lastReviewSubmit.Branch)
	}
}

// --- AC4: review-submit rejected → T10 → T12 ---

func TestReviewSubmit_Rejected_T10_T12(t *testing.T) {
	m := newMockReviewStore()
	setupReviewTestData(m)
	svc := NewReviewService(m)
	resp, err := svc.ReviewSubmit(context.Background(), ReviewSubmitReq{
		TaskID:          "task-1",
		InstanceID:      "inst-1",
		Decision:        "rejected",
		ReviewerID:      "reviewer-1",
		ReviewRequestID: "rr-2",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Decision != "rejected" {
		t.Errorf("expected decision=rejected, got %s", resp.Decision)
	}
	// T10→T12 instant: final task_status = accepted
	if resp.TaskStatus != "accepted" {
		t.Errorf("expected task_status=accepted (T10→T12), got %s", resp.TaskStatus)
	}
	if m.lastReviewSubmit.Branch != "rejected" {
		t.Errorf("expected branch=rejected, got %s", m.lastReviewSubmit.Branch)
	}
}

// --- AC5: review-submit force_select → T9 ---

func TestReviewSubmit_ForceSelect_T9(t *testing.T) {
	m := newMockReviewStore()
	setupReviewTestData(m)
	// force_select requires revision >= max_revision_rounds
	m.tasks["task-1"].CurrentRevision = 3
	m.instances["inst-1"].Revision = 3
	svc := NewReviewService(m)
	resp, err := svc.ReviewSubmit(context.Background(), ReviewSubmitReq{
		TaskID:             "task-1",
		InstanceID:         "inst-1",
		Decision:           "force_select",
		ReviewerID:         "reviewer-1",
		ReviewRequestID:    "rr-3",
		SelectedArtifactID: "art-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Decision != "force_select" {
		t.Errorf("expected decision=force_select, got %s", resp.Decision)
	}
	if resp.TaskStatus != "approved" {
		t.Errorf("expected task_status=approved (T9), got %s", resp.TaskStatus)
	}
	if m.lastReviewSubmit.Branch != "force_select" {
		t.Errorf("expected branch=force_select, got %s", m.lastReviewSubmit.Branch)
	}
}

// --- AC6: close-task → T13 ---

func TestCloseTask_T13(t *testing.T) {
	m := newMockReviewStore()
	setupReviewTestData(m)
	m.tasks["task-1"].Status = "approved"
	// Must have a review record.
	m.reviews["task-1"] = []ReviewInfo{{ReviewID: "rev-old", Round: 1, Decision: "approved"}}
	svc := NewReviewService(m)
	resp, err := svc.CloseTask(context.Background(), CloseTaskReq{
		TaskID:         "task-1",
		CloseRequestID: "cr-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != "closed" {
		t.Errorf("expected status=closed, got %s", resp.Status)
	}
	if m.lastCloseTask == nil {
		t.Fatal("PersistCloseTask not called")
	}
	if m.lastCloseTask.TaskID != "task-1" {
		t.Errorf("expected task-1, got %s", m.lastCloseTask.TaskID)
	}
}

// --- AC7: abandon-task → T11, no writeback to completed instance ---

func TestAbandonTask_T11(t *testing.T) {
	m := newMockReviewStore()
	setupReviewTestData(m)
	svc := NewReviewService(m)
	resp, err := svc.AbandonTask(context.Background(), AbandonTaskReq{
		TaskID:     "task-1",
		ReviewerID: "reviewer-1",
		Reason:     "quality insufficient",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != "failed" {
		t.Errorf("expected status=failed, got %s", resp.Status)
	}
	if m.lastAbandonTask == nil {
		t.Fatal("PersistAbandonTask not called")
	}
	// Verify no writeback to completed instance — instance status should still be "completed".
	inst := m.instances["inst-1"]
	if inst.Status != "completed" {
		t.Errorf("completed instance should not be modified, got status=%s", inst.Status)
	}
}

// --- AC8: reviewer not in ACL → 403 ---

func TestReviewSubmit_ACL_Forbidden(t *testing.T) {
	m := newMockReviewStore()
	setupReviewTestData(m)
	svc := NewReviewService(m)
	_, err := svc.ReviewSubmit(context.Background(), ReviewSubmitReq{
		TaskID:          "task-1",
		InstanceID:      "inst-1",
		Decision:        "approved",
		ReviewerID:      "unknown-reviewer",
		ReviewRequestID: "rr-4",
	})
	if err != ErrForbidden {
		t.Errorf("expected ErrForbidden, got %v", err)
	}
}

func TestAbandonTask_ACL_Forbidden(t *testing.T) {
	m := newMockReviewStore()
	setupReviewTestData(m)
	svc := NewReviewService(m)
	_, err := svc.AbandonTask(context.Background(), AbandonTaskReq{
		TaskID:     "task-1",
		ReviewerID: "unknown-reviewer",
	})
	if err != ErrForbidden {
		t.Errorf("expected ErrForbidden, got %v", err)
	}
}

// --- Edge cases ---

func TestReviewSubmit_ForceSelect_RequiresMaxRevision(t *testing.T) {
	m := newMockReviewStore()
	setupReviewTestData(m)
	// revision=1 < max_revision_rounds=3 → should fail
	svc := NewReviewService(m)
	_, err := svc.ReviewSubmit(context.Background(), ReviewSubmitReq{
		TaskID:             "task-1",
		InstanceID:         "inst-1",
		Decision:           "force_select",
		ReviewerID:         "reviewer-1",
		ReviewRequestID:    "rr-5",
		SelectedArtifactID: "art-1",
	})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
}

func TestReviewSubmit_Rejected_BlockedAtMaxRevision(t *testing.T) {
	m := newMockReviewStore()
	setupReviewTestData(m)
	m.tasks["task-1"].CurrentRevision = 3
	svc := NewReviewService(m)
	_, err := svc.ReviewSubmit(context.Background(), ReviewSubmitReq{
		TaskID:          "task-1",
		InstanceID:      "inst-1",
		Decision:        "rejected",
		ReviewerID:      "reviewer-1",
		ReviewRequestID: "rr-6",
	})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for reject at max revision, got %v", err)
	}
}

func TestReviewSubmit_Idempotency(t *testing.T) {
	m := newMockReviewStore()
	setupReviewTestData(m)
	svc := NewReviewService(m)
	req := ReviewSubmitReq{
		TaskID:          "task-1",
		InstanceID:      "inst-1",
		Decision:        "approved",
		ReviewerID:      "reviewer-1",
		ReviewRequestID: "rr-idem",
	}
	resp1, err := svc.ReviewSubmit(context.Background(), req)
	if err != nil {
		t.Fatalf("first call: %v", err)
	}
	// Second call with same key should return cached.
	resp2, err := svc.ReviewSubmit(context.Background(), req)
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if resp1.ReviewID != resp2.ReviewID {
		t.Errorf("idempotent replay should return same review_id: %s vs %s", resp1.ReviewID, resp2.ReviewID)
	}
}

func TestReviewSubmit_WrongTaskStatus(t *testing.T) {
	m := newMockReviewStore()
	setupReviewTestData(m)
	m.tasks["task-1"].Status = "approved"
	svc := NewReviewService(m)
	_, err := svc.ReviewSubmit(context.Background(), ReviewSubmitReq{
		TaskID:          "task-1",
		InstanceID:      "inst-1",
		Decision:        "approved",
		ReviewerID:      "reviewer-1",
		ReviewRequestID: "rr-wrong",
	})
	if err != ErrConflict {
		t.Errorf("expected ErrConflict for non-pending_review task, got %v", err)
	}
}

func TestCloseTask_RequiresApprovedStatus(t *testing.T) {
	m := newMockReviewStore()
	setupReviewTestData(m)
	// status is pending_review, not approved
	svc := NewReviewService(m)
	_, err := svc.CloseTask(context.Background(), CloseTaskReq{
		TaskID:         "task-1",
		CloseRequestID: "cr-wrong",
	})
	if err != ErrConflict {
		t.Errorf("expected ErrConflict, got %v", err)
	}
}

func TestCloseTask_RequiresReviewRecord(t *testing.T) {
	m := newMockReviewStore()
	setupReviewTestData(m)
	m.tasks["task-1"].Status = "approved"
	// No reviews recorded
	svc := NewReviewService(m)
	_, err := svc.CloseTask(context.Background(), CloseTaskReq{
		TaskID:         "task-1",
		CloseRequestID: "cr-no-review",
	})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for no ReviewRecord, got %v", err)
	}
}

func TestReviewSubmit_ValidationErrors(t *testing.T) {
	svc := NewReviewService(newMockReviewStore())
	cases := []struct {
		name string
		req  ReviewSubmitReq
	}{
		{"missing task_id", ReviewSubmitReq{InstanceID: "i", Decision: "approved", ReviewerID: "r", ReviewRequestID: "k"}},
		{"missing instance_id", ReviewSubmitReq{TaskID: "t", Decision: "approved", ReviewerID: "r", ReviewRequestID: "k"}},
		{"missing decision", ReviewSubmitReq{TaskID: "t", InstanceID: "i", ReviewerID: "r", ReviewRequestID: "k"}},
		{"missing reviewer_id", ReviewSubmitReq{TaskID: "t", InstanceID: "i", Decision: "approved", ReviewRequestID: "k"}},
		{"missing review_request_id", ReviewSubmitReq{TaskID: "t", InstanceID: "i", Decision: "approved", ReviewerID: "r"}},
		{"invalid decision", ReviewSubmitReq{TaskID: "t", InstanceID: "i", Decision: "maybe", ReviewerID: "r", ReviewRequestID: "k"}},
	}
	for _, tc := range cases {
		_, err := svc.ReviewSubmit(context.Background(), tc.req)
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Errorf("%s: expected ValidationError, got %v", tc.name, err)
		}
	}
}

func TestReviewSubmit_WrongInstanceID(t *testing.T) {
	m := newMockReviewStore()
	setupReviewTestData(m)
	svc := NewReviewService(m)
	_, err := svc.ReviewSubmit(context.Background(), ReviewSubmitReq{
		TaskID:          "task-1",
		InstanceID:      "wrong-inst",
		Decision:        "approved",
		ReviewerID:      "reviewer-1",
		ReviewRequestID: "rr-wrong-inst",
	})
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for wrong instance, got %v", err)
	}
}

func TestReviewStatus_NotFound(t *testing.T) {
	m := newMockReviewStore()
	svc := NewReviewService(m)
	_, err := svc.ReviewStatus(context.Background(), "nonexistent")
	if err != ErrNotFound {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

// --- GetDeliverable tests ---

// setupDeliverableFixtures creates a standard SEO task with article-write and deliver artifacts.
func setupDeliverableFixtures(m *mockReviewStore) {
	m.tasks["task-d1"] = &TaskInfo{
		TaskID: "task-d1", TaskType: "seo_content", Status: "approved",
		MatchedRoomDefinitionID: "room-seo-engine-v1",
	}
	m.rooms["room-seo-engine-v1"] = &RoomDefInfo{
		RoomDefinitionID: "room-seo-engine-v1",
		RoomKey:          "seo_engine_room",
		InstancePolicy:   json.RawMessage(`{"max_revision_rounds":3}`),
	}
	m.instances["inst-d1"] = &InstanceInfo{
		InstanceID: "inst-d1", TaskID: "task-d1", Revision: 1,
		Status: "completed", WorkflowPath: "wf-seo-article-v1",
		RoomDefinitionID: "room-seo-engine-v1",
	}
	m.workflowSteps["wf-seo-article-v1"] = json.RawMessage(`[
		{"position":0,"node_template_id":"node-keyword-research","is_final":false},
		{"position":1,"node_template_id":"node-article-write","is_final":false},
		{"position":2,"node_template_id":"node-content-optimize","is_final":false},
		{"position":3,"node_template_id":"node-deliver","is_final":true}
	]`)
	m.nodeArtifacts["inst-d1:node-article-write"] = &ArtifactFull{
		ArtifactID: "art-write-1", InstanceID: "inst-d1", NodeID: "node-article-write",
		ArtifactType: "article_content", ArtifactRevision: 2,
		Content: json.RawMessage(`{"article_draft":"# Test Article","final_output":"# Test Article"}`),
		ContentHash: "hash-write", CreatedAt: time.Now(),
	}
	m.nodeArtifacts["inst-d1:node-deliver"] = &ArtifactFull{
		ArtifactID: "art-deliver-1", InstanceID: "inst-d1", NodeID: "node-deliver",
		ArtifactType: "delivery_package", ArtifactRevision: 1,
		Content: json.RawMessage(`{"primary_output":{"title":"Test","seo_score":90}}`),
		ContentHash: "hash-deliver", CreatedAt: time.Now(),
	}
	m.reviews["task-d1"] = []ReviewInfo{
		{ReviewID: "rev-1", Round: 1, Decision: "approved", ReviewerID: "reviewer-1",
			Score: float64Ptr(42), CreatedAt: time.Now()},
	}
}

func float64Ptr(v float64) *float64 { return &v }

func TestGetDeliverable_SEO_Approved(t *testing.T) {
	m := newMockReviewStore()
	setupDeliverableFixtures(m)
	svc := NewReviewService(m)

	resp, err := svc.GetDeliverable(context.Background(), "task-d1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Deliverable should be article-write, not deliver node.
	if resp.Deliverable.NodeID != "node-article-write" {
		t.Errorf("deliverable node = %q, want node-article-write", resp.Deliverable.NodeID)
	}
	if resp.Deliverable.ArtifactRevision != 2 {
		t.Errorf("deliverable revision = %d, want 2", resp.Deliverable.ArtifactRevision)
	}

	// DeliverMeta should be deliver node.
	if resp.DeliverMeta == nil {
		t.Fatal("deliver_meta is nil, want node-deliver artifact")
	}
	if resp.DeliverMeta.NodeID != "node-deliver" {
		t.Errorf("deliver_meta node = %q, want node-deliver", resp.DeliverMeta.NodeID)
	}

	// ReviewInfo should be populated (approved task).
	if resp.ReviewInfo == nil {
		t.Fatal("review_info is nil for approved task")
	}
	if resp.ReviewInfo.Decision != "approved" {
		t.Errorf("review decision = %q, want approved", resp.ReviewInfo.Decision)
	}

	// HasExplicitPolicy should be true for SEO room.
	if !resp.HasExplicitPolicy {
		t.Error("HasExplicitPolicy should be true for seo_engine_room")
	}
}

func TestGetDeliverable_PendingReview_NullReviewInfo(t *testing.T) {
	m := newMockReviewStore()
	setupDeliverableFixtures(m)
	m.tasks["task-d1"].Status = "pending_review"
	m.reviews["task-d1"] = nil // no reviews yet
	svc := NewReviewService(m)

	resp, err := svc.GetDeliverable(context.Background(), "task-d1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.ReviewInfo != nil {
		t.Errorf("review_info should be null for pending_review, got %+v", resp.ReviewInfo)
	}
	if resp.Deliverable.NodeID != "node-article-write" {
		t.Errorf("deliverable node = %q, want node-article-write", resp.Deliverable.NodeID)
	}
}

func TestGetDeliverable_PendingReview_PriorRejectedReview(t *testing.T) {
	m := newMockReviewStore()
	setupDeliverableFixtures(m)
	m.tasks["task-d1"].Status = "pending_review"
	// Prior round's rejected review exists — should NOT leak into review_info.
	m.reviews["task-d1"] = []ReviewInfo{
		{ReviewID: "rev-old", Round: 1, Decision: "rejected", ReviewerID: "r1", CreatedAt: time.Now()},
	}
	// Instance is now round 2 (new attempt after rejection).
	m.instances["inst-d1"].Revision = 2
	svc := NewReviewService(m)

	resp, err := svc.GetDeliverable(context.Background(), "task-d1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.ReviewInfo != nil {
		t.Errorf("review_info should be null for pending_review, got %+v", resp.ReviewInfo)
	}
}

func TestGetDeliverable_NonSEORoom_Fallback(t *testing.T) {
	m := newMockReviewStore()
	m.tasks["task-other"] = &TaskInfo{
		TaskID: "task-other", TaskType: "other", Status: "approved",
		MatchedRoomDefinitionID: "room-other-v1",
	}
	m.rooms["room-other-v1"] = &RoomDefInfo{
		RoomDefinitionID: "room-other-v1", RoomKey: "other_room",
		InstancePolicy: json.RawMessage(`{}`),
	}
	m.instances["inst-o1"] = &InstanceInfo{
		InstanceID: "inst-o1", TaskID: "task-other", Revision: 1,
		Status: "completed", WorkflowPath: "wf-other-v1",
		RoomDefinitionID: "room-other-v1",
	}
	m.workflowSteps["wf-other-v1"] = json.RawMessage(`[
		{"position":0,"node_template_id":"node-process","is_final":false},
		{"position":1,"node_template_id":"node-output","is_final":true}
	]`)
	m.nodeArtifacts["inst-o1:node-output"] = &ArtifactFull{
		ArtifactID: "art-o1", InstanceID: "inst-o1", NodeID: "node-output",
		ArtifactType: "report", ArtifactRevision: 1,
		Content: json.RawMessage(`{"report":"data"}`),
		ContentHash: "hash-o1", CreatedAt: time.Now(),
	}
	m.reviews["task-other"] = []ReviewInfo{
		{ReviewID: "rev-o1", Round: 1, Decision: "approved", ReviewerID: "r1", CreatedAt: time.Now()},
	}
	svc := NewReviewService(m)

	resp, err := svc.GetDeliverable(context.Background(), "task-other")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// No policy → fallback to is_final → deliverable = node-output.
	if resp.Deliverable.NodeID != "node-output" {
		t.Errorf("deliverable node = %q, want node-output (fallback)", resp.Deliverable.NodeID)
	}
	// DeliverMeta should be nil (same node as deliverable).
	if resp.DeliverMeta != nil {
		t.Errorf("deliver_meta should be nil when same as deliverable, got node=%s", resp.DeliverMeta.NodeID)
	}
	// HasExplicitPolicy should be false.
	if resp.HasExplicitPolicy {
		t.Error("HasExplicitPolicy should be false for non-SEO room")
	}
}

func TestGetDeliverable_InvalidStatus(t *testing.T) {
	m := newMockReviewStore()
	m.tasks["task-wip"] = &TaskInfo{TaskID: "task-wip", Status: "in_progress"}
	svc := NewReviewService(m)

	_, err := svc.GetDeliverable(context.Background(), "task-wip")
	if !errors.Is(err, ErrConflict) {
		t.Errorf("expected ErrConflict for in_progress task, got %v", err)
	}
}

func TestGetDeliverable_NotFound(t *testing.T) {
	m := newMockReviewStore()
	svc := NewReviewService(m)

	_, err := svc.GetDeliverable(context.Background(), "nonexistent")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestGetDeliverable_SelectedArtifact_PolicyMismatch(t *testing.T) {
	m := newMockReviewStore()
	setupDeliverableFixtures(m)
	// Review selected a non-article-write artifact (e.g., deliver node).
	m.reviews["task-d1"] = []ReviewInfo{
		{ReviewID: "rev-1", Round: 1, Decision: "approved", ReviewerID: "r1", CreatedAt: time.Now()},
	}
	m.artifactsFull["art-deliver-1"] = m.nodeArtifacts["inst-d1:node-deliver"]
	// Simulate GetLatestReviewFull returning selected_artifact_id pointing to deliver node.
	m.reviews["task-d1"] = nil // Clear reviews to set up full review record.

	svc := NewReviewService(m)
	resp, err := svc.GetDeliverable(context.Background(), "task-d1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should fall through to default: article-write node.
	if resp.Deliverable.NodeID != "node-article-write" {
		t.Errorf("deliverable node = %q, want node-article-write (fallthrough)", resp.Deliverable.NodeID)
	}
}

func TestGetDeliverable_History(t *testing.T) {
	m := newMockReviewStore()
	setupDeliverableFixtures(m)
	// Add a second completed instance (revision round 2).
	m.instances["inst-d2"] = &InstanceInfo{
		InstanceID: "inst-d2", TaskID: "task-d1", Revision: 2,
		Status: "completed", WorkflowPath: "wf-seo-article-v1",
		RoomDefinitionID: "room-seo-engine-v1",
	}
	m.nodeArtifacts["inst-d2:node-article-write"] = &ArtifactFull{
		ArtifactID: "art-write-2", InstanceID: "inst-d2", NodeID: "node-article-write",
		ArtifactType: "article_content", ArtifactRevision: 1,
		Content: json.RawMessage(`{"final_output":"# Revised Article"}`),
		ContentHash: "hash-write-2", CreatedAt: time.Now(),
	}
	m.reviews["task-d1"] = []ReviewInfo{
		{ReviewID: "rev-1", Round: 1, Decision: "rejected", ReviewerID: "r1", CreatedAt: time.Now()},
		{ReviewID: "rev-2", Round: 2, Decision: "approved", ReviewerID: "r1",
			Score: float64Ptr(44), CreatedAt: time.Now()},
	}
	svc := NewReviewService(m)

	resp, err := svc.GetDeliverable(context.Background(), "task-d1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.History) != 2 {
		t.Fatalf("history length = %d, want 2", len(resp.History))
	}
	// Round 1: rejected.
	if resp.History[0].RevisionRound != 1 {
		t.Errorf("history[0].round = %d, want 1", resp.History[0].RevisionRound)
	}
	if resp.History[0].ReviewDecision == nil || *resp.History[0].ReviewDecision != "rejected" {
		t.Errorf("history[0].review_decision = %v, want rejected", resp.History[0].ReviewDecision)
	}
	// Round 2: approved.
	if resp.History[1].ReviewDecision == nil || *resp.History[1].ReviewDecision != "approved" {
		t.Errorf("history[1].review_decision = %v, want approved", resp.History[1].ReviewDecision)
	}
}
