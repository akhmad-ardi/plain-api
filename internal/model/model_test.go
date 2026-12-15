package model_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"plain/api/internal/model"
)

func TestDomainModels_JSONContract(t *testing.T) {
	now := time.Date(2026, 12, 12, 8, 30, 0, 0, time.UTC)

	t.Run("User omits PasswordHash", func(t *testing.T) {
		user := model.User{
			ID:           "11111111-1111-4111-8111-111111111111",
			Email:        "ardi@plain.app",
			PasswordHash: "$argon2id$secret-hash",
			CreatedAt:    now,
		}

		raw, err := json.Marshal(user)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "secret-hash")
		require.NotContains(t, string(raw), "password_hash")

		var decoded map[string]any
		require.NoError(t, json.Unmarshal(raw, &decoded))
		require.Equal(t, map[string]any{
			"id":         "11111111-1111-4111-8111-111111111111",
			"email":      "ardi@plain.app",
			"created_at": "2026-12-12T08:30:00Z",
		}, decoded)
	})

	t.Run("RefreshToken omits TokenHash", func(t *testing.T) {
		token := model.RefreshToken{
			ID:        "99999999-9999-4999-8999-999999999999",
			UserID:    "11111111-1111-4111-8111-111111111111",
			TokenHash: "sha256-sensitive-digest",
			ExpiresAt: now.Add(7 * 24 * time.Hour),
		}

		raw, err := json.Marshal(token)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "sha256-sensitive-digest")
		require.NotContains(t, string(raw), "token_hash")
	})

	t.Run("Project matches API contract fields", func(t *testing.T) {
		project := model.Project{
			ID:        "22222222-2222-4222-8222-222222222222",
			OwnerID:   "11111111-1111-4111-8111-111111111111",
			Name:      "Peluncuran Beta",
			TaskCount: 11,
			CreatedAt: now,
		}

		raw, err := json.Marshal(project)
		require.NoError(t, err)

		var decoded map[string]any
		require.NoError(t, json.Unmarshal(raw, &decoded))
		require.Equal(t, map[string]any{
			"id":         "22222222-2222-4222-8222-222222222222",
			"owner_id":   "11111111-1111-4111-8111-111111111111",
			"name":       "Peluncuran Beta",
			"task_count": float64(11),
			"created_at": "2026-12-12T08:30:00Z",
		}, decoded)
	})

	t.Run("Task matches API contract fields", func(t *testing.T) {
		task := model.Task{
			ID:        "33333333-3333-4333-8333-333333333333",
			ProjectID: "22222222-2222-4222-8222-222222222222",
			Title:     "Susun struktur folder",
			Status:    model.TaskStatusDoing,
			Priority:  model.TaskPriorityMedium,
			Position:  1024,
			CreatedAt: now,
			UpdatedAt: now,
		}

		raw, err := json.Marshal(task)
		require.NoError(t, err)

		var decoded map[string]any
		require.NoError(t, json.Unmarshal(raw, &decoded))
		require.Equal(t, map[string]any{
			"id":         "33333333-3333-4333-8333-333333333333",
			"project_id": "22222222-2222-4222-8222-222222222222",
			"title":      "Susun struktur folder",
			"status":     "doing",
			"priority":   "medium",
			"position":   float64(1024),
			"created_at": "2026-12-12T08:30:00Z",
			"updated_at": "2026-12-12T08:30:00Z",
		}, decoded)
	})
}

func TestEnums_IsValid(t *testing.T) {
	require.True(t, model.TaskStatusTodo.IsValid())
	require.True(t, model.TaskStatusDoing.IsValid())
	require.True(t, model.TaskStatusDone.IsValid())
	require.False(t, model.TaskStatus("archived").IsValid())
	require.False(t, model.TaskStatus("").IsValid())

	require.True(t, model.TaskPriorityLow.IsValid())
	require.True(t, model.TaskPriorityMedium.IsValid())
	require.True(t, model.TaskPriorityHigh.IsValid())
	require.False(t, model.TaskPriority("urgent").IsValid())
	require.False(t, model.TaskPriority("").IsValid())
}

