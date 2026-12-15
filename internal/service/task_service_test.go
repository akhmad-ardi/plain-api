package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"plain/api/internal/model"
	"plain/api/internal/service"
)

type mockTaskRepo struct {
	mock.Mock
}

func (m *mockTaskRepo) ListByProject(
	ctx context.Context,
	projectID, ownerID string,
) ([]model.Task, error) {
	args := m.Called(ctx, projectID, ownerID)
	return args.Get(0).([]model.Task), args.Error(1)
}

func (m *mockTaskRepo) Create(
	ctx context.Context,
	projectID, ownerID, title string,
	status model.TaskStatus,
	priority model.TaskPriority,
) (model.Task, error) {
	args := m.Called(ctx, projectID, ownerID, title, status, priority)
	return args.Get(0).(model.Task), args.Error(1)
}

func (m *mockTaskRepo) Update(
	ctx context.Context,
	taskID, ownerID string,
	title *string,
	priority *model.TaskPriority,
) (model.Task, error) {
	args := m.Called(ctx, taskID, ownerID, title, priority)
	return args.Get(0).(model.Task), args.Error(1)
}

func (m *mockTaskRepo) Delete(ctx context.Context, taskID, ownerID string) error {
	args := m.Called(ctx, taskID, ownerID)
	return args.Error(0)
}

func (m *mockTaskRepo) MoveTask(
	ctx context.Context,
	taskID, ownerID string,
	targetStatus model.TaskStatus,
	planFn func(moving model.Task, columnTasks []model.Task) (model.MovePlan, error),
) (model.Task, bool, error) {
	args := m.Called(ctx, taskID, ownerID, targetStatus, planFn)
	return args.Get(0).(model.Task), args.Bool(1), args.Error(2)
}

func TestTaskService_ListByProject(t *testing.T) {
	ownerID := "11111111-1111-4111-8111-111111111111"
	projectID := "22222222-2222-4222-8222-222222222222"
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("success and empty slice normalization", func(t *testing.T) {
		repo := &mockTaskRepo{}
		svc := service.NewTaskService(repo)

		repo.On("ListByProject", mock.Anything, projectID, ownerID).Return([]model.Task(nil), nil).Once()
		empty, err := svc.ListByProject(context.Background(), projectID, ownerID)
		require.NoError(t, err)
		require.NotNil(t, empty)
		require.Empty(t, empty)

		expected := []model.Task{{
			ID:        "33333333-3333-4333-8333-333333333331",
			ProjectID: projectID,
			Title:     "Tugas 1",
			Status:    model.TaskStatusTodo,
			Priority:  model.TaskPriorityHigh,
			Position:  1024,
			CreatedAt: now,
			UpdatedAt: now,
		}}
		repo.On("ListByProject", mock.Anything, projectID, ownerID).Return(expected, nil).Once()
		tasks, err := svc.ListByProject(context.Background(), projectID, ownerID)
		require.NoError(t, err)
		require.Equal(t, expected, tasks)
		repo.AssertExpectations(t)
	})

	t.Run("anti-IDOR 404 and DB error 500", func(t *testing.T) {
		repo := &mockTaskRepo{}
		svc := service.NewTaskService(repo)

		_, err := svc.ListByProject(context.Background(), "bad-uuid", ownerID)
		require.ErrorIs(t, err, model.ErrNotFound)

		repo.On("ListByProject", mock.Anything, projectID, ownerID).Return([]model.Task(nil), model.ErrNotFound).Once()
		_, err = svc.ListByProject(context.Background(), projectID, ownerID)
		require.ErrorIs(t, err, model.ErrNotFound)
		_, resp := model.MapError(err)
		require.Equal(t, "Proyek tidak ditemukan", resp.Error.Message)

		repo.On("ListByProject", mock.Anything, projectID, ownerID).Return([]model.Task(nil), errors.New("timeout")).Once()
		_, err = svc.ListByProject(context.Background(), projectID, ownerID)
		require.ErrorIs(t, err, model.ErrInternal)
	})
}

