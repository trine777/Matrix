package tests

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/windborneos/matrix/internal/service"
)

// Invariant tests verify cross-cutting structural constraints from contracts.md.

// ─── Terminal states have no exit ─────────────────────────────────────────────

func TestInvariant_ClosedTask_NoOperations(t *testing.T) {
	store := newE2EStore()
	setupE2ERoom(store)
	store.tasks["task-closed"] = &service.TaskInfo{
		TaskID: "task-closed", Status: "closed", MatchedRoomDefinitionID: "room-1",
	}

	reviewSvc := service.NewReviewService(store)

	// close on closed → conflict
	_, err := reviewSvc.CloseTask(context.Background(), service.CloseTaskReq{
		TaskID: "task-closed", CloseRequestID: "cr-inv",
	})
	if err != service.ErrConflict {
		t.Errorf("close on closed: expected ErrConflict, got %v", err)
	}

	// abandon on closed → conflict
	_, err = reviewSvc.AbandonTask(context.Background(), service.AbandonTaskReq{
		TaskID: "task-closed", ReviewerID: "reviewer-1",
	})
	if err != service.ErrConflict {
		t.Errorf("abandon on closed: expected ErrConflict, got %v", err)
	}

	// review-submit on closed → conflict
	_, err = reviewSvc.ReviewSubmit(context.Background(), service.ReviewSubmitReq{
		TaskID: "task-closed", InstanceID: "x", Decision: "approved",
		ReviewerID: "reviewer-1", ReviewRequestID: "rr-inv",
	})
	if err != service.ErrConflict {
		t.Errorf("review on closed: expected ErrConflict, got %v", err)
	}
}

func TestInvariant_FailedTask_NoOperations(t *testing.T) {
	store := newE2EStore()
	setupE2ERoom(store)
	store.tasks["task-failed"] = &service.TaskInfo{
		TaskID: "task-failed", Status: "failed", MatchedRoomDefinitionID: "room-1",
	}

	reviewSvc := service.NewReviewService(store)

	_, err := reviewSvc.CloseTask(context.Background(), service.CloseTaskReq{
		TaskID: "task-failed", CloseRequestID: "cr-inv2",
	})
	if err != service.ErrConflict {
		t.Errorf("close on failed: expected ErrConflict, got %v", err)
	}
}

// ─── Review only in pending_review ────────────────────────────────────────────

func TestInvariant_ReviewSubmit_OnlyPendingReview(t *testing.T) {
	nonReviewable := []string{"created", "accepted", "assigned", "in_progress", "approved", "closed", "failed"}
	for _, status := range nonReviewable {
		store := newE2EStore()
		setupE2ERoom(store)
		store.tasks["task-1"].Status = status
		svc := service.NewReviewService(store)
		_, err := svc.ReviewSubmit(context.Background(), service.ReviewSubmitReq{
			TaskID: "task-1", InstanceID: "i", Decision: "approved",
			ReviewerID: "reviewer-1", ReviewRequestID: "rr-inv-" + status,
		})
		if err != service.ErrConflict {
			t.Errorf("status=%s: expected ErrConflict, got %v", status, err)
		}
	}
}

// ─── Abandon only in pending_review ───────────────────────────────────────────

func TestInvariant_AbandonTask_OnlyPendingReview(t *testing.T) {
	nonAbandable := []string{"created", "accepted", "assigned", "in_progress", "approved", "closed", "failed"}
	for _, status := range nonAbandable {
		store := newE2EStore()
		setupE2ERoom(store)
		store.tasks["task-1"].Status = status
		svc := service.NewReviewService(store)
		_, err := svc.AbandonTask(context.Background(), service.AbandonTaskReq{
			TaskID: "task-1", ReviewerID: "reviewer-1",
		})
		if err != service.ErrConflict {
			t.Errorf("status=%s: expected ErrConflict, got %v", status, err)
		}
	}
}

// ─── Close requires approved + ReviewRecord ───────────────────────────────────

func TestInvariant_CloseTask_RequiresReviewRecord(t *testing.T) {
	store := newE2EStore()
	setupE2ERoom(store)
	store.tasks["task-1"].Status = "approved"
	store.instances["inst-1"] = &service.InstanceInfo{
		InstanceID: "inst-1", TaskID: "task-1", RoomDefinitionID: "room-1",
		Status: "completed", Revision: 1,
	}
	// No reviews → should fail.
	svc := service.NewReviewService(store)
	_, err := svc.CloseTask(context.Background(), service.CloseTaskReq{
		TaskID: "task-1", CloseRequestID: "cr-noreview",
	})
	var ve *service.ValidationError
	if ve == nil && err == nil {
		t.Fatal("expected error when no ReviewRecord exists")
	}
	if err == nil {
		t.Fatal("expected error when no ReviewRecord exists")
	}
}

// ─── Seat exclusivity: resume requires blocked + resumable ────────────────────

