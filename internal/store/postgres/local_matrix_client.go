package pgstore

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/windborneos/matrix/internal/service"
)

// LocalMatrixClient implements service.MatrixClient by directly querying
// the shared PostgreSQL database. Used in embedded/split-db deployment modes.
type LocalMatrixClient struct {
	pool Pool
	repo *Repository
}

// NewLocalMatrixClient creates a LocalMatrixClient.
func NewLocalMatrixClient(pool Pool, repo *Repository) *LocalMatrixClient {
	return &LocalMatrixClient{pool: pool, repo: repo}
}

func (c *LocalMatrixClient) GetRoomDefinition(ctx context.Context, roomDefID string) (*service.RoomDefBrief, error) {
	q := c.repo.Queries()
	row, err := q.GetRoomDefinition(ctx, roomDefID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, service.ErrAreaNotFound
		}
		return nil, err
	}
	var ownerID string
	if row.OwnerID.Valid {
		ownerID = row.OwnerID.String
	}
	return &service.RoomDefBrief{
		RoomDefinitionID: row.RoomDefinitionID,
		RoomKey:          row.RoomKey,
		OwnerID:          ownerID,
	}, nil
}

func (c *LocalMatrixClient) GetArtifact(ctx context.Context, artifactID string) (*service.AreaArtifactInfo, error) {
	q := c.repo.Queries()
	row, err := q.GetArtifact(ctx, artifactID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, service.ErrAreaNotFound
		}
		return nil, err
	}
	info := &service.AreaArtifactInfo{
		ArtifactID: row.ArtifactID,
		InstanceID: row.InstanceID,
		OutputType: row.OutputType,
		Content:    row.Content,
		NodeID:     row.NodeID,
		Revision:   int(row.ArtifactRevision),
	}
	// Best-effort: resolve task_id, task_type, and executor fields from instance.
	if row.InstanceID != "" {
		var taskID, taskType string
		var exec, execMode pgtype.Text
		_ = c.pool.QueryRow(ctx,
			`SELECT t.task_id, t.task_type, t.executor, t.executor_mode
			 FROM room_instances ri JOIN tasks t ON t.task_id = ri.task_id
			 WHERE ri.instance_id = $1`,
			row.InstanceID).Scan(&taskID, &taskType, &exec, &execMode)
		info.TaskID = taskID
		info.TaskType = taskType
		info.TaskExecutor = exec.String
		info.TaskExecutorMode = execMode.String
	}
	return info, nil
}

func (c *LocalMatrixClient) GetTaskTypeByInstance(ctx context.Context, instanceID string) (string, error) {
	var taskType string
	err := c.pool.QueryRow(ctx,
		`SELECT t.task_type FROM room_instances ri JOIN tasks t ON t.task_id = ri.task_id WHERE ri.instance_id = $1`,
		instanceID).Scan(&taskType)
	if err != nil {
		if err == pgx.ErrNoRows {
			return "", service.ErrAreaNotFound
		}
		return "", err
	}
	return taskType, nil
}

func (c *LocalMatrixClient) ResolveArtifactRoomKey(ctx context.Context, artifactID string) (string, error) {
	const query = `
		SELECT rd.room_key
		FROM artifacts a
		JOIN room_instances ri ON ri.instance_id = a.instance_id
		JOIN room_definitions rd ON rd.room_definition_id = ri.room_definition_id
		WHERE a.artifact_id = $1
	`
	var roomKey string
	err := c.pool.QueryRow(ctx, query, artifactID).Scan(&roomKey)
	if err != nil {
		if err == pgx.ErrNoRows {
			return "", service.ErrAreaNotFound
		}
		return "", err
	}
	return roomKey, nil
}

func (c *LocalMatrixClient) CreateAndAcceptTask(ctx context.Context, p service.CreateFlowTaskParams) (string, error) {
	tx, err := c.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)

	taskID := genID("task-")
	idemKey := service.DeterministicIdemKey(p.FlowID, p.SourceArtifactID)

	payloadBytes, err := json.Marshal(p.InputPayload)
	if err != nil {
		return "", fmt.Errorf("marshal input_payload: %w", err)
	}

	q := NewQueriesFromTx(tx)

	// Create task.
	_, err = q.CreateTask(ctx, CreateTaskParams{
		TaskID:           taskID,
		TaskType:         p.TaskType,
		RequesterID:      "area-flow",
		IdempotencyKey:   idemKey,
		InputPayload:     payloadBytes,
		RequestedRoomKey: optText(p.RequestedRoomKey),
		Executor:         optText(p.Executor),
		ExecutorMode:     optText(p.ExecutorMode),
		Dispatch:         pgtype.Text{}, // flow-created tasks default to poll
	})
	if err != nil {
		// Idempotency key collision — task already exists, return existing task_id.
		if isUniqueViolation(err) {
			existing, lookupErr := q.GetTaskByIdempotencyKey(ctx, idemKey)
			if lookupErr != nil {
				return "", fmt.Errorf("idempotency lookup: %w", lookupErr)
			}
			return existing.TaskID, nil
		}
		return "", fmt.Errorf("create task: %w", err)
	}

	// Accept task (status created → accepted + set matched_room_definition_id).
	_, err = q.UpdateTaskStatus(ctx, UpdateTaskStatusParams{
		TaskID: taskID,
		Status: TaskStatusAccepted,
	})
	if err != nil {
		return "", fmt.Errorf("accept task: %w", err)
	}

	_, err = q.SetMatchedRoomDefinition(ctx, SetMatchedRoomDefinitionParams{
		TaskID:                  taskID,
		MatchedRoomDefinitionID: optText(p.RoomDefinitionID),
	})
	if err != nil {
		return "", fmt.Errorf("set matched room: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return taskID, nil
}

func (c *LocalMatrixClient) GetRoomAcceptedTaskTypes(ctx context.Context, roomDefID string) ([]string, error) {
	q := c.repo.Queries()
	row, err := q.GetRoomDefinition(ctx, roomDefID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, service.ErrAreaNotFound
		}
		return nil, err
	}
	return row.AcceptedTaskTypes, nil
}
