package handler

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"plain/api/internal/lib"
	"plain/api/internal/model"
	"plain/api/internal/service"
)

// AuthService defines the authentication use cases invoked by AuthHandler.
type AuthService interface {
	Register(ctx context.Context, email, password string) (service.AuthResult, error)
	Login(ctx context.Context, email, password string) (service.AuthResult, error)
	Refresh(ctx context.Context, rawRefreshToken string) (service.AuthResult, error)
	Logout(ctx context.Context, rawRefreshToken string) error
}

// AuthHandler serves /api/v1/auth/* endpoints.
type AuthHandler struct {
	svc          AuthService
	logger       *slog.Logger
	cookieSecure bool
}

// NewAuthHandler constructs an AuthHandler with cookie security configured per environment.
func NewAuthHandler(svc AuthService, logger *slog.Logger, cookieSecure bool) *AuthHandler {
	return &AuthHandler{
		svc:          svc,
		logger:       logger,
		cookieSecure: cookieSecure,
	}
}

type authCredentialsRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type authSessionResponse struct {
	AccessToken string     `json:"access_token"`
	ExpiresIn   int        `json:"expires_in"`
	User        model.User `json:"user"`
}

// Register handles POST /api/v1/auth/register.
func (h *AuthHandler) Register(c *gin.Context) {
	var req authCredentialsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, h.logger, model.NewValidationError("Format permintaan tidak valid"))
		return
	}

	res, err := h.svc.Register(c.Request.Context(), req.Email, req.Password)
	if err != nil {
		writeError(c, h.logger, err)
		return
	}

	lib.SetRefreshCookie(c.Writer, res.RefreshToken, h.cookieSecure)
	c.JSON(http.StatusCreated, authSessionResponse{
		AccessToken: res.AccessToken,
		ExpiresIn:   res.ExpiresIn,
		User:        res.User,
	})
}

// Login handles POST /api/v1/auth/login.
func (h *AuthHandler) Login(c *gin.Context) {
	var req authCredentialsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, h.logger, model.NewValidationError("Format permintaan tidak valid"))
		return
	}

	res, err := h.svc.Login(c.Request.Context(), req.Email, req.Password)
	if err != nil {
		writeError(c, h.logger, err)
		return
	}

	lib.SetRefreshCookie(c.Writer, res.RefreshToken, h.cookieSecure)
	c.JSON(http.StatusOK, authSessionResponse{
		AccessToken: res.AccessToken,
		ExpiresIn:   res.ExpiresIn,
		User:        res.User,
	})
}

// Refresh handles POST /api/v1/auth/refresh.
func (h *AuthHandler) Refresh(c *gin.Context) {
	rawToken, err := c.Cookie(lib.RefreshCookieName)
	if err != nil {
		rawToken = ""
	}

	res, err := h.svc.Refresh(c.Request.Context(), rawToken)
	if err != nil {
		writeError(c, h.logger, err)
		return
	}

	lib.SetRefreshCookie(c.Writer, res.RefreshToken, h.cookieSecure)
	c.JSON(http.StatusOK, authSessionResponse{
		AccessToken: res.AccessToken,
		ExpiresIn:   res.ExpiresIn,
		User:        res.User,
	})
}

// Logout handles POST /api/v1/auth/logout.
func (h *AuthHandler) Logout(c *gin.Context) {
	rawToken, err := c.Cookie(lib.RefreshCookieName)
	if err != nil {
		rawToken = ""
	}

	if err := h.svc.Logout(c.Request.Context(), rawToken); err != nil {
		writeError(c, h.logger, err)
		return
	}

	lib.ClearRefreshCookie(c.Writer, h.cookieSecure)
	c.Status(http.StatusNoContent)
}
