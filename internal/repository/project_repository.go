package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"plain/api/internal/model"
)

// ProjectRepository persists user-owned Kanban projects in PostgreSQL.
type ProjectRepository struct {
	pool *pgxpool.Pool
}

// NewProjectRepository constructs a ProjectRepository backed by a pgx connection pool.
func NewProjectRepository(pool *pgxpool.Pool) *ProjectRepository {
	return &ProjectRepository{pool: pool}
}

// ListByOwner returns all projects owned by ownerID ordered by created_at ASC with task counts.
func (r *ProjectRepository) ListByOwner(ctx context.Context, ownerID string) ([]model.Project, error) {
	rows, err := r.pool.Query(
		ctx,
		`SELECT p.id, p.owner_id, p.name, COUNT(t.id)::int AS task_count, p.created_at
		 FROM projects p
		 LEFT JOIN tasks t ON t.project_id = p.id
		 WHERE p.owner_id = $1
		 GROUP BY p.id
		 ORDER BY p.created_at ASC`,
		ownerID,
	)
	if err != nil {
		return nil, fmt.Errorf("list projects by owner: %w", err)
	}
	defer rows.Close()

	projects := make([]model.Project, 0)
	for rows.Next() {
		var p model.Project
		if err := rows.Scan(&p.ID, &p.OwnerID, &p.Name, &p.TaskCount, &p.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan project row: %w", err)
		}
		projects = append(projects, p)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate project rows: %w", err)
	}

	return projects, nil
}

// Create inserts a new project for ownerID.
func (r *ProjectRepository) Create(ctx context.Context, ownerID, name string) (model.Project, error) {
	var p model.Project
	err := r.pool.QueryRow(
		ctx,
		`INSERT INTO projects (owner_id, name)
		 VALUES ($1, $2)
		 RETURNING id, owner_id, name, created_at`,
		ownerID,
		name,
	).Scan(&p.ID, &p.OwnerID, &p.Name, &p.CreatedAt)
	if err != nil {
		return model.Project{}, fmt.Errorf("insert project: %w", err)
	}

	p.TaskCount = 0
	return p, nil
}

// UpdateName renames a project owned by ownerID and returns the updated project with task_count.
func (r *ProjectRepository) UpdateName(
	ctx context.Context,
	projectID, ownerID, name string,
) (model.Project, error) {
	var p model.Project
	err := r.pool.QueryRow(
		ctx,
		`WITH updated AS (
			UPDATE projects
			SET name = $3
			WHERE id = $1 AND owner_id = $2
			RETURNING id, owner_id, name, created_at
		)
		SELECT u.id, u.owner_id, u.name, COUNT(t.id)::int AS task_count, u.created_at
		FROM updated u
		LEFT JOIN tasks t ON t.project_id = u.id
		GROUP BY u.id, u.owner_id, u.name, u.created_at`,
		projectID,
		ownerID,
		name,
	).Scan(&p.ID, &p.OwnerID, &p.Name, &p.TaskCount, &p.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return model.Project{}, model.ErrNotFound
		}
		return model.Project{}, fmt.Errorf("update project name: %w", err)
	}

	return p, nil
}

// Delete removes a project owned by ownerID (cascading to its tasks).
func (r *ProjectRepository) Delete(ctx context.Context, projectID, ownerID string) error {
	tag, err := r.pool.Exec(
		ctx,
		`DELETE FROM projects
		 WHERE id = $1 AND owner_id = $2`,
		projectID,
		ownerID,
	)
	if err != nil {
		return fmt.Errorf("delete project: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return model.ErrNotFound
	}
	return nil
}
