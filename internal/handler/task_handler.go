package handler

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"plain/api/internal/model"
	"plain/api/internal/service"
)

// TaskService defines the task management use cases invoked by TaskHandler.
type TaskService interface {
	ListByProject(ctx context.Context, projectID, ownerID string) ([]model.Task, error)
	Create(ctx context.Context, projectID, ownerID string, input service.CreateTaskInput) (model.Task, error)
	Update(ctx context.Context, taskID, ownerID string, input service.UpdateTaskInput) (model.Task, error)
	Delete(ctx context.Context, taskID, ownerID string) error
	Move(ctx context.Context, taskID, ownerID string, input service.MoveTaskInput) (service.MoveTaskResult, error)
}

// TaskHandler serves /api/v1/projects/:id/tasks and /api/v1/tasks/* endpoints.
type TaskHandler struct {
	svc    TaskService
	logger *slog.Logger
}

// NewTaskHandler constructs a TaskHandler.
func NewTaskHandler(svc TaskService, logger *slog.Logger) *TaskHandler {
	return &TaskHandler{
		svc:    svc,
		logger: logger,
	}
}

type createTaskRequest struct {
	Title    string             `json:"title"`
	Status   model.TaskStatus   `json:"status"`
	Priority model.TaskPriority `json:"priority"`
}

type updateTaskRequest struct {
	Title    *string             `json:"title"`
	Priority *model.TaskPriority `json:"priority"`
}

type moveTaskRequest struct {
	Status   model.TaskStatus `json:"status"`
	AfterID  *string          `json:"after_id"`
	BeforeID *string          `json:"before_id"`
}

// ListByProject handles GET /api/v1/projects/:id/tasks.
func (h *TaskHandler) ListByProject(c *gin.Context) {
	ownerID, ok := requireAuthenticatedUserID(c, h.logger)
	if !ok {
		return
	}

	tasks, err := h.svc.ListByProject(c.Request.Context(), c.Param("id"), ownerID)
	if err != nil {
		writeError(c, h.logger, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"tasks": tasks})
}

// Create handles POST /api/v1/projects/:id/tasks.
func (h *TaskHandler) Create(c *gin.Context) {
	ownerID, ok := requireAuthenticatedUserID(c, h.logger)
	if !ok {
		return
	}

	var req createTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, h.logger, model.NewValidationError("Format permintaan tidak valid"))
		return
	}

	task, err := h.svc.Create(c.Request.Context(), c.Param("id"), ownerID, service.CreateTaskInput{
		Title:    req.Title,
		Status:   req.Status,
		Priority: req.Priority,
	})
	if err != nil {
		writeError(c, h.logger, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{"task": task})
}

// Update handles PATCH /api/v1/tasks/:id.
func (h *TaskHandler) Update(c *gin.Context) {
	ownerID, ok := requireAuthenticatedUserID(c, h.logger)
	if !ok {
		return
	}

	var req updateTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, h.logger, model.NewValidationError("Format permintaan tidak valid"))
		return
	}

	task, err := h.svc.Update(c.Request.Context(), c.Param("id"), ownerID, service.UpdateTaskInput{
		Title:    req.Title,
		Priority: req.Priority,
	})
	if err != nil {
		writeError(c, h.logger, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"task": task})
}

// Delete handles DELETE /api/v1/tasks/:id.
func (h *TaskHandler) Delete(c *gin.Context) {
	ownerID, ok := requireAuthenticatedUserID(c, h.logger)
	if !ok {
		return
	}

	if err := h.svc.Delete(c.Request.Context(), c.Param("id"), ownerID); err != nil {
		writeError(c, h.logger, err)
		return
	}

	c.Status(http.StatusNoContent)
}

// Move handles POST /api/v1/tasks/:id/move.
func (h *TaskHandler) Move(c *gin.Context) {
	ownerID, ok := requireAuthenticatedUserID(c, h.logger)
	if !ok {
		return
	}

	var req moveTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, h.logger, model.NewValidationError("Format permintaan tidak valid"))
		return
	}

	res, err := h.svc.Move(c.Request.Context(), c.Param("id"), ownerID, service.MoveTaskInput{
		Status:   req.Status,
		AfterID:  req.AfterID,
		BeforeID: req.BeforeID,
	})
	if err != nil {
		writeError(c, h.logger, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"task":       res.Task,
		"rebalanced": res.Rebalanced,
	})
}
