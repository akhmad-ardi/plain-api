package service

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"plain/api/internal/lib"
	"plain/api/internal/model"
)

const (
	maxTaskTitleLen     = 200
	taskNotFoundMessage = "Tugas tidak ditemukan"
)

// TaskRepository defines persistence operations required by TaskService.
type TaskRepository interface {
	ListByProject(ctx context.Context, projectID, ownerID string) ([]model.Task, error)
	Create(
		ctx context.Context,
		projectID, ownerID, title string,
		status model.TaskStatus,
		priority model.TaskPriority,
	) (model.Task, error)
	Update(
		ctx context.Context,
		taskID, ownerID string,
		title *string,
		priority *model.TaskPriority,
	) (model.Task, error)
	Delete(ctx context.Context, taskID, ownerID string) error
	MoveTask(
		ctx context.Context,
		taskID, ownerID string,
		targetStatus model.TaskStatus,
		planFn func(moving model.Task, columnTasks []model.Task) (model.MovePlan, error),
	) (model.Task, bool, error)
}

// MoveTaskInput carries the target column and neighbor IDs for moving a task.
type MoveTaskInput struct {
	Status   model.TaskStatus
	AfterID  *string
	BeforeID *string
}

// MoveTaskResult captures the moved task and whether a column rebalance occurred.
type MoveTaskResult struct {
	Task       model.Task
	Rebalanced bool
}

// CreateTaskInput carries the fields accepted when creating a task.
type CreateTaskInput struct {
	Title    string
	Status   model.TaskStatus
	Priority model.TaskPriority
}

// UpdateTaskInput carries optional fields accepted when updating a task.
type UpdateTaskInput struct {
	Title    *string
	Priority *model.TaskPriority
}

// TaskService implements task CRUD rules and ownership verification.
type TaskService struct {
	repo TaskRepository
}

// NewTaskService constructs a TaskService backed by repo.
func NewTaskService(repo TaskRepository) *TaskService {
	return &TaskService{repo: repo}
}

// ListByProject returns all tasks for projectID when owned by ownerID.
func (s *TaskService) ListByProject(
	ctx context.Context,
	projectID, ownerID string,
) ([]model.Task, error) {
	if _, err := uuid.Parse(ownerID); err != nil {
		return nil, model.NewUnauthorizedError("Sesi tidak valid. Silakan masuk kembali.")
	}

	if _, err := uuid.Parse(projectID); err != nil {
		return nil, model.NewNotFoundError(projectNotFoundMessage)
	}

	tasks, err := s.repo.ListByProject(ctx, projectID, ownerID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, model.NewNotFoundError(projectNotFoundMessage)
		}
		return nil, model.NewInternalError("Gagal memuat daftar tugas. Coba lagi.", err)
	}

	if tasks == nil {
		tasks = []model.Task{}
	}
	return tasks, nil
}

// Create validates input, applies defaults, and appends a task to projectID.
func (s *TaskService) Create(
	ctx context.Context,
	projectID, ownerID string,
	input CreateTaskInput,
) (model.Task, error) {
	if _, err := uuid.Parse(ownerID); err != nil {
		return model.Task{}, model.NewUnauthorizedError("Sesi tidak valid. Silakan masuk kembali.")
	}

	normalizedTitle, err := validateTaskTitle(input.Title)
	if err != nil {
		return model.Task{}, err
	}

	status := input.Status
	if status == "" {
		status = model.TaskStatusTodo
	} else if !status.IsValid() {
		return model.Task{}, model.NewValidationError("Status tugas tidak valid")
	}

	priority := input.Priority
	if priority == "" {
		priority = model.TaskPriorityMedium
	} else if !priority.IsValid() {
		return model.Task{}, model.NewValidationError("Prioritas tugas tidak valid")
	}

	if _, err := uuid.Parse(projectID); err != nil {
		return model.Task{}, model.NewNotFoundError(projectNotFoundMessage)
	}

	task, err := s.repo.Create(ctx, projectID, ownerID, normalizedTitle, status, priority)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return model.Task{}, model.NewNotFoundError(projectNotFoundMessage)
		}
		return model.Task{}, model.NewInternalError("Gagal menambahkan tugas. Coba lagi.", err)
	}

	return task, nil
}

