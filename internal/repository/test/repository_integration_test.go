package repository_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"plain/api/internal/config"
	"plain/api/internal/model"
	"plain/api/internal/repository"
	"plain/api/internal/service"
)

func setupPostgresPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping PostgreSQL integration test in -short mode")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pgContainer, err := postgres.Run(
		ctx,
		"postgres:16-alpine",
		postgres.WithDatabase("plain_test"),
		postgres.WithUsername("plain"),
		postgres.WithPassword("plain"),
		postgres.BasicWaitStrategies(),
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		termCtx, termCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer termCancel()
		require.NoError(t, pgContainer.Terminate(termCtx))
	})

	connStr, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)

	migrationsDir, err := filepath.Abs(filepath.Join("..", "..", "..", "migrations"))
	require.NoError(t, err)

	pgx5URL := "pgx5://" + strings.TrimPrefix(connStr, "postgres://")
	m, err := migrate.New("file://"+migrationsDir, pgx5URL)
	require.NoError(t, err)
	require.NoError(t, m.Up())

	srcErr, dbErr := m.Close()
	require.NoError(t, srcErr)
	require.NoError(t, dbErr)

	pool, err := config.NewDBPool(ctx, connStr)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	return pool
}

func TestRepository_IntegrationWithPostgres(t *testing.T) {
	pool := setupPostgresPool(t)
	ctx := context.Background()

	userRepo := repository.NewUserRepository(pool)
	projectRepo := repository.NewProjectRepository(pool)
	taskRepo := repository.NewTaskRepository(pool)

	now := time.Now().UTC().Truncate(time.Microsecond)

	t.Run("UserRepository register, conflict, refresh rotation, reuse detection, logout", func(t *testing.T) {
		tokenHash1 := service.HashRefreshToken("raw-token-1")
		u, err := userRepo.CreateUserWithRefreshToken(
			ctx,
			"repo-user@plain.app",
			"$argon2id$hash",
			tokenHash1,
			now.Add(7*24*time.Hour),
		)
		require.NoError(t, err)
		require.NotEmpty(t, u.ID)
		require.Equal(t, "repo-user@plain.app", u.Email)

		// Duplicate email must trigger UNIQUE constraint -> ErrConflict.
		_, err = userRepo.CreateUserWithRefreshToken(
			ctx,
			"repo-user@plain.app",
			"$argon2id$hash2",
			service.HashRefreshToken("raw-token-dup"),
			now.Add(7*24*time.Hour),
		)
		require.ErrorIs(t, err, model.ErrConflict)

		found, err := userRepo.FindUserByEmail(ctx, "repo-user@plain.app")
		require.NoError(t, err)
		require.Equal(t, u.ID, found.ID)

		_, err = userRepo.FindUserByEmail(ctx, "missing@plain.app")
		require.ErrorIs(t, err, model.ErrNotFound)

		// Rotate token 1 -> token 2.
		tokenHash2 := service.HashRefreshToken("raw-token-2")
		rotatedUser, err := userRepo.RotateRefreshToken(
			ctx,
			tokenHash1,
			tokenHash2,
			now.Add(7*24*time.Hour),
			now.Add(time.Minute),
		)
		require.NoError(t, err)
		require.Equal(t, u.ID, rotatedUser.ID)

		// Reusing revoked token 1 must fail and also revoke token 2.
		_, err = userRepo.RotateRefreshToken(
			ctx,
			tokenHash1,
			service.HashRefreshToken("raw-token-3"),
			now.Add(7*24*time.Hour),
			now.Add(2*time.Minute),
		)
		require.ErrorIs(t, err, model.ErrUnauthorized)

		_, err = userRepo.RotateRefreshToken(
			ctx,
			tokenHash2,
			service.HashRefreshToken("raw-token-4"),
			now.Add(7*24*time.Hour),
			now.Add(3*time.Minute),
		)
		require.ErrorIs(t, err, model.ErrUnauthorized)

		// Create new token on login and revoke idempotently on logout.
		loginHash := service.HashRefreshToken("login-token")
		require.NoError(t, userRepo.CreateRefreshToken(ctx, u.ID, loginHash, now.Add(7*24*time.Hour)))
		require.NoError(t, userRepo.RevokeRefreshToken(ctx, loginHash))
		require.NoError(t, userRepo.RevokeRefreshToken(ctx, loginHash))
	})

	t.Run("ProjectRepository CRUD, owner isolation, and ON DELETE CASCADE", func(t *testing.T) {
		ownerA, err := userRepo.CreateUserWithRefreshToken(
			ctx,
			"owner-a@plain.app",
			"$argon2id$hash",
			service.HashRefreshToken("owner-a-tok"),
			now.Add(7*24*time.Hour),
		)
		require.NoError(t, err)

		ownerB, err := userRepo.CreateUserWithRefreshToken(
			ctx,
			"owner-b@plain.app",
			"$argon2id$hash",
			service.HashRefreshToken("owner-b-tok"),
			now.Add(7*24*time.Hour),
		)
		require.NoError(t, err)

		p1, err := projectRepo.Create(ctx, ownerA.ID, "Proyek Pertama")
		require.NoError(t, err)
		p2, err := projectRepo.Create(ctx, ownerA.ID, "Proyek Kedua")
		require.NoError(t, err)

		_, err = taskRepo.Create(ctx, p1.ID, ownerA.ID, "Tugas Cascade", model.TaskStatusTodo, model.TaskPriorityHigh)
		require.NoError(t, err)

		// Owner B cannot see or mutate Owner A's project.
		_, err = projectRepo.UpdateName(ctx, p1.ID, ownerB.ID, "Hijack")
		require.ErrorIs(t, err, model.ErrNotFound)
		require.ErrorIs(t, projectRepo.Delete(ctx, p1.ID, ownerB.ID), model.ErrNotFound)

		list, err := projectRepo.ListByOwner(ctx, ownerA.ID)
		require.NoError(t, err)
		require.Len(t, list, 2)
		require.Equal(t, p1.ID, list[0].ID)
		require.Equal(t, 1, list[0].TaskCount)
		require.Equal(t, p2.ID, list[1].ID)
		require.Equal(t, 0, list[1].TaskCount)

		renamed, err := projectRepo.UpdateName(ctx, p1.ID, ownerA.ID, "Proyek Revisi")
		require.NoError(t, err)
		require.Equal(t, "Proyek Revisi", renamed.Name)
		require.Equal(t, 1, renamed.TaskCount)

		// Deleting project cascades to tasks table.
		require.NoError(t, projectRepo.Delete(ctx, p1.ID, ownerA.ID))
		var remainingTasks int
		require.NoError(t, pool.QueryRow(ctx, `SELECT COUNT(*) FROM tasks WHERE project_id = $1`, p1.ID).Scan(&remainingTasks))
		require.Equal(t, 0, remainingTasks)
	})

	t.Run("TaskRepository CRUD, transactional MoveTask, and real PostgreSQL rebalance", func(t *testing.T) {
		owner, err := userRepo.CreateUserWithRefreshToken(
			ctx,
			"task-owner@plain.app",
			"$argon2id$hash",
			service.HashRefreshToken("task-owner-tok"),
			now.Add(7*24*time.Hour),
		)
		require.NoError(t, err)

		proj, err := projectRepo.Create(ctx, owner.ID, "Papan Kanban")
		require.NoError(t, err)

		t1, err := taskRepo.Create(ctx, proj.ID, owner.ID, "Kartu A", model.TaskStatusTodo, model.TaskPriorityLow)
		require.NoError(t, err)
		require.Equal(t, 1024.0, t1.Position)

		t2, err := taskRepo.Create(ctx, proj.ID, owner.ID, "Kartu B", model.TaskStatusTodo, model.TaskPriorityMedium)
		require.NoError(t, err)
		require.Equal(t, 2048.0, t2.Position)

		t3, err := taskRepo.Create(ctx, proj.ID, owner.ID, "Kartu C", model.TaskStatusTodo, model.TaskPriorityHigh)
		require.NoError(t, err)
		require.Equal(t, 3072.0, t3.Position)

		// Update title & priority.
		newTitle := "Kartu C Diperbarui"
		newPrio := model.TaskPriorityLow
		updated, err := taskRepo.Update(ctx, t3.ID, owner.ID, &newTitle, &newPrio)
		require.NoError(t, err)
		require.Equal(t, newTitle, updated.Title)
		require.Equal(t, newPrio, updated.Priority)

		// Move t3 between t1 and t2 -> 1536, rebalanced=false.
		moved, rebalanced, err := taskRepo.MoveTask(
			ctx,
			t3.ID,
			owner.ID,
			model.TaskStatusTodo,
			func(moving model.Task, col []model.Task) (model.MovePlan, error) {
				return service.CalculateMovePosition(col, moving.ID, &t1.ID, &t2.ID)
			},
		)
		require.NoError(t, err)
		require.False(t, rebalanced)
		require.Equal(t, 1536.0, moved.Position)

		// Repeatedly insert between index 0 and index 1 in DB until rebalance triggers (< 1e-6).
		rebalanceTriggered := false
		for step := 0; step < 40; step++ {
			col, listErr := taskRepo.ListByProject(ctx, proj.ID, owner.ID)
			require.NoError(t, listErr)
			require.Len(t, col, 3)

			moverID := col[2].ID
			afterID := col[0].ID
			beforeID := col[1].ID

			_, didRebalance, moveErr := taskRepo.MoveTask(
				ctx,
				moverID,
				owner.ID,
				model.TaskStatusTodo,
				func(moving model.Task, columnTasks []model.Task) (model.MovePlan, error) {
					return service.CalculateMovePosition(columnTasks, moving.ID, &afterID, &beforeID)
				},
			)
			require.NoError(t, moveErr)
			if didRebalance {
				rebalanceTriggered = true
				break
			}
		}
		require.True(t, rebalanceTriggered, "expected DB rebalance within 40 halvings")

		rebalancedCol, err := taskRepo.ListByProject(ctx, proj.ID, owner.ID)
		require.NoError(t, err)
		require.Len(t, rebalancedCol, 3)
		require.Equal(t, 1024.0, rebalancedCol[0].Position)
		require.Equal(t, 2048.0, rebalancedCol[1].Position)
		require.Equal(t, 3072.0, rebalancedCol[2].Position)

		// Move one card to doing column and delete another.
		movedDoing, didRebalanceDoing, err := taskRepo.MoveTask(
			ctx,
			rebalancedCol[0].ID,
			owner.ID,
			model.TaskStatusDoing,
			func(moving model.Task, columnTasks []model.Task) (model.MovePlan, error) {
				return service.CalculateMovePosition(columnTasks, moving.ID, nil, nil)
			},
		)
		require.NoError(t, err)
		require.False(t, didRebalanceDoing)
		require.Equal(t, model.TaskStatusDoing, movedDoing.Status)
		require.Equal(t, 1024.0, movedDoing.Position)

		require.NoError(t, taskRepo.Delete(ctx, rebalancedCol[1].ID, owner.ID))
		require.ErrorIs(t, taskRepo.Delete(ctx, rebalancedCol[1].ID, owner.ID), model.ErrNotFound)
	})
}
