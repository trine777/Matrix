package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

type mockWebhookStore struct {
	inserted []InsertWebhookEventParams
	byTask   map[string][]WebhookEventItem
	bySHA    map[string][]WebhookEventItem
}

func newMockWebhookStore() *mockWebhookStore {
	return &mockWebhookStore{byTask: map[string][]WebhookEventItem{}, bySHA: map[string][]WebhookEventItem{}}
}

func (m *mockWebhookStore) InsertWebhookEvent(_ context.Context, p InsertWebhookEventParams) error {
	m.inserted = append(m.inserted, p)
	return nil
}

func (m *mockWebhookStore) ListWebhookEventsByTaskID(_ context.Context, taskID string) ([]WebhookEventItem, error) {
	return m.byTask[taskID], nil
}

func (m *mockWebhookStore) ListWebhookEventsByCommitSHA(_ context.Context, sha string) ([]WebhookEventItem, error) {
	return m.bySHA[sha], nil
}

func signHMAC(secret, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestVerifyGithubSignature_OK(t *testing.T) {
	svc := NewWebhookService(newMockWebhookStore(), "s3cr3t", nil)
	body := []byte(`{"hello":"world"}`)
	sig := signHMAC("s3cr3t", string(body))
	if err := svc.VerifyGithubSignature(body, sig); err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
}

func TestVerifyGithubSignature_BadSecret(t *testing.T) {
	svc := NewWebhookService(newMockWebhookStore(), "real", nil)
	body := []byte(`{}`)
	sig := signHMAC("wrong", string(body))
	if err := svc.VerifyGithubSignature(body, sig); err != ErrWebhookSignatureInvalid {
		t.Fatalf("expected ErrWebhookSignatureInvalid, got %v", err)
	}
}

func TestVerifyGithubSignature_MalformedHeader(t *testing.T) {
	svc := NewWebhookService(newMockWebhookStore(), "s3cr3t", nil)
	if err := svc.VerifyGithubSignature([]byte(`{}`), "garbage"); err != ErrWebhookSignatureInvalid {
		t.Fatalf("want invalid, got %v", err)
	}
}

func TestVerifyGithubSignature_SecretMissing(t *testing.T) {
	svc := NewWebhookService(newMockWebhookStore(), "", nil)
	if err := svc.VerifyGithubSignature([]byte(`{}`), "sha256=deadbeef"); err != ErrWebhookSecretMissing {
		t.Fatalf("want secret-missing, got %v", err)
	}
}

func TestHandleGithub_WorkflowRun_ExtractsFields(t *testing.T) {
	store := newMockWebhookStore()
	svc := NewWebhookService(store, "s3cr3t", func() string { return "whe-fixed" })
	body, _ := json.Marshal(map[string]any{
		"action": "completed",
		"workflow_run": map[string]any{
			"head_sha":   "deadbeefcafe",
			"conclusion": "success",
			"html_url":   "https://github.com/owner/repo/actions/runs/42",
		},
	})
	resp, err := svc.HandleGithub(context.Background(), GithubWebhookReq{
		RawBody:    body,
		EventType:  "workflow_run",
		DeliveryID: "d-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.CommitSHA != "deadbeefcafe" {
		t.Fatalf("commit_sha=%q", resp.CommitSHA)
	}
	if resp.Conclusion != "success" {
		t.Fatalf("conclusion=%q", resp.Conclusion)
	}
	if resp.TargetURL == "" {
		t.Fatal("target_url missing")
	}
	if len(store.inserted) != 1 {
		t.Fatalf("want 1 inserted, got %d", len(store.inserted))
	}
}

func TestHandleGithub_PullRequestMerge_UsesMergeSHA(t *testing.T) {
	svc := NewWebhookService(newMockWebhookStore(), "s3cr3t", nil)
	body, _ := json.Marshal(map[string]any{
		"action": "closed",
		"pull_request": map[string]any{
			"merge_commit_sha": "mergedsha1",
			"html_url":         "https://github.com/owner/repo/pull/1",
		},
	})
	resp, err := svc.HandleGithub(context.Background(), GithubWebhookReq{
		RawBody: body, EventType: "pull_request",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.CommitSHA != "mergedsha1" {
		t.Fatalf("commit_sha=%q", resp.CommitSHA)
	}
}

func TestHandleGithub_EmptyEventType_Rejected(t *testing.T) {
	svc := NewWebhookService(newMockWebhookStore(), "s3cr3t", nil)
	_, err := svc.HandleGithub(context.Background(), GithubWebhookReq{
		RawBody: []byte(`{}`),
	})
	if err == nil {
		t.Fatal("expected validation error")
	}
}
