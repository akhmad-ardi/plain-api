package handler

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"plain/api/internal/model"
)

// ProjectService defines the project management use cases invoked by ProjectHandler.
type ProjectService interface {
	List(ctx context.Context, ownerID string) ([]model.Project, error)
	Create(ctx context.Context, ownerID, name string) (model.Project, error)
	Rename(ctx context.Context, projectID, ownerID, name string) (model.Project, error)
	Delete(ctx context.Context, projectID, ownerID string) error
}

// ProjectHandler serves /api/v1/projects endpoints.
type ProjectHandler struct {
	svc    ProjectService
	logger *slog.Logger
}

// NewProjectHandler constructs a ProjectHandler.
func NewProjectHandler(svc ProjectService, logger *slog.Logger) *ProjectHandler {
	return &ProjectHandler{
		svc:    svc,
		logger: logger,
	}
}

type projectNameRequest struct {
	Name string `json:"name"`
}

// List handles GET /api/v1/projects.
func (h *ProjectHandler) List(c *gin.Context) {
	ownerID, ok := requireAuthenticatedUserID(c, h.logger)
	if !ok {
		return
	}

	projects, err := h.svc.List(c.Request.Context(), ownerID)
	if err != nil {
		writeError(c, h.logger, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"projects": projects})
}

// Create handles POST /api/v1/projects.
func (h *ProjectHandler) Create(c *gin.Context) {
	ownerID, ok := requireAuthenticatedUserID(c, h.logger)
	if !ok {
		return
	}

	var req projectNameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, h.logger, model.NewValidationError("Format permintaan tidak valid"))
		return
	}

	project, err := h.svc.Create(c.Request.Context(), ownerID, req.Name)
	if err != nil {
		writeError(c, h.logger, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{"project": project})
}

// Update handles PATCH /api/v1/projects/:id.
func (h *ProjectHandler) Update(c *gin.Context) {
	ownerID, ok := requireAuthenticatedUserID(c, h.logger)
	if !ok {
		return
	}

	var req projectNameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, h.logger, model.NewValidationError("Format permintaan tidak valid"))
		return
	}

	project, err := h.svc.Rename(c.Request.Context(), c.Param("id"), ownerID, req.Name)
	if err != nil {
		writeError(c, h.logger, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"project": project})
}

// Delete handles DELETE /api/v1/projects/:id.
func (h *ProjectHandler) Delete(c *gin.Context) {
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
