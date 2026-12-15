package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"plain/api/internal/lib"
	"plain/api/internal/model"
	"plain/api/internal/service"
)

const testJWTSecret = "test-jwt-secret-key-at-least-32-bytes"

type mockAuthRepo struct {
	mock.Mock
}

func (m *mockAuthRepo) CreateUserWithRefreshToken(
	ctx context.Context,
	email, passwordHash, tokenHash string,
	expiresAt time.Time,
) (model.User, error) {
	args := m.Called(ctx, email, passwordHash, tokenHash, expiresAt)
	return args.Get(0).(model.User), args.Error(1)
}

func (m *mockAuthRepo) FindUserByEmail(ctx context.Context, email string) (model.User, error) {
	args := m.Called(ctx, email)
	return args.Get(0).(model.User), args.Error(1)
}

func (m *mockAuthRepo) CreateRefreshToken(
	ctx context.Context,
	userID, tokenHash string,
	expiresAt time.Time,
) error {
	args := m.Called(ctx, userID, tokenHash, expiresAt)
	return args.Error(0)
}

func (m *mockAuthRepo) RotateRefreshToken(
	ctx context.Context,
	oldTokenHash, newTokenHash string,
	newExpiresAt, now time.Time,
) (model.User, error) {
	args := m.Called(ctx, oldTokenHash, newTokenHash, newExpiresAt, now)
	return args.Get(0).(model.User), args.Error(1)
}

func (m *mockAuthRepo) RevokeRefreshToken(ctx context.Context, tokenHash string) error {
	args := m.Called(ctx, tokenHash)
	return args.Error(0)
}

type stubHasher struct {
	hash string
	ok   bool
	err  error
}

func (s stubHasher) Hash(string) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	return s.hash, nil
}

func (s stubHasher) Verify(string, string) (bool, error) {
	return s.ok, s.err
}

func newTestAuthService(repo *mockAuthRepo, hasher lib.PasswordHasher, now time.Time) *service.AuthService {
	tokens := lib.NewTokenManagerWithClock(testJWTSecret, func() time.Time { return now })
	return service.NewAuthService(repo, hasher, tokens)
}

func TestAuthService_Register(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	userID := "11111111-1111-4111-8111-111111111111"

	t.Run("success normalizes email and issues tokens", func(t *testing.T) {
		repo := &mockAuthRepo{}
		svc := newTestAuthService(repo, stubHasher{hash: "$argon2id$hashed"}, now)

		expectedUser := model.User{ID: userID, Email: "ardi@plain.app", CreatedAt: now}
		repo.On(
			"CreateUserWithRefreshToken",
			mock.Anything,
			"ardi@plain.app",
			"$argon2id$hashed",
			mock.AnythingOfType("string"),
			now.Add(7*24*time.Hour),
		).Return(expectedUser, nil).Once()

		res, err := svc.Register(context.Background(), "  Ardi@Plain.App ", "katasandi-aman-123")
		require.NoError(t, err)
		require.Equal(t, 900, res.ExpiresIn)
		require.NotEmpty(t, res.AccessToken)
		require.NotEmpty(t, res.RefreshToken)
		require.Equal(t, expectedUser, res.User)
		repo.AssertExpectations(t)
	})

	t.Run("validation errors", func(t *testing.T) {
		svc := newTestAuthService(&mockAuthRepo{}, stubHasher{hash: "h"}, now)

		cases := []struct {
			email    string
			password string
			wantMsg  string
		}{
			{"   ", "katasandi-aman", "Email wajib diisi"},
			{"bukan-email", "katasandi-aman", "Format email tidak valid"},
			{"a@localhost", "katasandi-aman", "Format email tidak valid"},
			{strings.Repeat("a", 246) + "@plain.app", "katasandi-aman", "Format email tidak valid"},
			{"ardi@plain.app", "pendek", "Kata sandi minimal 8 karakter"},
			{"ardi@plain.app", strings.Repeat("x", 73), "Kata sandi maksimal 72 karakter"},
		}

		for _, tc := range cases {
			_, err := svc.Register(context.Background(), tc.email, tc.password)
			require.ErrorIs(t, err, model.ErrValidation)
			_, resp := model.MapError(err)
			require.Equal(t, tc.wantMsg, resp.Error.Message)
		}
	})

	t.Run("duplicate email maps to 409 conflict", func(t *testing.T) {
		repo := &mockAuthRepo{}
		svc := newTestAuthService(repo, stubHasher{hash: "h"}, now)

		repo.On("CreateUserWithRefreshToken", mock.Anything, "ardi@plain.app", "h", mock.Anything, mock.Anything).
			Return(model.User{}, model.ErrConflict).Once()

		_, err := svc.Register(context.Background(), "ardi@plain.app", "katasandi-aman")
		require.ErrorIs(t, err, model.ErrConflict)
		_, resp := model.MapError(err)
		require.Equal(t, "Email sudah terdaftar", resp.Error.Message)
	})

	t.Run("unexpected db error maps to safe 500", func(t *testing.T) {
		repo := &mockAuthRepo{}
		svc := newTestAuthService(repo, stubHasher{hash: "h"}, now)

		repo.On("CreateUserWithRefreshToken", mock.Anything, "ardi@plain.app", "h", mock.Anything, mock.Anything).
			Return(model.User{}, errors.New("connection refused")).Once()

		_, err := svc.Register(context.Background(), "ardi@plain.app", "katasandi-aman")
		require.ErrorIs(t, err, model.ErrInternal)
		_, resp := model.MapError(err)
		require.Equal(t, "Gagal membuat akun. Coba lagi.", resp.Error.Message)
	})
}

