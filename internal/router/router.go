package router

import (
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"plain/api/internal/config"
	"plain/api/internal/handler"
	"plain/api/internal/lib"
	"plain/api/internal/middleware"
	"plain/api/internal/repository"
	"plain/api/internal/service"
)

const (
	loginRateLimitMax = 10
	loginRateLimitWin = time.Minute
)

// New builds the Gin HTTP engine with all middleware, dependencies, and v1 routes wired.
func New(pool *pgxpool.Pool, cfg config.Config, logger *slog.Logger) *gin.Engine {
	r := gin.New()
	r.Use(
		middleware.RequestID(),
		middleware.Logger(logger),
		middleware.Recovery(logger),
		middleware.CORS(cfg.AllowedOrigin),
	)

	userRepo := repository.NewUserRepository(pool)
	projectRepo := repository.NewProjectRepository(pool)
	taskRepo := repository.NewTaskRepository(pool)
	hasher := lib.NewArgon2Hasher()
	tokenManager := lib.NewTokenManager(cfg.JWTSecret)
	authService := service.NewAuthService(userRepo, hasher, tokenManager)
	projectService := service.NewProjectService(projectRepo)
	taskService := service.NewTaskService(taskRepo)

	healthHandler := handler.NewHealthHandler(pool, logger)
	authHandler := handler.NewAuthHandler(authService, logger, cfg.IsProduction())
	projectHandler := handler.NewProjectHandler(projectService, logger)
	taskHandler := handler.NewTaskHandler(taskService, logger)
	loginLimiter := lib.NewRateLimiter(loginRateLimitMax, loginRateLimitWin)

	v1 := r.Group("/api/v1")
	v1.GET("/healthz", healthHandler.Check)

	auth := v1.Group("/auth")
	{
		auth.POST("/register", authHandler.Register)
		auth.POST("/login", middleware.RateLimit(loginLimiter), authHandler.Login)
		auth.POST("/refresh", authHandler.Refresh)
		auth.POST("/logout", authHandler.Logout)
	}

	protected := v1.Group("", middleware.JWTAuth(cfg.JWTSecret))
	{
		projects := protected.Group("/projects")
		{
			projects.GET("", projectHandler.List)
			projects.POST("", projectHandler.Create)
			projects.PATCH("/:id", projectHandler.Update)
			projects.DELETE("/:id", projectHandler.Delete)
			projects.GET("/:id/tasks", taskHandler.ListByProject)
			projects.POST("/:id/tasks", taskHandler.Create)
		}

		tasks := protected.Group("/tasks")
		{
			tasks.PATCH("/:id", taskHandler.Update)
			tasks.POST("/:id/move", taskHandler.Move)
			tasks.DELETE("/:id", taskHandler.Delete)
		}
	}

	return r
}
