package service

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"plain/api/internal/lib"
	"plain/api/internal/model"
)

const (
	maxEmailLen    = 254
	minPasswordLen = 8
	maxPasswordLen = 72
)

// AuthRepository defines the persistence operations required by AuthService.
type AuthRepository interface {
	CreateUserWithRefreshToken(
		ctx context.Context,
		email, passwordHash, tokenHash string,
		expiresAt time.Time,
	) (model.User, error)
	FindUserByEmail(ctx context.Context, email string) (model.User, error)
	CreateRefreshToken(ctx context.Context, userID, tokenHash string, expiresAt time.Time) error
	RotateRefreshToken(
		ctx context.Context,
		oldTokenHash, newTokenHash string,
		newExpiresAt, now time.Time,
	) (model.User, error)
	RevokeRefreshToken(ctx context.Context, tokenHash string) error
}

// AuthResult holds the tokens and user entity returned after successful auth operations.
type AuthResult struct {
	AccessToken  string
	ExpiresIn    int
	RefreshToken string
	User         model.User
}

// AuthService implements registration, login, refresh token rotation, and logout rules.
type AuthService struct {
	repo   AuthRepository
	hasher lib.PasswordHasher
	tokens *lib.TokenManager
}

// NewAuthService constructs an AuthService with its repository, password hasher, and token manager.
func NewAuthService(repo AuthRepository, hasher lib.PasswordHasher, tokens *lib.TokenManager) *AuthService {
	return &AuthService{
		repo:   repo,
		hasher: hasher,
		tokens: tokens,
	}
}

// Register validates credentials, hashes the password, creates the account, and starts a session.
func (s *AuthService) Register(ctx context.Context, email, password string) (AuthResult, error) {
	normalizedEmail, err := validateEmail(email)
	if err != nil {
		return AuthResult{}, err
	}

	if err := validateRegisterPassword(password); err != nil {
		return AuthResult{}, err
	}

	passwordHash, err := s.hasher.Hash(password)
	if err != nil {
		return AuthResult{}, model.NewInternalError("Gagal membuat akun. Coba lagi.", err)
	}

	rawRefresh, refreshHash, refreshExp, err := s.tokens.GenerateRefreshToken()
	if err != nil {
		return AuthResult{}, model.NewInternalError("Gagal membuat akun. Coba lagi.", err)
	}

	user, err := s.repo.CreateUserWithRefreshToken(ctx, normalizedEmail, passwordHash, refreshHash, refreshExp)
	if err != nil {
		if errors.Is(err, model.ErrConflict) {
			return AuthResult{}, model.NewConflictError("Email sudah terdaftar")
		}
		return AuthResult{}, model.NewInternalError("Gagal membuat akun. Coba lagi.", err)
	}

	accessToken, expiresIn, err := s.tokens.GenerateAccessToken(user.ID)
	if err != nil {
		return AuthResult{}, model.NewInternalError("Gagal membuat akun. Coba lagi.", err)
	}

	return AuthResult{
		AccessToken:  accessToken,
		ExpiresIn:    expiresIn,
		RefreshToken: rawRefresh,
		User:         user,
	}, nil
}

