// Package tests — idempotency integration tests for all caller-provided key endpoints.
//
// Tests repeat (same key + same body → cached) and conflict (same key + different body → 422)
// for: enter-room, submit-artifact, finish-node, resume-instance, review-submit, close-task.
package tests

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/windborneos/matrix/internal/service"
)

// ─── enter-room ──────────────────────────────────────────────────────────────

func TestIdempotency_EnterRoom_Repeat(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	svc := service.NewPluginService(store)

	_, _ = svc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})

	req := service.EnterRoomReq{
		RoomDefinitionID:   "room-1",
		TaskID:             "task-1",
		AgentID:            "agent-1",
		EnterRoomRequestID: "er-idem-repeat",
	}

	resp1, err := svc.EnterRoom(ctx, req)
	assertNoErr(t, "enter-room-1", err)

	resp2, err := svc.EnterRoom(ctx, req)
	assertNoErr(t, "enter-room-repeat", err)

	if resp1.InstanceID != resp2.InstanceID {
		t.Errorf("repeat should return same instance_id: %s vs %s", resp1.InstanceID, resp2.InstanceID)
	}
	if resp1.SeatID != resp2.SeatID {
		t.Errorf("repeat should return same seat_id: %s vs %s", resp1.SeatID, resp2.SeatID)
	}
}

func TestIdempotency_EnterRoom_Conflict(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	svc := service.NewPluginService(store)

	_, _ = svc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})

	_, err := svc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID:   "room-1",
		TaskID:             "task-1",
		AgentID:            "agent-1",
		EnterRoomRequestID: "er-idem-conflict",
	})
	assertNoErr(t, "enter-room-first", err)

	// Same key, different body (different agent_id).
	_, err = svc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID:   "room-1",
		TaskID:             "task-1",
		AgentID:            "agent-2",
		EnterRoomRequestID: "er-idem-conflict",
	})
	var ve *service.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for conflict, got %v", err)
	}
}

// ─── submit-artifact ─────────────────────────────────────────────────────────

func TestIdempotency_SubmitArtifact_Repeat(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	svc := service.NewPluginService(store)

	_, _ = svc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})
	er, _ := svc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-sa-repeat",
	})

	req := service.SubmitArtifactReq{
		InstanceID: er.InstanceID, NodeID: "node-prod", ArtifactType: "content",
		Content: json.RawMessage(`{"title":"test"}`), SubmitRequestID: "sa-idem-repeat",
	}

	resp1, err := svc.SubmitArtifact(ctx, req)
	assertNoErr(t, "submit-1", err)

	resp2, err := svc.SubmitArtifact(ctx, req)
	assertNoErr(t, "submit-repeat", err)

	if resp1.ArtifactID != resp2.ArtifactID {
		t.Errorf("repeat should return same artifact_id: %s vs %s", resp1.ArtifactID, resp2.ArtifactID)
	}
}

func TestIdempotency_SubmitArtifact_Conflict(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	svc := service.NewPluginService(store)

	_, _ = svc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})
	er, _ := svc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-sa-conflict",
	})

	_, err := svc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: er.InstanceID, NodeID: "node-prod", ArtifactType: "content",
		Content: json.RawMessage(`{"title":"v1"}`), SubmitRequestID: "sa-idem-conflict",
	})
	assertNoErr(t, "submit-first", err)

	// Same key, different content.
	_, err = svc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: er.InstanceID, NodeID: "node-prod", ArtifactType: "content",
		Content: json.RawMessage(`{"title":"v2"}`), SubmitRequestID: "sa-idem-conflict",
	})
	var ve *service.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for conflict, got %v", err)
	}
}

// ─── finish-node ─────────────────────────────────────────────────────────────