// Update validates and applies title and/or priority changes to a task owned by ownerID.
func (s *TaskService) Update(
	ctx context.Context,
	taskID, ownerID string,
	input UpdateTaskInput,
) (model.Task, error) {
	if _, err := uuid.Parse(ownerID); err != nil {
		return model.Task{}, model.NewUnauthorizedError("Sesi tidak valid. Silakan masuk kembali.")
	}

	if input.Title == nil && input.Priority == nil {
		return model.Task{}, model.NewValidationError("Minimal satu bidang harus diubah")
	}

	var normalizedTitle *string
	if input.Title != nil {
		trimmed, err := validateTaskTitle(*input.Title)
		if err != nil {
			return model.Task{}, err
		}
		normalizedTitle = &trimmed
	}

	if input.Priority != nil && !input.Priority.IsValid() {
		return model.Task{}, model.NewValidationError("Prioritas tugas tidak valid")
	}

	if _, err := uuid.Parse(taskID); err != nil {
		return model.Task{}, model.NewNotFoundError(taskNotFoundMessage)
	}

	task, err := s.repo.Update(ctx, taskID, ownerID, normalizedTitle, input.Priority)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return model.Task{}, model.NewNotFoundError(taskNotFoundMessage)
		}
		return model.Task{}, model.NewInternalError("Gagal memperbarui tugas. Coba lagi.", err)
	}

	return task, nil
}

// Delete removes a task owned by ownerID.
func (s *TaskService) Delete(ctx context.Context, taskID, ownerID string) error {
	if _, err := uuid.Parse(ownerID); err != nil {
		return model.NewUnauthorizedError("Sesi tidak valid. Silakan masuk kembali.")
	}

	if _, err := uuid.Parse(taskID); err != nil {
		return model.NewNotFoundError(taskNotFoundMessage)
	}

	if err := s.repo.Delete(ctx, taskID, ownerID); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return model.NewNotFoundError(taskNotFoundMessage)
		}
		return model.NewInternalError("Gagal menghapus tugas. Coba lagi.", err)
	}

	return nil
}

// Move relocates a task across columns or within a column, computing its fractional position transactionally.
func (s *TaskService) Move(
	ctx context.Context,
	taskID, ownerID string,
	input MoveTaskInput,
) (MoveTaskResult, error) {
	if _, err := uuid.Parse(ownerID); err != nil {
		return MoveTaskResult{}, model.NewUnauthorizedError("Sesi tidak valid. Silakan masuk kembali.")
	}

	if !input.Status.IsValid() {
		return MoveTaskResult{}, model.NewValidationError("Status tugas tidak valid")
	}

	parsedTaskID, err := uuid.Parse(taskID)
	if err != nil {
		return MoveTaskResult{}, model.NewNotFoundError(taskNotFoundMessage)
	}
	canonicalTaskID := parsedTaskID.String()

	afterID, err := parseNeighborUUID(input.AfterID, canonicalTaskID)
	if err != nil {
		return MoveTaskResult{}, err
	}
	beforeID, err := parseNeighborUUID(input.BeforeID, canonicalTaskID)
	if err != nil {
		return MoveTaskResult{}, err
	}
	if afterID != nil && beforeID != nil && *afterID == *beforeID {
		return MoveTaskResult{}, model.NewValidationError(lib.InvalidMoveMessage)
	}

	task, rebalanced, err := s.repo.MoveTask(
		ctx,
		canonicalTaskID,
		ownerID,
		input.Status,
		func(moving model.Task, columnTasks []model.Task) (model.MovePlan, error) {
			return lib.CalculateMovePosition(columnTasks, moving.ID, afterID, beforeID)
		},
	)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return MoveTaskResult{}, model.NewNotFoundError(taskNotFoundMessage)
		}
		if errors.Is(err, model.ErrValidation) {
			return MoveTaskResult{}, err
		}
		return MoveTaskResult{}, model.NewInternalError("Tugas gagal dipindah. Coba lagi.", err)
	}

	return MoveTaskResult{
		Task:       task,
		Rebalanced: rebalanced,
	}, nil
}

func parseNeighborUUID(raw *string, movingTaskID string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	parsed, err := uuid.Parse(strings.TrimSpace(*raw))
	if err != nil {
		return nil, model.NewValidationError(lib.InvalidMoveMessage)
	}
	val := parsed.String()
	if val == movingTaskID {
		return nil, model.NewValidationError(lib.InvalidMoveMessage)
	}
	return &val, nil
}

func validateTaskTitle(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", model.NewValidationError("Judul tugas wajib diisi")
	}
	if utf8.RuneCountInString(trimmed) > maxTaskTitleLen {
		return "", model.NewValidationError("Judul tugas maksimal 200 karakter")
	}
	return trimmed, nil
}
