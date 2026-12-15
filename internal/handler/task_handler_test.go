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
	"plain/api/internal/service"
)

type mockTaskService struct {
	mock.Mock
}

func (m *mockTaskService) ListByProject(
	ctx context.Context,
	projectID, ownerID string,
) ([]model.Task, error) {
	args := m.Called(ctx, projectID, ownerID)
	return args.Get(0).([]model.Task), args.Error(1)
}

func (m *mockTaskService) Create(
	ctx context.Context,
	projectID, ownerID string,
	input service.CreateTaskInput,
) (model.Task, error) {
	args := m.Called(ctx, projectID, ownerID, input)
	return args.Get(0).(model.Task), args.Error(1)
}

func (m *mockTaskService) Update(
	ctx context.Context,
	taskID, ownerID string,
	input service.UpdateTaskInput,
) (model.Task, error) {
	args := m.Called(ctx, taskID, ownerID, input)
	return args.Get(0).(model.Task), args.Error(1)
}

func (m *mockTaskService) Delete(ctx context.Context, taskID, ownerID string) error {
	args := m.Called(ctx, taskID, ownerID)
	return args.Error(0)
}

func (m *mockTaskService) Move(
	ctx context.Context,
	taskID, ownerID string,
	input service.MoveTaskInput,
) (service.MoveTaskResult, error) {
	args := m.Called(ctx, taskID, ownerID, input)
	return args.Get(0).(service.MoveTaskResult), args.Error(1)
}

func setupTaskRouter(svc handler.TaskService, userID string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if userID != "" {
		r.Use(func(c *gin.Context) {
			c.Request = c.Request.WithContext(middleware.WithUserID(c.Request.Context(), userID))
			c.Next()
		})
	}

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	h := handler.NewTaskHandler(svc, logger)
	v1 := r.Group("/api/v1")
	{
		v1.GET("/projects/:id/tasks", h.ListByProject)
		v1.POST("/projects/:id/tasks", h.Create)
		v1.PATCH("/tasks/:id", h.Update)
		v1.POST("/tasks/:id/move", h.Move)
		v1.DELETE("/tasks/:id", h.Delete)
	}
	return r
}