func TestMapError_AppErrors(t *testing.T) {
	cause := errors.New("pgx: connection reset by peer")

	cases := []struct {
		name       string
		err        error
		sentinel   error
		wantStatus int
		wantCode   model.ErrorCode
		wantMsg    string
	}{
		{
			name:       "validation_failed",
			err:        model.NewValidationError("Judul tugas wajib diisi"),
			sentinel:   model.ErrValidation,
			wantStatus: http.StatusBadRequest,
			wantCode:   model.ErrCodeValidation,
			wantMsg:    "Judul tugas wajib diisi",
		},
		{
			name:       "unauthorized",
			err:        model.NewUnauthorizedError("Email atau kata sandi salah"),
			sentinel:   model.ErrUnauthorized,
			wantStatus: http.StatusUnauthorized,
			wantCode:   model.ErrCodeUnauthorized,
			wantMsg:    "Email atau kata sandi salah",
		},
		{
			name:       "not_found",
			err:        model.NewNotFoundError("Proyek tidak ditemukan"),
			sentinel:   model.ErrNotFound,
			wantStatus: http.StatusNotFound,
			wantCode:   model.ErrCodeNotFound,
			wantMsg:    "Proyek tidak ditemukan",
		},
		{
			name:       "conflict",
			err:        model.NewConflictError("Email sudah terdaftar"),
			sentinel:   model.ErrConflict,
			wantStatus: http.StatusConflict,
			wantCode:   model.ErrCodeConflict,
			wantMsg:    "Email sudah terdaftar",
		},
		{
			name:       "rate_limited",
			err:        model.NewRateLimitedError("Terlalu banyak percobaan masuk. Coba lagi dalam satu menit."),
			sentinel:   model.ErrRateLimited,
			wantStatus: http.StatusTooManyRequests,
			wantCode:   model.ErrCodeRateLimited,
			wantMsg:    "Terlalu banyak percobaan masuk. Coba lagi dalam satu menit.",
		},
		{
			name:       "internal_error hides cause",
			err:        model.NewInternalError("Gagal memuat daftar proyek. Coba lagi.", cause),
			sentinel:   model.ErrInternal,
			wantStatus: http.StatusInternalServerError,
			wantCode:   model.ErrCodeInternal,
			wantMsg:    "Gagal memuat daftar proyek. Coba lagi.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.ErrorIs(t, tc.err, tc.sentinel)

			status, resp := model.MapError(tc.err)
			require.Equal(t, tc.wantStatus, status)
			require.Equal(t, tc.wantCode, resp.Error.Code)
			require.Equal(t, tc.wantMsg, resp.Error.Message)
			require.NotContains(t, resp.Error.Message, "connection reset")
		})
	}

	internalErr := model.NewInternalError("", cause)
	require.ErrorIs(t, internalErr, cause)
	status, resp := model.MapError(internalErr)
	require.Equal(t, http.StatusInternalServerError, status)
	require.Equal(t, model.DefaultInternalErrorMessage, resp.Error.Message)
}

func TestMapError_SentinelsAndUnknown(t *testing.T) {
	sentinels := []struct {
		err        error
		wantStatus int
		wantCode   model.ErrorCode
	}{
		{model.ErrValidation, http.StatusBadRequest, model.ErrCodeValidation},
		{model.ErrUnauthorized, http.StatusUnauthorized, model.ErrCodeUnauthorized},
		{model.ErrNotFound, http.StatusNotFound, model.ErrCodeNotFound},
		{model.ErrConflict, http.StatusConflict, model.ErrCodeConflict},
		{model.ErrRateLimited, http.StatusTooManyRequests, model.ErrCodeRateLimited},
		{model.ErrInternal, http.StatusInternalServerError, model.ErrCodeInternal},
	}

	for _, tc := range sentinels {
		status, resp := model.MapError(tc.err)
		require.Equal(t, tc.wantStatus, status)
		require.Equal(t, tc.wantCode, resp.Error.Code)
		require.NotEmpty(t, resp.Error.Message)
	}

	rawErr := errors.New("ERROR: duplicate key value violates unique constraint (SQLSTATE 23505)")
	status, resp := model.MapError(rawErr)
	require.Equal(t, http.StatusInternalServerError, status)
	require.Equal(t, model.ErrCodeInternal, resp.Error.Code)
	require.Equal(t, model.DefaultInternalErrorMessage, resp.Error.Message)
	require.NotContains(t, resp.Error.Message, "SQLSTATE")

	nilStatus, nilResp := model.MapError(nil)
	require.Equal(t, http.StatusInternalServerError, nilStatus)
	require.Equal(t, model.ErrCodeInternal, nilResp.Error.Code)
	require.Equal(t, model.DefaultInternalErrorMessage, nilResp.Error.Message)
}
