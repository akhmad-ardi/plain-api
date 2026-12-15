package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"plain/api/internal/model"
)

const pgUniqueViolationCode = "23505"

// UserRepository persists users and refresh tokens in PostgreSQL.
type UserRepository struct {
	pool *pgxpool.Pool
}

// NewUserRepository constructs a UserRepository backed by a pgx connection pool.
func NewUserRepository(pool *pgxpool.Pool) *UserRepository {
	return &UserRepository{pool: pool}
}

// CreateUserWithRefreshToken inserts a new user and its initial refresh token within a single transaction.
func (r *UserRepository) CreateUserWithRefreshToken(
	ctx context.Context,
	email, passwordHash, tokenHash string,
	expiresAt time.Time,
) (model.User, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return model.User{}, fmt.Errorf("begin register tx: %w", err)
	}
	defer rollbackQuietly(ctx, tx)

	var user model.User
	err = tx.QueryRow(
		ctx,
		`INSERT INTO users (email, password_hash)
		 VALUES ($1, $2)
		 RETURNING id, email, password_hash, created_at`,
		email,
		passwordHash,
	).Scan(&user.ID, &user.Email, &user.PasswordHash, &user.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolationCode {
			return model.User{}, model.ErrConflict
		}
		return model.User{}, fmt.Errorf("insert user: %w", err)
	}

	_, err = tx.Exec(
		ctx,
		`INSERT INTO refresh_tokens (user_id, token_hash, expires_at)
		 VALUES ($1, $2, $3)`,
		user.ID,
		tokenHash,
		expiresAt,
	)
	if err != nil {
		return model.User{}, fmt.Errorf("insert initial refresh token: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return model.User{}, fmt.Errorf("commit register tx: %w", err)
	}

	return user, nil
}

// FindUserByEmail retrieves a user record by normalized email address.
func (r *UserRepository) FindUserByEmail(ctx context.Context, email string) (model.User, error) {
	var user model.User
	err := r.pool.QueryRow(
		ctx,
		`SELECT id, email, password_hash, created_at
		 FROM users
		 WHERE email = $1`,
		email,
	).Scan(&user.ID, &user.Email, &user.PasswordHash, &user.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return model.User{}, model.ErrNotFound
		}
		return model.User{}, fmt.Errorf("find user by email: %w", err)
	}

	return user, nil
}

// CreateRefreshToken stores a newly issued refresh token hash for a user.
func (r *UserRepository) CreateRefreshToken(
	ctx context.Context,
	userID, tokenHash string,
	expiresAt time.Time,
) error {
	_, err := r.pool.Exec(
		ctx,
		`INSERT INTO refresh_tokens (user_id, token_hash, expires_at)
		 VALUES ($1, $2, $3)`,
		userID,
		tokenHash,
		expiresAt,
	)
	if err != nil {
		return fmt.Errorf("insert refresh token: %w", err)
	}
	return nil
}

// RotateRefreshToken atomically revokes the presented refresh token and issues a replacement.
// If a previously revoked token is reused, all active tokens for that user are revoked immediately.
func (r *UserRepository) RotateRefreshToken(
	ctx context.Context,
	oldTokenHash, newTokenHash string,
	newExpiresAt, now time.Time,
) (model.User, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return model.User{}, fmt.Errorf("begin refresh tx: %w", err)
	}
	defer rollbackQuietly(ctx, tx)

	var (
		tokenID   string
		expiresAt time.Time
		revokedAt sql.NullTime
		user      model.User
	)

	err = tx.QueryRow(
		ctx,
		`SELECT rt.id, rt.expires_at, rt.revoked_at, u.id, u.email, u.created_at
		 FROM refresh_tokens rt
		 JOIN users u ON u.id = rt.user_id
		 WHERE rt.token_hash = $1
		 FOR UPDATE OF rt`,
		oldTokenHash,
	).Scan(&tokenID, &expiresAt, &revokedAt, &user.ID, &user.Email, &user.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return model.User{}, model.ErrUnauthorized
		}
		return model.User{}, fmt.Errorf("query refresh token: %w", err)
	}

	if revokedAt.Valid {
		// Reuse of a revoked token indicates possible theft; revoke all active sessions for this user.
		if _, err := tx.Exec(
			ctx,
			`UPDATE refresh_tokens
			 SET revoked_at = $2
			 WHERE user_id = $1 AND revoked_at IS NULL`,
			user.ID,
			now,
		); err != nil {
			return model.User{}, fmt.Errorf("revoke all user tokens on reuse: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return model.User{}, fmt.Errorf("commit token reuse revocation: %w", err)
		}
		return model.User{}, model.ErrUnauthorized
	}

	if !expiresAt.After(now) {
		return model.User{}, model.ErrUnauthorized
	}

	if _, err := tx.Exec(
		ctx,
		`UPDATE refresh_tokens SET revoked_at = $2 WHERE id = $1`,
		tokenID,
		now,
	); err != nil {
		return model.User{}, fmt.Errorf("revoke old refresh token: %w", err)
	}

	if _, err := tx.Exec(
		ctx,
		`INSERT INTO refresh_tokens (user_id, token_hash, expires_at)
		 VALUES ($1, $2, $3)`,
		user.ID,
		newTokenHash,
		newExpiresAt,
	); err != nil {
		return model.User{}, fmt.Errorf("insert rotated refresh token: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return model.User{}, fmt.Errorf("commit refresh rotation: %w", err)
	}

	return user, nil
}

// RevokeRefreshToken marks an active refresh token as revoked. It is idempotent if not found.
func (r *UserRepository) RevokeRefreshToken(ctx context.Context, tokenHash string) error {
	_, err := r.pool.Exec(
		ctx,
		`UPDATE refresh_tokens
		 SET revoked_at = now()
		 WHERE token_hash = $1 AND revoked_at IS NULL`,
		tokenHash,
	)
	if err != nil {
		return fmt.Errorf("revoke refresh token: %w", err)
	}
	return nil
}

func rollbackQuietly(ctx context.Context, tx pgx.Tx) {
	if err := tx.Rollback(ctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
		// Best-effort rollback on deferred exit; caller already receives primary error.
		return
	}
}