func TestIdempotency_FinishNode_Repeat(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	svc := service.NewPluginService(store)

	_, _ = svc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})
	er, _ := svc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-fn-repeat",
	})
	_, _ = svc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: er.InstanceID, NodeID: "node-prod", ArtifactType: "content",
		Content: json.RawMessage(`{"title":"test"}`), SubmitRequestID: "sa-fn-repeat",
	})

	req := service.FinishNodeReq{
		InstanceID: er.InstanceID, FinishRequestID: "fn-idem-repeat",
	}

	resp1, err := svc.FinishNode(ctx, req)
	assertNoErr(t, "finish-1", err)

	resp2, err := svc.FinishNode(ctx, req)
	assertNoErr(t, "finish-repeat", err)

	if resp1.Result != resp2.Result {
		t.Errorf("repeat should return same result: %s vs %s", resp1.Result, resp2.Result)
	}
}

func TestIdempotency_FinishNode_Conflict(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	svc := service.NewPluginService(store)

	_, _ = svc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})
	er, _ := svc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-fn-conflict",
	})
	_, _ = svc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: er.InstanceID, NodeID: "node-prod", ArtifactType: "content",
		Content: json.RawMessage(`{"title":"test"}`), SubmitRequestID: "sa-fn-conflict",
	})

	_, err := svc.FinishNode(ctx, service.FinishNodeReq{
		InstanceID: er.InstanceID, FinishRequestID: "fn-idem-conflict",
	})
	assertNoErr(t, "finish-first", err)

	// Same key, different body (different instance_id).
	_, err = svc.FinishNode(ctx, service.FinishNodeReq{
		InstanceID: "other-instance", FinishRequestID: "fn-idem-conflict",
	})
	var ve *service.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for conflict, got %v", err)
	}
}

// ─── resume-instance ─────────────────────────────────────────────────────────

func TestIdempotency_ResumeInstance_Repeat(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	svc := service.NewPluginService(store)

	_, _ = svc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})
	er, _ := svc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-res-repeat",
	})

	// Simulate disconnect.
	store.instances[er.InstanceID].Status = "blocked"
	store.instances[er.InstanceID].Resumable = true
	for _, seat := range store.seats {
		if seat.InstanceID == er.InstanceID {
			seat.Status = "released"
		}
	}

	req := service.ResumeInstanceReq{
		InstanceID: er.InstanceID, AgentID: "agent-1", ResumeRequestID: "res-idem-repeat",
	}

	resp1, err := svc.ResumeInstance(ctx, req)
	assertNoErr(t, "resume-1", err)

	resp2, err := svc.ResumeInstance(ctx, req)
	assertNoErr(t, "resume-repeat", err)

	if resp1.SeatID != resp2.SeatID {
		t.Errorf("repeat should return same seat_id: %s vs %s", resp1.SeatID, resp2.SeatID)
	}
}

func TestIdempotency_ResumeInstance_Conflict(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	svc := service.NewPluginService(store)

	_, _ = svc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})
	er, _ := svc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-res-conflict",
	})

	store.instances[er.InstanceID].Status = "blocked"
	store.instances[er.InstanceID].Resumable = true
	for _, seat := range store.seats {
		if seat.InstanceID == er.InstanceID {
			seat.Status = "released"
		}
	}

	_, err := svc.ResumeInstance(ctx, service.ResumeInstanceReq{
		InstanceID: er.InstanceID, AgentID: "agent-1", ResumeRequestID: "res-idem-conflict",
	})
	assertNoErr(t, "resume-first", err)

	// Same key, different body (different agent_id).
	_, err = svc.ResumeInstance(ctx, service.ResumeInstanceReq{
		InstanceID: er.InstanceID, AgentID: "agent-2", ResumeRequestID: "res-idem-conflict",
	})
	var ve *service.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for conflict, got %v", err)
	}
}

// ─── close-task ──────────────────────────────────────────────────────────────

