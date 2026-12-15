package service

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"plain/api/internal/model"
)

const (
	maxProjectNameLen      = 80
	projectNotFoundMessage = "Proyek tidak ditemukan"
)

// ProjectRepository defines the persistence operations required by ProjectService.
type ProjectRepository interface {
	ListByOwner(ctx context.Context, ownerID string) ([]model.Project, error)
	Create(ctx context.Context, ownerID, name string) (model.Project, error)
	UpdateName(ctx context.Context, projectID, ownerID, name string) (model.Project, error)
	Delete(ctx context.Context, projectID, ownerID string) error
}

// ProjectService implements project CRUD rules and ownership isolation.
type ProjectService struct {
	repo ProjectRepository
}

// NewProjectService constructs a ProjectService backed by repo.
func NewProjectService(repo ProjectRepository) *ProjectService {
	return &ProjectService{repo: repo}
}

// List returns all projects belonging to ownerID ordered by creation time.
func (s *ProjectService) List(ctx context.Context, ownerID string) ([]model.Project, error) {
	if _, err := uuid.Parse(ownerID); err != nil {
		return nil, model.NewUnauthorizedError("Sesi tidak valid. Silakan masuk kembali.")
	}

	projects, err := s.repo.ListByOwner(ctx, ownerID)
	if err != nil {
		return nil, model.NewInternalError("Gagal memuat daftar proyek. Coba lagi.", err)
	}

	if projects == nil {
		projects = []model.Project{}
	}
	return projects, nil
}

// Create validates the project name and creates a project for ownerID.
func (s *ProjectService) Create(ctx context.Context, ownerID, name string) (model.Project, error) {
	if _, err := uuid.Parse(ownerID); err != nil {
		return model.Project{}, model.NewUnauthorizedError("Sesi tidak valid. Silakan masuk kembali.")
	}

	normalizedName, err := validateProjectName(name)
	if err != nil {
		return model.Project{}, err
	}

	project, err := s.repo.Create(ctx, ownerID, normalizedName)
	if err != nil {
		return model.Project{}, model.NewInternalError("Gagal membuat proyek. Coba lagi.", err)
	}

	return project, nil
}

// Rename updates a project's name when it exists and belongs to ownerID.
func (s *ProjectService) Rename(ctx context.Context, projectID, ownerID, name string) (model.Project, error) {
	if _, err := uuid.Parse(ownerID); err != nil {
		return model.Project{}, model.NewUnauthorizedError("Sesi tidak valid. Silakan masuk kembali.")
	}

	normalizedName, err := validateProjectName(name)
	if err != nil {
		return model.Project{}, err
	}

	if _, err := uuid.Parse(projectID); err != nil {
		return model.Project{}, model.NewNotFoundError(projectNotFoundMessage)
	}

	project, err := s.repo.UpdateName(ctx, projectID, ownerID, normalizedName)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return model.Project{}, model.NewNotFoundError(projectNotFoundMessage)
		}
		return model.Project{}, model.NewInternalError("Gagal mengubah nama proyek. Coba lagi.", err)
	}

	return project, nil
}

// Delete deletes a project when it exists and belongs to ownerID.
func (s *ProjectService) Delete(ctx context.Context, projectID, ownerID string) error {
	if _, err := uuid.Parse(ownerID); err != nil {
		return model.NewUnauthorizedError("Sesi tidak valid. Silakan masuk kembali.")
	}

	if _, err := uuid.Parse(projectID); err != nil {
		return model.NewNotFoundError(projectNotFoundMessage)
	}

	if err := s.repo.Delete(ctx, projectID, ownerID); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return model.NewNotFoundError(projectNotFoundMessage)
		}
		return model.NewInternalError("Gagal menghapus proyek. Coba lagi.", err)
	}

	return nil
}

func validateProjectName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", model.NewValidationError("Nama proyek wajib diisi")
	}
	if utf8.RuneCountInString(trimmed) > maxProjectNameLen {
		return "", model.NewValidationError("Nama proyek maksimal 80 karakter")
	}
	return trimmed, nil
}