func TestTaskHandler_CRUD(t *testing.T) {
	ownerID := "11111111-1111-4111-8111-111111111111"
	projectID := "22222222-2222-4222-8222-222222222222"
	taskID := "33333333-3333-4333-8333-333333333339"
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("GET /projects/:id/tasks returns empty array", func(t *testing.T) {
		svc := &mockTaskService{}
		svc.On("ListByProject", mock.Anything, projectID, ownerID).Return([]model.Task{}, nil).Once()

		r := setupTaskRouter(svc, ownerID)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+projectID+"/tasks", nil))

		require.Equal(t, http.StatusOK, rec.Code)
		require.JSONEq(t, `{"tasks":[]}`, rec.Body.String())
		svc.AssertExpectations(t)
	})

	t.Run("POST /projects/:id/tasks returns 201 Created", func(t *testing.T) {
		svc := &mockTaskService{}
		created := model.Task{
			ID:        taskID,
			ProjectID: projectID,
			Title:     "Tambahkan sensor keyboard",
			Status:    model.TaskStatusTodo,
			Priority:  model.TaskPriorityMedium,
			Position:  1024,
			CreatedAt: now,
			UpdatedAt: now,
		}
		svc.On("Create", mock.Anything, projectID, ownerID, service.CreateTaskInput{
			Title: "Tambahkan sensor keyboard",
		}).Return(created, nil).Once()

		r := setupTaskRouter(svc, ownerID)
		req := httptest.NewRequest(
			http.MethodPost,
			"/api/v1/projects/"+projectID+"/tasks",
			bytes.NewBufferString(`{"title":"Tambahkan sensor keyboard"}`),
		)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusCreated, rec.Code)
		var body struct {
			Task model.Task `json:"task"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.Equal(t, created, body.Task)
		svc.AssertExpectations(t)
	})

	t.Run("PATCH /tasks/:id returns 200 OK and 404 on foreign task", func(t *testing.T) {
		svc := &mockTaskService{}
		newTitle := "Judul baru"
		newPriority := model.TaskPriorityHigh
		updated := model.Task{
			ID:        taskID,
			ProjectID: projectID,
			Title:     newTitle,
			Status:    model.TaskStatusTodo,
			Priority:  newPriority,
			Position:  1024,
			CreatedAt: now,
			UpdatedAt: now,
		}
		svc.On("Update", mock.Anything, taskID, ownerID, service.UpdateTaskInput{
			Title:    &newTitle,
			Priority: &newPriority,
		}).Return(updated, nil).Once()

		r := setupTaskRouter(svc, ownerID)
		req := httptest.NewRequest(
			http.MethodPatch,
			"/api/v1/tasks/"+taskID,
			bytes.NewBufferString(`{"title":"Judul baru","priority":"high"}`),
		)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)

		svc.On("Update", mock.Anything, taskID, ownerID, service.UpdateTaskInput{Title: &newTitle}).
			Return(model.Task{}, model.NewNotFoundError("Tugas tidak ditemukan")).Once()
		req404 := httptest.NewRequest(
			http.MethodPatch,
			"/api/v1/tasks/"+taskID,
			bytes.NewBufferString(`{"title":"Judul baru"}`),
		)
		req404.Header.Set("Content-Type", "application/json")
		rec404 := httptest.NewRecorder()
		r.ServeHTTP(rec404, req404)
		require.Equal(t, http.StatusNotFound, rec404.Code)
		svc.AssertExpectations(t)
	})

	t.Run("DELETE /tasks/:id returns 204 No Content", func(t *testing.T) {
		svc := &mockTaskService{}
		svc.On("Delete", mock.Anything, taskID, ownerID).Return(nil).Once()

		r := setupTaskRouter(svc, ownerID)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/tasks/"+taskID, nil))

		require.Equal(t, http.StatusNoContent, rec.Code)
		require.Empty(t, rec.Body.String())
		svc.AssertExpectations(t)
	})

	t.Run("returns 401 when unauthenticated and 400 on malformed JSON", func(t *testing.T) {
		rNoAuth := setupTaskRouter(&mockTaskService{}, "")
		rec := httptest.NewRecorder()
		rNoAuth.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+projectID+"/tasks", nil))
		require.Equal(t, http.StatusUnauthorized, rec.Code)

		r := setupTaskRouter(&mockTaskService{}, ownerID)
		reqBad := httptest.NewRequest(http.MethodPatch, "/api/v1/tasks/"+taskID, bytes.NewBufferString(`{bad`))
		reqBad.Header.Set("Content-Type", "application/json")
		recBad := httptest.NewRecorder()
		r.ServeHTTP(recBad, reqBad)
		require.Equal(t, http.StatusBadRequest, recBad.Code)
	})
}

func TestTaskHandler_Move(t *testing.T) {
	ownerID := "11111111-1111-4111-8111-111111111111"
	projectID := "22222222-2222-4222-8222-222222222222"
	taskID := "33333333-3333-4333-8333-333333333339"
	afterID := "33333333-3333-4333-8333-333333333332"
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("POST /tasks/:id/move returns 200 OK with rebalanced flag", func(t *testing.T) {
		svc := &mockTaskService{}
		moved := model.Task{
			ID:        taskID,
			ProjectID: projectID,
			Title:     "Kartu",
			Status:    model.TaskStatusDoing,
			Priority:  model.TaskPriorityHigh,
			Position:  2048,
			CreatedAt: now,
			UpdatedAt: now,
		}
		svc.On("Move", mock.Anything, taskID, ownerID, service.MoveTaskInput{
			Status:  model.TaskStatusDoing,
			AfterID: &afterID,
		}).Return(service.MoveTaskResult{Task: moved, Rebalanced: true}, nil).Once()

		r := setupTaskRouter(svc, ownerID)
		req := httptest.NewRequest(
			http.MethodPost,
			"/api/v1/tasks/"+taskID+"/move",
			bytes.NewBufferString(`{"status":"doing","after_id":"`+afterID+`","before_id":null}`),
		)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		var body struct {
			Task       model.Task `json:"task"`
			Rebalanced bool       `json:"rebalanced"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.Equal(t, moved, body.Task)
		require.True(t, body.Rebalanced)
		svc.AssertExpectations(t)
	})

	t.Run("returns 400 on bad JSON and 404 on foreign task", func(t *testing.T) {
		svc := &mockTaskService{}
		svc.On("Move", mock.Anything, taskID, ownerID, service.MoveTaskInput{Status: model.TaskStatusDone}).
			Return(service.MoveTaskResult{}, model.NewNotFoundError("Tugas tidak ditemukan")).Once()

		r := setupTaskRouter(svc, ownerID)
		reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/"+taskID+"/move", bytes.NewBufferString(`{bad`))
		reqBad.Header.Set("Content-Type", "application/json")
		recBad := httptest.NewRecorder()
		r.ServeHTTP(recBad, reqBad)
		require.Equal(t, http.StatusBadRequest, recBad.Code)

		req404 := httptest.NewRequest(
			http.MethodPost,
			"/api/v1/tasks/"+taskID+"/move",
			bytes.NewBufferString(`{"status":"done","after_id":null,"before_id":null}`),
		)
		req404.Header.Set("Content-Type", "application/json")
		rec404 := httptest.NewRecorder()
		r.ServeHTTP(rec404, req404)
		require.Equal(t, http.StatusNotFound, rec404.Code)
		svc.AssertExpectations(t)
	})
}
