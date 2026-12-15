package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"plain/api/internal/config"
	"plain/api/internal/handler"
	"plain/api/internal/middleware"
	"plain/api/internal/model"
	"plain/api/internal/router"
)

type apiSessionPayload struct {
	AccessToken string     `json:"access_token"`
	ExpiresIn   int        `json:"expires_in"`
	User        model.User `json:"user"`
}

func setupE2EServer(t *testing.T) *httptest.Server {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping E2E integration test in -short mode")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pgContainer, err := postgres.Run(
		ctx,
		"postgres:16-alpine",
		postgres.WithDatabase("plain_e2e"),
		postgres.WithUsername("plain"),
		postgres.WithPassword("plain"),
		postgres.BasicWaitStrategies(),
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		termCtx, termCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer termCancel()
		require.NoError(t, pgContainer.Terminate(termCtx))
	})

	connStr, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)

	migrationsDir, err := filepath.Abs(filepath.Join("..", "..", "..", "migrations"))
	require.NoError(t, err)

	pgx5URL := "pgx5://" + strings.TrimPrefix(connStr, "postgres://")
	m, err := migrate.New("file://"+migrationsDir, pgx5URL)
	require.NoError(t, err)
	require.NoError(t, m.Up())

	srcErr, dbErr := m.Close()
	require.NoError(t, srcErr)
	require.NoError(t, dbErr)

	pool, err := config.NewDBPool(ctx, connStr)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	gin.SetMode(gin.TestMode)
	cfg := config.Config{
		DatabaseURL:   connStr,
		JWTSecret:     "integration-test-jwt-secret-32-chars",
		AllowedOrigin: "http://localhost:5173",
		Port:          "8080",
		AppEnv:        "test",
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	srv := httptest.NewServer(router.New(pool, cfg, logger))
	t.Cleanup(srv.Close)
	return srv
}

func doJSONRequest(
	t *testing.T,
	client *http.Client,
	method, url, bearerToken string,
	cookies []*http.Cookie,
	body any,
) (*http.Response, []byte) {
	t.Helper()

	var bodyReader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(context.Background(), method, url, bodyReader)
	require.NoError(t, err)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() {
		require.NoError(t, resp.Body.Close())
	}()

	respBytes, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp, respBytes
}

func findRefreshCookie(t *testing.T, resp *http.Response) *http.Cookie {
	t.Helper()
	for _, c := range resp.Cookies() {
		if c.Name == handler.RefreshCookieName {
			return c
		}
	}
	t.Fatalf("missing %s cookie", handler.RefreshCookieName)
	return nil
}