func TestAuthService_Login(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	user := model.User{
		ID:           "11111111-1111-4111-8111-111111111111",
		Email:        "ardi@plain.app",
		PasswordHash: "$argon2id$stored",
		CreatedAt:    now,
	}

	t.Run("success", func(t *testing.T) {
		repo := &mockAuthRepo{}
		svc := newTestAuthService(repo, stubHasher{ok: true}, now)

		repo.On("FindUserByEmail", mock.Anything, "ardi@plain.app").Return(user, nil).Once()
		repo.On("CreateRefreshToken", mock.Anything, user.ID, mock.AnythingOfType("string"), now.Add(7*24*time.Hour)).
			Return(nil).Once()

		res, err := svc.Login(context.Background(), "ARDI@PLAIN.APP", "katasandi-aman")
		require.NoError(t, err)
		require.Equal(t, 900, res.ExpiresIn)
		require.NotEmpty(t, res.AccessToken)
		require.NotEmpty(t, res.RefreshToken)
		require.Equal(t, user.ID, res.User.ID)
		repo.AssertExpectations(t)
	})

	t.Run("empty password returns validation error", func(t *testing.T) {
		svc := newTestAuthService(&mockAuthRepo{}, stubHasher{}, now)
		_, err := svc.Login(context.Background(), "ardi@plain.app", "")
		require.ErrorIs(t, err, model.ErrValidation)
		_, resp := model.MapError(err)
		require.Equal(t, "Kata sandi wajib diisi", resp.Error.Message)
	})

	t.Run("unknown email or wrong password returns 401", func(t *testing.T) {
		repo := &mockAuthRepo{}
		svc := newTestAuthService(repo, stubHasher{ok: false}, now)

		repo.On("FindUserByEmail", mock.Anything, "none@plain.app").Return(model.User{}, model.ErrNotFound).Once()
		_, err := svc.Login(context.Background(), "none@plain.app", "any")
		require.ErrorIs(t, err, model.ErrUnauthorized)

		repo.On("FindUserByEmail", mock.Anything, "ardi@plain.app").Return(user, nil).Once()
		_, err = svc.Login(context.Background(), "ardi@plain.app", "wrong-pass")
		require.ErrorIs(t, err, model.ErrUnauthorized)
		_, resp := model.MapError(err)
		require.Equal(t, "Email atau kata sandi salah", resp.Error.Message)
	})
}