// Login verifies user credentials and issues an access token plus refresh token pair.
func (s *AuthService) Login(ctx context.Context, email, password string) (AuthResult, error) {
	normalizedEmail, err := validateEmail(email)
	if err != nil {
		return AuthResult{}, err
	}

	if password == "" {
		return AuthResult{}, model.NewValidationError("Kata sandi wajib diisi")
	}

	user, err := s.repo.FindUserByEmail(ctx, normalizedEmail)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return AuthResult{}, model.NewUnauthorizedError("Email atau kata sandi salah")
		}
		return AuthResult{}, model.NewInternalError("Gagal masuk ke akun. Coba lagi.", err)
	}

	matched, err := s.hasher.Verify(password, user.PasswordHash)
	if err != nil || !matched {
		return AuthResult{}, model.NewUnauthorizedError("Email atau kata sandi salah")
	}

	rawRefresh, refreshHash, refreshExp, err := s.tokens.GenerateRefreshToken()
	if err != nil {
		return AuthResult{}, model.NewInternalError("Gagal masuk ke akun. Coba lagi.", err)
	}

	if err := s.repo.CreateRefreshToken(ctx, user.ID, refreshHash, refreshExp); err != nil {
		return AuthResult{}, model.NewInternalError("Gagal masuk ke akun. Coba lagi.", err)
	}

	accessToken, expiresIn, err := s.tokens.GenerateAccessToken(user.ID)
	if err != nil {
		return AuthResult{}, model.NewInternalError("Gagal masuk ke akun. Coba lagi.", err)
	}

	return AuthResult{
		AccessToken:  accessToken,
		ExpiresIn:    expiresIn,
		RefreshToken: rawRefresh,
		User:         user,
	}, nil
}

// Refresh rotates a valid refresh token and issues a new access token.
func (s *AuthService) Refresh(ctx context.Context, rawRefreshToken string) (AuthResult, error) {
	if strings.TrimSpace(rawRefreshToken) == "" {
		return AuthResult{}, model.NewUnauthorizedError("Sesi telah berakhir. Silakan masuk kembali.")
	}

	oldHash := lib.HashRefreshToken(rawRefreshToken)
	newRawRefresh, newRefreshHash, newRefreshExp, err := s.tokens.GenerateRefreshToken()
	if err != nil {
		return AuthResult{}, model.NewInternalError("Gagal memperbarui sesi. Coba lagi.", err)
	}

	user, err := s.repo.RotateRefreshToken(ctx, oldHash, newRefreshHash, newRefreshExp, s.tokens.Now().UTC())
	if err != nil {
		if errors.Is(err, model.ErrUnauthorized) {
			return AuthResult{}, model.NewUnauthorizedError("Sesi telah berakhir. Silakan masuk kembali.")
		}
		return AuthResult{}, model.NewInternalError("Gagal memperbarui sesi. Coba lagi.", err)
	}

	accessToken, expiresIn, err := s.tokens.GenerateAccessToken(user.ID)
	if err != nil {
		return AuthResult{}, model.NewInternalError("Gagal memperbarui sesi. Coba lagi.", err)
	}

	return AuthResult{
		AccessToken:  accessToken,
		ExpiresIn:    expiresIn,
		RefreshToken: newRawRefresh,
		User:         user,
	}, nil
}

// Logout revokes the presented refresh token idempotently.
func (s *AuthService) Logout(ctx context.Context, rawRefreshToken string) error {
	if strings.TrimSpace(rawRefreshToken) == "" {
		return nil
	}

	tokenHash := lib.HashRefreshToken(rawRefreshToken)
	if err := s.repo.RevokeRefreshToken(ctx, tokenHash); err != nil {
		return model.NewInternalError("Gagal keluar dari sesi. Coba lagi.", err)
	}

	return nil
}

func validateEmail(raw string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	if normalized == "" {
		return "", model.NewValidationError("Email wajib diisi")
	}
	if len(normalized) > maxEmailLen || strings.ContainsAny(normalized, " \t\r\n") {
		return "", model.NewValidationError("Format email tidak valid")
	}

	addr, err := mail.ParseAddress(normalized)
	if err != nil || addr.Address != normalized {
		return "", model.NewValidationError("Format email tidak valid")
	}

	_, domain, ok := strings.Cut(normalized, "@")
	if !ok || !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return "", model.NewValidationError("Format email tidak valid")
	}

	return normalized, nil
}

func validateRegisterPassword(password string) error {
	length := utf8.RuneCountInString(password)
	if length < minPasswordLen {
		return model.NewValidationError("Kata sandi minimal 8 karakter")
	}
	if length > maxPasswordLen {
		return model.NewValidationError("Kata sandi maksimal 72 karakter")
	}
	return nil
}
