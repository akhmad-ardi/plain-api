package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"plain/api/internal/handler"
	"plain/api/internal/middleware"
	"plain/api/internal/model"
)

type mockProjectService struct {
	mock.Mock
}

func (m *mockProjectService) List(ctx context.Context, ownerID string) ([]model.Project, error) {
	args := m.Called(ctx, ownerID)
	return args.Get(0).([]model.Project), args.Error(1)
}

func (m *mockProjectService) Create(ctx context.Context, ownerID, name string) (model.Project, error) {
	args := m.Called(ctx, ownerID, name)
	return args.Get(0).(model.Project), args.Error(1)
}

func (m *mockProjectService) Rename(
	ctx context.Context,
	projectID, ownerID, name string,
) (model.Project, error) {
	args := m.Called(ctx, projectID, ownerID, name)
	return args.Get(0).(model.Project), args.Error(1)
}

func (m *mockProjectService) Delete(ctx context.Context, projectID, ownerID string) error {
	args := m.Called(ctx, projectID, ownerID)
	return args.Error(0)
}

func setupProjectRouter(svc handler.ProjectService, userID string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if userID != "" {
		r.Use(func(c *gin.Context) {
			c.Request = c.Request.WithContext(middleware.WithUserID(c.Request.Context(), userID))
			c.Next()
		})
	}

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	h := handler.NewProjectHandler(svc, logger)
	projects := r.Group("/api/v1/projects")
	{
		projects.GET("", h.List)
		projects.POST("", h.Create)
		projects.PATCH("/:id", h.Update)
		projects.DELETE("/:id", h.Delete)
	}
	return r
}

func TestProjectHandler_CRUD(t *testing.T) {
	ownerID := "11111111-1111-4111-8111-111111111111"
	projectID := "22222222-2222-4222-8222-222222222224"
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("GET /projects returns empty array when none", func(t *testing.T) {
		svc := &mockProjectService{}
		svc.On("List", mock.Anything, ownerID).Return([]model.Project{}, nil).Once()

		r := setupProjectRouter(svc, ownerID)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.JSONEq(t, `{"projects":[]}`, rec.Body.String())
		svc.AssertExpectations(t)
	})

	t.Run("POST /projects returns 201 Created", func(t *testing.T) {
		svc := &mockProjectService{}
		created := model.Project{ID: projectID, OwnerID: ownerID, Name: "Website Klien A", TaskCount: 0, CreatedAt: now}
		svc.On("Create", mock.Anything, ownerID, "Website Klien A").Return(created, nil).Once()

		r := setupProjectRouter(svc, ownerID)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/projects", bytes.NewBufferString(`{"name":"Website Klien A"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusCreated, rec.Code)
		var body struct {
			Project model.Project `json:"project"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.Equal(t, created, body.Project)
		svc.AssertExpectations(t)
	})

	t.Run("PATCH /projects/:id returns 200 and 404 for foreign resource", func(t *testing.T) {
		svc := &mockProjectService{}
		updated := model.Project{ID: projectID, OwnerID: ownerID, Name: "Revisi", TaskCount: 2, CreatedAt: now}
		svc.On("Rename", mock.Anything, projectID, ownerID, "Revisi").Return(updated, nil).Once()

		r := setupProjectRouter(svc, ownerID)
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/projects/"+projectID, bytes.NewBufferString(`{"name":"Revisi"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)

		svc.On("Rename", mock.Anything, projectID, ownerID, "Revisi").
			Return(model.Project{}, model.NewNotFoundError("Proyek tidak ditemukan")).Once()
		req404 := httptest.NewRequest(http.MethodPatch, "/api/v1/projects/"+projectID, bytes.NewBufferString(`{"name":"Revisi"}`))
		req404.Header.Set("Content-Type", "application/json")
		rec404 := httptest.NewRecorder()
		r.ServeHTTP(rec404, req404)
		require.Equal(t, http.StatusNotFound, rec404.Code)
		svc.AssertExpectations(t)
	})

	t.Run("DELETE /projects/:id returns 204 No Content", func(t *testing.T) {
		svc := &mockProjectService{}
		svc.On("Delete", mock.Anything, projectID, ownerID).Return(nil).Once()

		r := setupProjectRouter(svc, ownerID)
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/projects/"+projectID, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusNoContent, rec.Code)
		require.Empty(t, rec.Body.String())
		svc.AssertExpectations(t)
	})

	t.Run("returns 401 when user missing from context and 400 on bad JSON", func(t *testing.T) {
		rNoAuth := setupProjectRouter(&mockProjectService{}, "")
		rec := httptest.NewRecorder()
		rNoAuth.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil))
		require.Equal(t, http.StatusUnauthorized, rec.Code)

		r := setupProjectRouter(&mockProjectService{}, ownerID)
		reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/projects", bytes.NewBufferString(`{bad`))
		reqBad.Header.Set("Content-Type", "application/json")
		recBad := httptest.NewRecorder()
		r.ServeHTTP(recBad, reqBad)
		require.Equal(t, http.StatusBadRequest, recBad.Code)
	})
}