func TestAuthService_RefreshAndLogout(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	user := model.User{
		ID:        "11111111-1111-4111-8111-111111111111",
		Email:     "ardi@plain.app",
		CreatedAt: now,
	}

	t.Run("refresh rotates token", func(t *testing.T) {
		repo := &mockAuthRepo{}
		svc := newTestAuthService(repo, stubHasher{}, now)

		oldRaw := "raw-refresh-token"
		oldHash := lib.HashRefreshToken(oldRaw)
		repo.On(
			"RotateRefreshToken",
			mock.Anything,
			oldHash,
			mock.AnythingOfType("string"),
			now.Add(7*24*time.Hour),
			now,
		).Return(user, nil).Once()

		res, err := svc.Refresh(context.Background(), oldRaw)
		require.NoError(t, err)
		require.Equal(t, 900, res.ExpiresIn)
		require.NotEmpty(t, res.AccessToken)
		require.NotEmpty(t, res.RefreshToken)
		require.NotEqual(t, oldRaw, res.RefreshToken)
		repo.AssertExpectations(t)
	})

	t.Run("refresh rejects empty or revoked token", func(t *testing.T) {
		repo := &mockAuthRepo{}
		svc := newTestAuthService(repo, stubHasher{}, now)

		_, err := svc.Refresh(context.Background(), "")
		require.ErrorIs(t, err, model.ErrUnauthorized)

		repo.On("RotateRefreshToken", mock.Anything, mock.Anything, mock.Anything, mock.Anything, now).
			Return(model.User{}, model.ErrUnauthorized).Once()
		_, err = svc.Refresh(context.Background(), "revoked-token")
		require.ErrorIs(t, err, model.ErrUnauthorized)
		_, resp := model.MapError(err)
		require.Equal(t, "Sesi telah berakhir. Silakan masuk kembali.", resp.Error.Message)
	})

	t.Run("logout is idempotent", func(t *testing.T) {
		repo := &mockAuthRepo{}
		svc := newTestAuthService(repo, stubHasher{}, now)

		require.NoError(t, svc.Logout(context.Background(), ""))

		raw := "active-token"
		repo.On("RevokeRefreshToken", mock.Anything, lib.HashRefreshToken(raw)).Return(nil).Once()
		require.NoError(t, svc.Logout(context.Background(), raw))
		repo.AssertExpectations(t)
	})

	t.Run("database failures return safe 500", func(t *testing.T) {
		repo := &mockAuthRepo{}
		svc := newTestAuthService(repo, stubHasher{ok: true}, now)
		dbErr := errors.New("dial tcp 10.0.0.1:5432: i/o timeout")

		repo.On("FindUserByEmail", mock.Anything, "ardi@plain.app").Return(model.User{}, dbErr).Once()
		_, err := svc.Login(context.Background(), "ardi@plain.app", "pass")
		require.ErrorIs(t, err, model.ErrInternal)

		repo.On("FindUserByEmail", mock.Anything, "ardi@plain.app").Return(user, nil).Once()
		repo.On("CreateRefreshToken", mock.Anything, user.ID, mock.Anything, mock.Anything).Return(dbErr).Once()
		_, err = svc.Login(context.Background(), "ardi@plain.app", "pass")
		require.ErrorIs(t, err, model.ErrInternal)

		repo.On("RotateRefreshToken", mock.Anything, mock.Anything, mock.Anything, mock.Anything, now).
			Return(model.User{}, dbErr).Once()
		_, err = svc.Refresh(context.Background(), "some-token")
		require.ErrorIs(t, err, model.ErrInternal)

		repo.On("RevokeRefreshToken", mock.Anything, mock.Anything).Return(dbErr).Once()
		err = svc.Logout(context.Background(), "some-token")
		require.ErrorIs(t, err, model.ErrInternal)
		repo.AssertExpectations(t)
	})
}