func TestIdempotency_CloseTask_Repeat(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	pluginSvc := service.NewPluginService(store)
	reviewSvc := service.NewReviewService(store)

	// Drive to approved.
	_, _ = pluginSvc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})
	er, _ := pluginSvc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-ct-repeat",
	})
	_, _ = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: er.InstanceID, NodeID: "node-prod", ArtifactType: "content",
		Content: json.RawMessage(`{"title":"x"}`), SubmitRequestID: "sa-ct-1",
	})
	_, _ = pluginSvc.FinishNode(ctx, service.FinishNodeReq{InstanceID: er.InstanceID, FinishRequestID: "fn-ct-1"})
	_, _ = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: er.InstanceID, NodeID: "node-val", ArtifactType: "content",
		Content: json.RawMessage(`{"result":"y"}`), SubmitRequestID: "sa-ct-2",
	})
	_, _ = pluginSvc.FinishNode(ctx, service.FinishNodeReq{InstanceID: er.InstanceID, FinishRequestID: "fn-ct-2"})
	store.artSummaries[er.InstanceID] = []service.ArtifactSummary{{ArtifactID: "art-ct"}}
	_, _ = reviewSvc.ReviewSubmit(ctx, service.ReviewSubmitReq{
		TaskID: "task-1", InstanceID: er.InstanceID, Decision: "approved",
		ReviewerID: "reviewer-1", ReviewRequestID: "rr-ct",
	})

	req := service.CloseTaskReq{TaskID: "task-1", CloseRequestID: "cr-idem-repeat"}

	resp1, err := reviewSvc.CloseTask(ctx, req)
	assertNoErr(t, "close-1", err)

	resp2, err := reviewSvc.CloseTask(ctx, req)
	assertNoErr(t, "close-repeat", err)

	if resp1.Status != resp2.Status {
		t.Errorf("repeat should return same status: %s vs %s", resp1.Status, resp2.Status)
	}
}

func TestIdempotency_CloseTask_Conflict(t *testing.T) {
	ctx := context.Background()
	store := newE2EStore()
	setupE2ERoom(store)
	pluginSvc := service.NewPluginService(store)
	reviewSvc := service.NewReviewService(store)

	// Drive to approved.
	_, _ = pluginSvc.RequestPlugin(ctx, service.RequestPluginReq{
		RoomDefinitionID: "room-1", AgentID: "agent-1", Credentials: "test",
	})
	er, _ := pluginSvc.EnterRoom(ctx, service.EnterRoomReq{
		RoomDefinitionID: "room-1", TaskID: "task-1", AgentID: "agent-1",
		EnterRoomRequestID: "er-ct-conflict",
	})
	_, _ = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: er.InstanceID, NodeID: "node-prod", ArtifactType: "content",
		Content: json.RawMessage(`{"title":"x"}`), SubmitRequestID: "sa-ct-c1",
	})
	_, _ = pluginSvc.FinishNode(ctx, service.FinishNodeReq{InstanceID: er.InstanceID, FinishRequestID: "fn-ct-c1"})
	_, _ = pluginSvc.SubmitArtifact(ctx, service.SubmitArtifactReq{
		InstanceID: er.InstanceID, NodeID: "node-val", ArtifactType: "content",
		Content: json.RawMessage(`{"result":"y"}`), SubmitRequestID: "sa-ct-c2",
	})
	_, _ = pluginSvc.FinishNode(ctx, service.FinishNodeReq{InstanceID: er.InstanceID, FinishRequestID: "fn-ct-c2"})
	store.artSummaries[er.InstanceID] = []service.ArtifactSummary{{ArtifactID: "art-ct-c"}}
	_, _ = reviewSvc.ReviewSubmit(ctx, service.ReviewSubmitReq{
		TaskID: "task-1", InstanceID: er.InstanceID, Decision: "approved",
		ReviewerID: "reviewer-1", ReviewRequestID: "rr-ct-c",
	})

	_, err := reviewSvc.CloseTask(ctx, service.CloseTaskReq{
		TaskID: "task-1", CloseRequestID: "cr-idem-conflict",
	})
	assertNoErr(t, "close-first", err)

	// Same key, different body (different task_id).
	_, err = reviewSvc.CloseTask(ctx, service.CloseTaskReq{
		TaskID: "task-other", CloseRequestID: "cr-idem-conflict",
	})
	var ve *service.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for conflict, got %v", err)
	}
}
