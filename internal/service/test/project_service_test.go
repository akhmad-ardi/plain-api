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

type mockProjectRepo struct {
	mock.Mock
}

func (m *mockProjectRepo) ListByOwner(ctx context.Context, ownerID string) ([]model.Project, error) {
	args := m.Called(ctx, ownerID)
	return args.Get(0).([]model.Project), args.Error(1)
}

func (m *mockProjectRepo) Create(ctx context.Context, ownerID, name string) (model.Project, error) {
	args := m.Called(ctx, ownerID, name)
	return args.Get(0).(model.Project), args.Error(1)
}

func (m *mockProjectRepo) UpdateName(
	ctx context.Context,
	projectID, ownerID, name string,
) (model.Project, error) {
	args := m.Called(ctx, projectID, ownerID, name)
	return args.Get(0).(model.Project), args.Error(1)
}

func (m *mockProjectRepo) Delete(ctx context.Context, projectID, ownerID string) error {
	args := m.Called(ctx, projectID, ownerID)
	return args.Error(0)
}

func TestProjectService_List(t *testing.T) {
	ownerID := "11111111-1111-4111-8111-111111111111"
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("returns projects and converts nil slice to empty slice", func(t *testing.T) {
		repo := &mockProjectRepo{}
		svc := service.NewProjectService(repo)

		repo.On("ListByOwner", mock.Anything, ownerID).Return([]model.Project(nil), nil).Once()
		empty, err := svc.List(context.Background(), ownerID)
		require.NoError(t, err)
		require.NotNil(t, empty)
		require.Empty(t, empty)

		expected := []model.Project{{ID: "22222222-2222-4222-8222-222222222222", OwnerID: ownerID, Name: "Peluncuran Beta", TaskCount: 4, CreatedAt: now}}
		repo.On("ListByOwner", mock.Anything, ownerID).Return(expected, nil).Once()
		list, err := svc.List(context.Background(), ownerID)
		require.NoError(t, err)
		require.Equal(t, expected, list)
		repo.AssertExpectations(t)
	})

	t.Run("invalid owner returns 401 and db error returns safe 500", func(t *testing.T) {
		repo := &mockProjectRepo{}
		svc := service.NewProjectService(repo)

		_, err := svc.List(context.Background(), "not-a-uuid")
		require.ErrorIs(t, err, model.ErrUnauthorized)

		repo.On("ListByOwner", mock.Anything, ownerID).Return([]model.Project(nil), errors.New("db down")).Once()
		_, err = svc.List(context.Background(), ownerID)
		require.ErrorIs(t, err, model.ErrInternal)
		_, resp := model.MapError(err)
		require.Equal(t, "Gagal memuat daftar proyek. Coba lagi.", resp.Error.Message)
	})
}

func TestProjectService_Create(t *testing.T) {
	ownerID := "11111111-1111-4111-8111-111111111111"
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("trims valid name and creates project", func(t *testing.T) {
		repo := &mockProjectRepo{}
		svc := service.NewProjectService(repo)

		expected := model.Project{
			ID:        "22222222-2222-4222-8222-222222222224",
			OwnerID:   ownerID,
			Name:      "Website Klien A",
			TaskCount: 0,
			CreatedAt: now,
		}
		repo.On("Create", mock.Anything, ownerID, "Website Klien A").Return(expected, nil).Once()

		project, err := svc.Create(context.Background(), ownerID, "  Website Klien A  ")
		require.NoError(t, err)
		require.Equal(t, expected, project)
		repo.AssertExpectations(t)
	})

	t.Run("validates empty and >80 character names", func(t *testing.T) {
		svc := service.NewProjectService(&mockProjectRepo{})

		_, err := svc.Create(context.Background(), ownerID, "   ")
		require.ErrorIs(t, err, model.ErrValidation)
		_, resp := model.MapError(err)
		require.Equal(t, "Nama proyek wajib diisi", resp.Error.Message)

		_, err = svc.Create(context.Background(), ownerID, strings.Repeat("a", 81))
		require.ErrorIs(t, err, model.ErrValidation)
		_, resp = model.MapError(err)
		require.Equal(t, "Nama proyek maksimal 80 karakter", resp.Error.Message)
	})
}

func TestProjectService_RenameAndDelete(t *testing.T) {
	ownerID := "11111111-1111-4111-8111-111111111111"
	projectID := "22222222-2222-4222-8222-222222222224"
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("rename success and anti-IDOR 404", func(t *testing.T) {
		repo := &mockProjectRepo{}
		svc := service.NewProjectService(repo)

		updated := model.Project{ID: projectID, OwnerID: ownerID, Name: "Nama Baru", TaskCount: 3, CreatedAt: now}
		repo.On("UpdateName", mock.Anything, projectID, ownerID, "Nama Baru").Return(updated, nil).Once()

		res, err := svc.Rename(context.Background(), projectID, ownerID, " Nama Baru ")
		require.NoError(t, err)
		require.Equal(t, updated, res)

		// Invalid UUID must map to 404 not_found rather than leaking DB error.
		_, err = svc.Rename(context.Background(), "not-a-uuid", ownerID, "Nama Baru")
		require.ErrorIs(t, err, model.ErrNotFound)

		// Another user's project must map to 404 not_found.
		repo.On("UpdateName", mock.Anything, projectID, ownerID, "Nama Baru").Return(model.Project{}, model.ErrNotFound).Once()
		_, err = svc.Rename(context.Background(), projectID, ownerID, "Nama Baru")
		require.ErrorIs(t, err, model.ErrNotFound)
		_, resp := model.MapError(err)
		require.Equal(t, "Proyek tidak ditemukan", resp.Error.Message)
		repo.AssertExpectations(t)
	})

	t.Run("delete success and anti-IDOR 404", func(t *testing.T) {
		repo := &mockProjectRepo{}
		svc := service.NewProjectService(repo)

		repo.On("Delete", mock.Anything, projectID, ownerID).Return(nil).Once()
		require.NoError(t, svc.Delete(context.Background(), projectID, ownerID))

		require.ErrorIs(t, svc.Delete(context.Background(), "bad-id", ownerID), model.ErrNotFound)

		repo.On("Delete", mock.Anything, projectID, ownerID).Return(model.ErrNotFound).Once()
		err := svc.Delete(context.Background(), projectID, ownerID)
		require.ErrorIs(t, err, model.ErrNotFound)
		repo.AssertExpectations(t)
	})

	t.Run("database failures return safe 500", func(t *testing.T) {
		repo := &mockProjectRepo{}
		svc := service.NewProjectService(repo)
		dbErr := errors.New("pq: deadlock detected")

		repo.On("Create", mock.Anything, ownerID, "Proyek").Return(model.Project{}, dbErr).Once()
		_, err := svc.Create(context.Background(), ownerID, "Proyek")
		require.ErrorIs(t, err, model.ErrInternal)

		repo.On("UpdateName", mock.Anything, projectID, ownerID, "Proyek").Return(model.Project{}, dbErr).Once()
		_, err = svc.Rename(context.Background(), projectID, ownerID, "Proyek")
		require.ErrorIs(t, err, model.ErrInternal)

		repo.On("Delete", mock.Anything, projectID, ownerID).Return(dbErr).Once()
		err = svc.Delete(context.Background(), projectID, ownerID)
		require.ErrorIs(t, err, model.ErrInternal)
		repo.AssertExpectations(t)
	})
}