func TestIntegration_EndToEnd14Endpoints(t *testing.T) {
	srv := setupE2EServer(t)
	client := srv.Client()
	base := srv.URL + "/api/v1"

	// 1. #14 GET /api/v1/healthz
	resp, raw := doJSONRequest(t, client, http.MethodGet, base+"/healthz", "", nil, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.NotEmpty(t, resp.Header.Get(middleware.HeaderRequestID))
	require.JSONEq(t, `{"status":"ok","database":"ok"}`, string(raw))

	// Unauthenticated protected route -> 401
	resp, _ = doJSONRequest(t, client, http.MethodGet, base+"/projects", "", nil, nil)
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	// 2. #1 POST /api/v1/auth/register (User A & validation/conflict checks)
	resp, raw = doJSONRequest(t, client, http.MethodPost, base+"/auth/register", "", nil, map[string]string{
		"email":    "bad-email",
		"password": "short",
	})
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	require.Contains(t, string(raw), string(model.ErrCodeValidation))

	resp, raw = doJSONRequest(t, client, http.MethodPost, base+"/auth/register", "", nil, map[string]string{
		"email":    "usera@plain.app",
		"password": "katasandi-aman-123",
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var sessA apiSessionPayload
	require.NoError(t, json.Unmarshal(raw, &sessA))
	require.Equal(t, 900, sessA.ExpiresIn)
	require.NotEmpty(t, sessA.AccessToken)
	cookieA1 := findRefreshCookie(t, resp)

	// Duplicate register -> 409 conflict
	resp, _ = doJSONRequest(t, client, http.MethodPost, base+"/auth/register", "", nil, map[string]string{
		"email":    "USERA@plain.app",
		"password": "katasandi-aman-123",
	})
	require.Equal(t, http.StatusConflict, resp.StatusCode)

	// 3. #3 POST /api/v1/auth/refresh (rotation + reuse detection)
	resp, raw = doJSONRequest(t, client, http.MethodPost, base+"/auth/refresh", "", []*http.Cookie{cookieA1}, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var sessARefreshed apiSessionPayload
	require.NoError(t, json.Unmarshal(raw, &sessARefreshed))
	cookieA2 := findRefreshCookie(t, resp)
	require.NotEqual(t, cookieA1.Value, cookieA2.Value)

	// Reusing old cookieA1 -> 401 and invalidates cookieA2
	resp, _ = doJSONRequest(t, client, http.MethodPost, base+"/auth/refresh", "", []*http.Cookie{cookieA1}, nil)
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	resp, _ = doJSONRequest(t, client, http.MethodPost, base+"/auth/refresh", "", []*http.Cookie{cookieA2}, nil)
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	// 4. #2 POST /api/v1/auth/login & #4 POST /api/v1/auth/logout
	resp, raw = doJSONRequest(t, client, http.MethodPost, base+"/auth/login", "", nil, map[string]string{
		"email":    "usera@plain.app",
		"password": "katasandi-aman-123",
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.NoError(t, json.Unmarshal(raw, &sessA))
	cookieALogin := findRefreshCookie(t, resp)

	// Logout clears cookie and revokes token
	resp, _ = doJSONRequest(t, client, http.MethodPost, base+"/auth/logout", "", []*http.Cookie{cookieALogin}, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	clearedCookie := findRefreshCookie(t, resp)
	require.Equal(t, -1, clearedCookie.MaxAge)

	resp, _ = doJSONRequest(t, client, http.MethodPost, base+"/auth/refresh", "", []*http.Cookie{cookieALogin}, nil)
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	// Register User B for anti-IDOR cross-user checks
	resp, raw = doJSONRequest(t, client, http.MethodPost, base+"/auth/register", "", nil, map[string]string{
		"email":    "userb@plain.app",
		"password": "katasandi-aman-456",
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var sessB apiSessionPayload
	require.NoError(t, json.Unmarshal(raw, &sessB))

	// 5. #5 GET /projects & #6 POST /projects & #7 PATCH /projects/:id
	resp, raw = doJSONRequest(t, client, http.MethodPost, base+"/projects", sessA.AccessToken, nil, map[string]string{
		"name": "Peluncuran Beta",
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var projRes struct {
		Project model.Project `json:"project"`
	}
	require.NoError(t, json.Unmarshal(raw, &projRes))
	projectID := projRes.Project.ID

	resp, raw = doJSONRequest(t, client, http.MethodPatch, base+"/projects/"+projectID, sessA.AccessToken, nil, map[string]string{
		"name": "Peluncuran Beta V2",
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.NoError(t, json.Unmarshal(raw, &projRes))
	require.Equal(t, "Peluncuran Beta V2", projRes.Project.Name)

	// 6. #10 POST /projects/:id/tasks, #9 GET /projects/:id/tasks, #11 PATCH /tasks/:id, #12 POST /tasks/:id/move
	resp, raw = doJSONRequest(t, client, http.MethodPost, base+"/projects/"+projectID+"/tasks", sessA.AccessToken, nil, map[string]string{
		"title": "Tugas Pertama",
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var taskRes struct {
		Task model.Task `json:"task"`
	}
	require.NoError(t, json.Unmarshal(raw, &taskRes))
	task1 := taskRes.Task
	require.Equal(t, 1024.0, task1.Position)

	resp, raw = doJSONRequest(t, client, http.MethodPost, base+"/projects/"+projectID+"/tasks", sessA.AccessToken, nil, map[string]string{
		"title":    "Tugas Kedua",
		"priority": "high",
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	require.NoError(t, json.Unmarshal(raw, &taskRes))
	task2 := taskRes.Task
	require.Equal(t, 2048.0, task2.Position)

	resp, raw = doJSONRequest(t, client, http.MethodGet, base+"/projects", sessA.AccessToken, nil, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var projectsList struct {
		Projects []model.Project `json:"projects"`
	}
	require.NoError(t, json.Unmarshal(raw, &projectsList))
	require.Len(t, projectsList.Projects, 1)
	require.Equal(t, 2, projectsList.Projects[0].TaskCount)

	resp, raw = doJSONRequest(t, client, http.MethodPatch, base+"/tasks/"+task1.ID, sessA.AccessToken, nil, map[string]string{
		"title":    "Tugas Pertama Revisi",
		"priority": "low",
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.NoError(t, json.Unmarshal(raw, &taskRes))
	require.Equal(t, "Tugas Pertama Revisi", taskRes.Task.Title)
	require.Equal(t, model.TaskPriorityLow, taskRes.Task.Priority)

	resp, raw = doJSONRequest(t, client, http.MethodPost, base+"/tasks/"+task2.ID+"/move", sessA.AccessToken, nil, map[string]any{
		"status":    "doing",
		"after_id":  nil,
		"before_id": nil,
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var moveRes struct {
		Task       model.Task `json:"task"`
		Rebalanced bool       `json:"rebalanced"`
	}
	require.NoError(t, json.Unmarshal(raw, &moveRes))
	require.Equal(t, model.TaskStatusDoing, moveRes.Task.Status)
	require.False(t, moveRes.Rebalanced)

	resp, raw = doJSONRequest(t, client, http.MethodGet, base+"/projects/"+projectID+"/tasks", sessA.AccessToken, nil, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var tasksList struct {
		Tasks []model.Task `json:"tasks"`
	}
	require.NoError(t, json.Unmarshal(raw, &tasksList))
	require.Len(t, tasksList.Tasks, 2)

	// 7. Anti-IDOR: User B accessing or mutating User A's project or tasks must get 404
	idorChecks := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPatch, "/projects/" + projectID, map[string]string{"name": "Hack"}},
		{http.MethodDelete, "/projects/" + projectID, nil},
		{http.MethodGet, "/projects/" + projectID + "/tasks", nil},
		{http.MethodPost, "/projects/" + projectID + "/tasks", map[string]string{"title": "Hack"}},
		{http.MethodPatch, "/tasks/" + task1.ID, map[string]string{"title": "Hack"}},
		{http.MethodPost, "/tasks/" + task1.ID + "/move", map[string]any{"status": "done", "after_id": nil, "before_id": nil}},
		{http.MethodDelete, "/tasks/" + task1.ID, nil},
	}
	for _, tc := range idorChecks {
		resp, raw = doJSONRequest(t, client, tc.method, base+tc.path, sessB.AccessToken, nil, tc.body)
		require.Equal(t, http.StatusNotFound, resp.StatusCode, "expected 404 for %s %s: %s", tc.method, tc.path, string(raw))
	}

	// 8. #13 DELETE /tasks/:id & #8 DELETE /projects/:id
	resp, _ = doJSONRequest(t, client, http.MethodDelete, base+"/tasks/"+task1.ID, sessA.AccessToken, nil, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)

	resp, _ = doJSONRequest(t, client, http.MethodDelete, base+"/projects/"+projectID, sessA.AccessToken, nil, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)

	// 9. Rate limiting on POST /api/v1/auth/login (run last after valid logins succeeded)
	// Note: 1 successful login already occurred earlier, so 9 more attempts fit within the 10/min window.
	for i := 0; i < 9; i++ {
		resp, _ = doJSONRequest(t, client, http.MethodPost, base+"/auth/login", "", nil, map[string]string{
			"email":    "usera@plain.app",
			"password": "salah",
		})
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	}
	resp, raw = doJSONRequest(t, client, http.MethodPost, base+"/auth/login", "", nil, map[string]string{
		"email":    "usera@plain.app",
		"password": "salah",
	})
	require.Equal(t, http.StatusTooManyRequests, resp.StatusCode)
	require.Contains(t, string(raw), string(model.ErrCodeRateLimited))
}
