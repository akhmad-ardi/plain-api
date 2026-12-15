package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"plain/api/internal/model"
)

const taskPositionStep = 1024.0

// TaskRepository persists Kanban tasks in PostgreSQL with strict project ownership checks.
type TaskRepository struct {
	pool *pgxpool.Pool
}

// NewTaskRepository constructs a TaskRepository backed by a pgx connection pool.
func NewTaskRepository(pool *pgxpool.Pool) *TaskRepository {
	return &TaskRepository{pool: pool}
}

// ListByProject returns all tasks in a project owned by ownerID, ordered by status and position ASC.
func (r *TaskRepository) ListByProject(
	ctx context.Context,
	projectID, ownerID string,
) ([]model.Task, error) {
	var existingID string
	err := r.pool.QueryRow(
		ctx,
		`SELECT id FROM projects WHERE id = $1 AND owner_id = $2`,
		projectID,
		ownerID,
	).Scan(&existingID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, model.ErrNotFound
		}
		return nil, fmt.Errorf("verify project ownership: %w", err)
	}

	rows, err := r.pool.Query(
		ctx,
		`SELECT id, project_id, title, status::text, priority::text, position, created_at, updated_at
		 FROM tasks
		 WHERE project_id = $1
		 ORDER BY status ASC, position ASC`,
		projectID,
	)
	if err != nil {
		return nil, fmt.Errorf("list tasks by project: %w", err)
	}
	defer rows.Close()

	tasks := make([]model.Task, 0)
	for rows.Next() {
		var t model.Task
		if err := rows.Scan(
			&t.ID,
			&t.ProjectID,
			&t.Title,
			&t.Status,
			&t.Priority,
			&t.Position,
			&t.CreatedAt,
			&t.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan task row: %w", err)
		}
		tasks = append(tasks, t)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate task rows: %w", err)
	}

	return tasks, nil
}

// Create appends a task to the target status column inside a project owned by ownerID.
func (r *TaskRepository) Create(
	ctx context.Context,
	projectID, ownerID, title string,
	status model.TaskStatus,
	priority model.TaskPriority,
) (model.Task, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return model.Task{}, fmt.Errorf("begin create task tx: %w", err)
	}
	defer rollbackQuietly(ctx, tx)

	var existingID string
	err = tx.QueryRow(
		ctx,
		`SELECT id FROM projects WHERE id = $1 AND owner_id = $2 FOR UPDATE`,
		projectID,
		ownerID,
	).Scan(&existingID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return model.Task{}, model.ErrNotFound
		}
		return model.Task{}, fmt.Errorf("lock project for task creation: %w", err)
	}

	var nextPos float64
	err = tx.QueryRow(
		ctx,
		`SELECT COALESCE(MAX(position), 0) + $3
		 FROM tasks
		 WHERE project_id = $1 AND status = $2::task_status`,
		projectID,
		string(status),
		taskPositionStep,
	).Scan(&nextPos)
	if err != nil {
		return model.Task{}, fmt.Errorf("compute next task position: %w", err)
	}

	var task model.Task
	err = tx.QueryRow(
		ctx,
		`INSERT INTO tasks (project_id, title, status, priority, position)
		 VALUES ($1, $2, $3::task_status, $4::task_priority, $5)
		 RETURNING id, project_id, title, status::text, priority::text, position, created_at, updated_at`,
		projectID,
		title,
		string(status),
		string(priority),
		nextPos,
	).Scan(
		&task.ID,
		&task.ProjectID,
		&task.Title,
		&task.Status,
		&task.Priority,
		&task.Position,
		&task.CreatedAt,
		&task.UpdatedAt,
	)
	if err != nil {
		return model.Task{}, fmt.Errorf("insert task: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return model.Task{}, fmt.Errorf("commit create task tx: %w", err)
	}

	return task, nil
}

// Update modifies the title and/or priority of a task whose project belongs to ownerID.
func (r *TaskRepository) Update(
	ctx context.Context,
	taskID, ownerID string,
	title *string,
	priority *model.TaskPriority,
) (model.Task, error) {
	var priorityStr *string
	if priority != nil {
		val := string(*priority)
		priorityStr = &val
	}

	var task model.Task
	err := r.pool.QueryRow(
		ctx,
		`UPDATE tasks AS t
		 SET title = COALESCE($3, t.title),
		     priority = COALESCE($4::task_priority, t.priority),
		     updated_at = now()
		 FROM projects AS p
		 WHERE t.id = $1 AND t.project_id = p.id AND p.owner_id = $2
		 RETURNING t.id, t.project_id, t.title, t.status::text, t.priority::text, t.position, t.created_at, t.updated_at`,
		taskID,
		ownerID,
		title,
		priorityStr,
	).Scan(
		&task.ID,
		&task.ProjectID,
		&task.Title,
		&task.Status,
		&task.Priority,
		&task.Position,
		&task.CreatedAt,
		&task.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return model.Task{}, model.ErrNotFound
		}
		return model.Task{}, fmt.Errorf("update task: %w", err)
	}

	return task, nil
}

// Delete removes a task whose project belongs to ownerID.
func (r *TaskRepository) Delete(ctx context.Context, taskID, ownerID string) error {
	tag, err := r.pool.Exec(
		ctx,
		`DELETE FROM tasks AS t
		 USING projects AS p
		 WHERE t.id = $1 AND t.project_id = p.id AND p.owner_id = $2`,
		taskID,
		ownerID,
	)
	if err != nil {
		return fmt.Errorf("delete task: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return model.ErrNotFound
	}
	return nil
}