func TestTaskService_Create(t *testing.T) {
	ownerID := "11111111-1111-4111-8111-111111111111"
	projectID := "22222222-2222-4222-8222-222222222222"
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("applies default status todo and priority medium", func(t *testing.T) {
		repo := &mockTaskRepo{}
		svc := service.NewTaskService(repo)

		expected := model.Task{
			ID:        "33333333-3333-4333-8333-333333333339",
			ProjectID: projectID,
			Title:     "Tambahkan sensor keyboard",
			Status:    model.TaskStatusTodo,
			Priority:  model.TaskPriorityMedium,
			Position:  2048,
			CreatedAt: now,
			UpdatedAt: now,
		}
		repo.On(
			"Create",
			mock.Anything,
			projectID,
			ownerID,
			"Tambahkan sensor keyboard",
			model.TaskStatusTodo,
			model.TaskPriorityMedium,
		).Return(expected, nil).Once()

		task, err := svc.Create(context.Background(), projectID, ownerID, service.CreateTaskInput{
			Title: "  Tambahkan sensor keyboard  ",
		})
		require.NoError(t, err)
		require.Equal(t, expected, task)
		repo.AssertExpectations(t)
	})

	t.Run("validation errors and foreign project 404", func(t *testing.T) {
		repo := &mockTaskRepo{}
		svc := service.NewTaskService(repo)

		cases := []struct {
			input   service.CreateTaskInput
			wantMsg string
		}{
			{service.CreateTaskInput{Title: "   "}, "Judul tugas wajib diisi"},
			{service.CreateTaskInput{Title: strings.Repeat("a", 201)}, "Judul tugas maksimal 200 karakter"},
			{service.CreateTaskInput{Title: "Valid", Status: model.TaskStatus("archived")}, "Status tugas tidak valid"},
			{service.CreateTaskInput{Title: "Valid", Priority: model.TaskPriority("urgent")}, "Prioritas tugas tidak valid"},
		}
		for _, tc := range cases {
			_, err := svc.Create(context.Background(), projectID, ownerID, tc.input)
			require.ErrorIs(t, err, model.ErrValidation)
			_, resp := model.MapError(err)
			require.Equal(t, tc.wantMsg, resp.Error.Message)
		}

		repo.On("Create", mock.Anything, projectID, ownerID, "Valid", model.TaskStatusDoing, model.TaskPriorityHigh).
			Return(model.Task{}, model.ErrNotFound).Once()
		_, err := svc.Create(context.Background(), projectID, ownerID, service.CreateTaskInput{
			Title:    "Valid",
			Status:   model.TaskStatusDoing,
			Priority: model.TaskPriorityHigh,
		})
		require.ErrorIs(t, err, model.ErrNotFound)
	})
}

func TestTaskService_UpdateAndDelete(t *testing.T) {
	ownerID := "11111111-1111-4111-8111-111111111111"
	taskID := "33333333-3333-4333-8333-333333333339"
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("update requires at least one field and validates values", func(t *testing.T) {
		repo := &mockTaskRepo{}
		svc := service.NewTaskService(repo)

		_, err := svc.Update(context.Background(), taskID, ownerID, service.UpdateTaskInput{})
		require.ErrorIs(t, err, model.ErrValidation)
		_, resp := model.MapError(err)
		require.Equal(t, "Minimal satu bidang harus diubah", resp.Error.Message)

		emptyTitle := "   "
		_, err = svc.Update(context.Background(), taskID, ownerID, service.UpdateTaskInput{Title: &emptyTitle})
		require.ErrorIs(t, err, model.ErrValidation)

		badPriority := model.TaskPriority("urgent")
		_, err = svc.Update(context.Background(), taskID, ownerID, service.UpdateTaskInput{Priority: &badPriority})
		require.ErrorIs(t, err, model.ErrValidation)

		newTitle := "Judul diperbarui"
		newPriority := model.TaskPriorityHigh
		updated := model.Task{ID: taskID, Title: newTitle, Priority: newPriority, Status: model.TaskStatusTodo, Position: 1024, CreatedAt: now, UpdatedAt: now}
		repo.On("Update", mock.Anything, taskID, ownerID, &newTitle, &newPriority).Return(updated, nil).Once()

		res, err := svc.Update(context.Background(), taskID, ownerID, service.UpdateTaskInput{
			Title:    &newTitle,
			Priority: &newPriority,
		})
		require.NoError(t, err)
		require.Equal(t, updated, res)

		repo.On("Update", mock.Anything, taskID, ownerID, &newTitle, (*model.TaskPriority)(nil)).
			Return(model.Task{}, model.ErrNotFound).Once()
		_, err = svc.Update(context.Background(), taskID, ownerID, service.UpdateTaskInput{Title: &newTitle})
		require.ErrorIs(t, err, model.ErrNotFound)
		repo.AssertExpectations(t)
	})

	t.Run("delete success and anti-IDOR 404", func(t *testing.T) {
		repo := &mockTaskRepo{}
		svc := service.NewTaskService(repo)

		repo.On("Delete", mock.Anything, taskID, ownerID).Return(nil).Once()
		require.NoError(t, svc.Delete(context.Background(), taskID, ownerID))

		require.ErrorIs(t, svc.Delete(context.Background(), "bad-uuid", ownerID), model.ErrNotFound)

		repo.On("Delete", mock.Anything, taskID, ownerID).Return(model.ErrNotFound).Once()
		err := svc.Delete(context.Background(), taskID, ownerID)
		require.ErrorIs(t, err, model.ErrNotFound)
		_, resp := model.MapError(err)
		require.Equal(t, "Tugas tidak ditemukan", resp.Error.Message)
		repo.AssertExpectations(t)
	})
}

