package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// WebhookEventItem is the public-facing projection of webhook_events.
type WebhookEventItem struct {
	EventID    string          `json:"event_id"`
	Source     string          `json:"source"`
	EventType  string          `json:"event_type"`
	DeliveryID string          `json:"delivery_id,omitempty"`
	CommitSHA  string          `json:"commit_sha,omitempty"`
	Action     string          `json:"action,omitempty"`
	Conclusion string          `json:"conclusion,omitempty"`
	TargetURL  string          `json:"target_url,omitempty"`
	Payload    json.RawMessage `json:"payload,omitempty"`
	ReceivedAt string          `json:"received_at"`
}

type InsertWebhookEventParams struct {
	EventID    string
	Source     string
	EventType  string
	DeliveryID string
	CommitSHA  string
	Action     string
	Conclusion string
	TargetURL  string
	Payload    json.RawMessage
}

type GithubWebhookReq struct {
	RawBody    []byte
	Signature  string
	DeliveryID string
	EventType  string
}

type WebhookStore interface {
	InsertWebhookEvent(ctx context.Context, p InsertWebhookEventParams) error
	ListWebhookEventsByTaskID(ctx context.Context, taskID string) ([]WebhookEventItem, error)
	ListWebhookEventsByCommitSHA(ctx context.Context, sha string) ([]WebhookEventItem, error)
}

var (
	ErrWebhookSignatureInvalid = errors.New("webhook signature invalid")
	ErrWebhookSecretMissing    = errors.New("webhook secret not configured")
)

type WebhookService struct {
	store        WebhookStore
	githubSecret []byte
	idGen        func() string
}

func NewWebhookService(store WebhookStore, githubSecret string, idGen func() string) *WebhookService {
	if idGen == nil {
		idGen = defaultEventIDGen
	}
	return &WebhookService{
		store:        store,
		githubSecret: []byte(githubSecret),
		idGen:        idGen,
	}
}

// VerifyGithubSignature validates `X-Hub-Signature-256: sha256=<hex>`.
// Constant-time HMAC-SHA256 compare.
func (s *WebhookService) VerifyGithubSignature(body []byte, header string) error {
	if len(s.githubSecret) == 0 {
		return ErrWebhookSecretMissing
	}
	const prefix = "sha256="
	if !strings.HasPrefix(header, prefix) {
		return ErrWebhookSignatureInvalid
	}
	got, err := hex.DecodeString(header[len(prefix):])
	if err != nil {
		return ErrWebhookSignatureInvalid
	}
	mac := hmac.New(sha256.New, s.githubSecret)
	mac.Write(body)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return ErrWebhookSignatureInvalid
	}
	return nil
}

// HandleGithub persists an already-verified event. Idempotent per delivery_id.
func (s *WebhookService) HandleGithub(ctx context.Context, req GithubWebhookReq) (*WebhookEventItem, error) {
	if req.EventType == "" {
		return nil, validationErr("event_type", "X-GitHub-Event header required")
	}
	if len(req.RawBody) == 0 {
		return nil, validationErr("body", "required")
	}

	action, commitSHA, conclusion, url := extractGithubFields(req.EventType, req.RawBody)

	params := InsertWebhookEventParams{
		EventID:    s.idGen(),
		Source:     "github",
		EventType:  req.EventType,
		DeliveryID: req.DeliveryID,
		CommitSHA:  commitSHA,
		Action:     action,
		Conclusion: conclusion,
		TargetURL:  url,
		Payload:    req.RawBody,
	}
	if err := s.store.InsertWebhookEvent(ctx, params); err != nil {
		return nil, err
	}
	slog.Info("webhook recorded",
		"source", "github",
		"event_type", req.EventType,
		"action", action,
		"conclusion", conclusion,
		"commit_sha", commitSHA,
		"delivery_id", req.DeliveryID,
	)
	return &WebhookEventItem{
		EventID:    params.EventID,
		Source:     params.Source,
		EventType:  params.EventType,
		DeliveryID: params.DeliveryID,
		CommitSHA:  params.CommitSHA,
		Action:     params.Action,
		Conclusion: params.Conclusion,
		TargetURL:  params.TargetURL,
		ReceivedAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (s *WebhookService) ListWebhookEventsByTask(ctx context.Context, taskID string) ([]WebhookEventItem, error) {
	if taskID == "" {
		return nil, validationErr("task_id", "required")
	}
	return s.store.ListWebhookEventsByTaskID(ctx, taskID)
}

func defaultEventIDGen() string {
	return fmt.Sprintf("whe-%x", time.Now().UnixNano())
}

// extractGithubFields pulls the few columns we index from GitHub event JSON.
func extractGithubFields(eventType string, body []byte) (action, commitSHA, conclusion, url string) {
	var probe struct {
		Action      string `json:"action"`
		WorkflowRun struct {
			HeadSHA    string `json:"head_sha"`
			Conclusion string `json:"conclusion"`
			HTMLURL    string `json:"html_url"`
		} `json:"workflow_run"`
		PullRequest struct {
			MergeCommitSHA string `json:"merge_commit_sha"`
			HeadSHA        string `json:"head_sha"`
			HTMLURL        string `json:"html_url"`
		} `json:"pull_request"`
		Deployment struct {
			SHA string `json:"sha"`
		} `json:"deployment"`
		DeploymentStatus struct {
			State     string `json:"state"`
			TargetURL string `json:"target_url"`
		} `json:"deployment_status"`
		HeadCommit struct {
			ID string `json:"id"`
		} `json:"head_commit"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		return "", "", "", ""
	}
	action = probe.Action
	switch eventType {
	case "workflow_run":
		commitSHA = probe.WorkflowRun.HeadSHA
		conclusion = probe.WorkflowRun.Conclusion
		url = probe.WorkflowRun.HTMLURL
	case "pull_request":
		if probe.PullRequest.MergeCommitSHA != "" {
			commitSHA = probe.PullRequest.MergeCommitSHA
		} else {
			commitSHA = probe.PullRequest.HeadSHA
		}
		url = probe.PullRequest.HTMLURL
	case "deployment_status":
		commitSHA = probe.Deployment.SHA
		conclusion = probe.DeploymentStatus.State
		url = probe.DeploymentStatus.TargetURL
	case "push":
		commitSHA = probe.HeadCommit.ID
	}
	return action, commitSHA, conclusion, url
}