func TestInvariant_ResumeInstance_OnlyBlocked(t *testing.T) {
	store := newE2EStore()
	setupE2ERoom(store)
	store.verifiedAgents["agent-1:room-1"] = true
	store.instances["inst-x"] = &service.InstanceInfo{
		InstanceID: "inst-x", RoomDefinitionID: "room-1", TaskID: "task-1",
		Status: "running", Resumable: false,
	}
	svc := service.NewPluginService(store)
	_, err := svc.ResumeInstance(context.Background(), service.ResumeInstanceReq{
		InstanceID: "inst-x", AgentID: "agent-1", ResumeRequestID: "res-inv",
	})
	if err != service.ErrConflict {
		t.Errorf("resume on running: expected ErrConflict, got %v", err)
	}
}

func TestInvariant_ResumeInstance_RequiresResumable(t *testing.T) {
	store := newE2EStore()
	setupE2ERoom(store)
	store.verifiedAgents["agent-1:room-1"] = true
	store.instances["inst-x"] = &service.InstanceInfo{
		InstanceID: "inst-x", RoomDefinitionID: "room-1", TaskID: "task-1",
		Status: "blocked", Resumable: false,
	}
	svc := service.NewPluginService(store)
	_, err := svc.ResumeInstance(context.Background(), service.ResumeInstanceReq{
		InstanceID: "inst-x", AgentID: "agent-1", ResumeRequestID: "res-inv2",
	})
	if err != service.ErrConflict {
		t.Errorf("resume on non-resumable blocked: expected ErrConflict, got %v", err)
	}
}

// ─── Auth closure: enter-room requires prior request-plugin ───────────────────

func TestInvariant_EnterRoom_RequiresRequestPlugin(t *testing.T) {
	store := newE2EStore()
	setupE2ERoom(store)
	// Agent is in auth_registry but has NOT called request-plugin → not in verifiedAgents.
	svc := service.NewPluginService(store)
	_, err := svc.EnterRoom(context.Background(), service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-no-rp",
	})
	if err != service.ErrForbidden {
		t.Errorf("enter-room without request-plugin: expected ErrForbidden, got %v", err)
	}
}

// ─── Revision bounded: force_select requires revision ≥ max_revision_rounds ──

func TestInvariant_ForceSelect_RequiresMaxRevision(t *testing.T) {
	store := newE2EStore()
	setupE2ERoom(store)
	store.tasks["task-1"].Status = "pending_review"
	store.tasks["task-1"].CurrentRevision = 1 // < max_revision_rounds=3
	store.instances["inst-1"] = &service.InstanceInfo{
		InstanceID: "inst-1", TaskID: "task-1", RoomDefinitionID: "room-1",
		Status: "completed", Revision: 1,
	}
	svc := service.NewReviewService(store)
	_, err := svc.ReviewSubmit(context.Background(), service.ReviewSubmitReq{
		TaskID: "task-1", InstanceID: "inst-1", Decision: "force_select",
		ReviewerID: "reviewer-1", ReviewRequestID: "rr-fs-inv",
		SelectedArtifactID: "art-1",
	})
	var ve *service.ValidationError
	if ve == nil && err == nil {
		t.Fatal("force_select at revision < max should fail")
	}
}

// ─── Retry bounded: gate failure at max_retries → fail ────────────────────────

func TestInvariant_RetryBounded(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	pluginSvc := service.NewPluginService(store)

	_, _ = pluginSvc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})
	er, _ := pluginSvc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-rb",
	})
	instID := er.InstanceID

	// Exhaust retries (max_retries=2 from cell retry_policy).
	for i := 0; i < 3; i++ {
		_, _ = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
			InstanceID: instID, NodeID: "node-prod", ArtifactType: "content",
			Content:         json.RawMessage(`{"body":"bad"}`),
			SubmitRequestID: "sa-rb-" + string(rune('a'+i)),
		})
		fn, err := pluginSvc.FinishNode(ctx, service.FinishNodeReq{
			InstanceID: instID, FinishRequestID: "fn-rb-" + string(rune('a'+i)),
		})
		assertNoErr(t, "finish-node-retry-bounded", err)

		if i < 2 {
			if fn.Result != "retry" {
				t.Fatalf("attempt %d: expected retry, got %s", i, fn.Result)
			}
		} else {
			// At max_retries, should fail.
			if fn.Result != "failed" {
				t.Fatalf("attempt %d: expected failed at max_retries, got %s", i, fn.Result)
			}
		}
	}
}

// ─── Artifact submit: only to current node ────────────────────────────────────

func TestInvariant_SubmitArtifact_OnlyCurrentNode(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	pluginSvc := service.NewPluginService(store)

	_, _ = pluginSvc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})
	er, _ := pluginSvc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-cn",
	})

	// Submit to wrong node (current is node-prod, submitting to node-val)
	_, err := pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: er.InstanceID, NodeID: "node-val", ArtifactType: "content",
		Content: json.RawMessage(`{"x":1}`), SubmitRequestID: "sa-wrong-node",
	})
	var ve *service.ValidationError
	if ve == nil && err == nil {
		t.Fatal("submit to non-current node should fail")
	}
	if err == nil {
		t.Fatal("submit to non-current node should fail")
	}
}