func TestTaskService_Move(t *testing.T) {
	ownerID := "11111111-1111-4111-8111-111111111111"
	taskID := "33333333-3333-4333-8333-333333333339"
	afterID := "33333333-3333-4333-8333-333333333332"
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("success delegates to repository and returns result", func(t *testing.T) {
		repo := &mockTaskRepo{}
		svc := service.NewTaskService(repo)

		moved := model.Task{
			ID:        taskID,
			Title:     "Kartu",
			Status:    model.TaskStatusDoing,
			Priority:  model.TaskPriorityHigh,
			Position:  2048,
			CreatedAt: now,
			UpdatedAt: now,
		}
		repo.On("MoveTask", mock.Anything, taskID, ownerID, model.TaskStatusDoing, mock.Anything).
			Run(func(args mock.Arguments) {
				planFn := args.Get(4).(func(model.Task, []model.Task) (model.MovePlan, error))
				plan, err := planFn(
					model.Task{ID: taskID},
					[]model.Task{{ID: afterID, Position: 1024}},
				)
				require.NoError(t, err)
				require.False(t, plan.Rebalanced)
				require.Equal(t, 2048.0, plan.NewPosition)
			}).
			Return(moved, false, nil).Once()

		res, err := svc.Move(context.Background(), taskID, ownerID, service.MoveTaskInput{
			Status:  model.TaskStatusDoing,
			AfterID: &afterID,
		})
		require.NoError(t, err)
		require.Equal(t, moved, res.Task)
		require.False(t, res.Rebalanced)
		repo.AssertExpectations(t)
	})

	t.Run("rejects invalid status, neighbor IDs, self-reference, and anti-IDOR 404", func(t *testing.T) {
		repo := &mockTaskRepo{}
		svc := service.NewTaskService(repo)

		_, err := svc.Move(context.Background(), taskID, ownerID, service.MoveTaskInput{Status: "invalid"})
		require.ErrorIs(t, err, model.ErrValidation)

		badNeighbor := "not-a-uuid"
		_, err = svc.Move(context.Background(), taskID, ownerID, service.MoveTaskInput{
			Status:  model.TaskStatusDoing,
			AfterID: &badNeighbor,
		})
		require.ErrorIs(t, err, model.ErrValidation)

		_, err = svc.Move(context.Background(), taskID, ownerID, service.MoveTaskInput{
			Status:   model.TaskStatusDoing,
			BeforeID: &taskID,
		})
		require.ErrorIs(t, err, model.ErrValidation)

		_, err = svc.Move(context.Background(), taskID, ownerID, service.MoveTaskInput{
			Status:   model.TaskStatusDoing,
			AfterID:  &afterID,
			BeforeID: &afterID,
		})
		require.ErrorIs(t, err, model.ErrValidation)

		_, err = svc.Move(context.Background(), "bad-task-id", ownerID, service.MoveTaskInput{
			Status: model.TaskStatusDoing,
		})
		require.ErrorIs(t, err, model.ErrNotFound)

		repo.On("MoveTask", mock.Anything, taskID, ownerID, model.TaskStatusDone, mock.Anything).
			Return(model.Task{}, false, model.ErrNotFound).Once()
		_, err = svc.Move(context.Background(), taskID, ownerID, service.MoveTaskInput{Status: model.TaskStatusDone})
		require.ErrorIs(t, err, model.ErrNotFound)

		repo.On("MoveTask", mock.Anything, taskID, ownerID, model.TaskStatusDone, mock.Anything).
			Return(model.Task{}, false, errors.New("tx failed")).Once()
		_, err = svc.Move(context.Background(), taskID, ownerID, service.MoveTaskInput{Status: model.TaskStatusDone})
		require.ErrorIs(t, err, model.ErrInternal)
		_, resp := model.MapError(err)
		require.Equal(t, "Tugas gagal dipindah. Coba lagi.", resp.Error.Message)
	})
}
