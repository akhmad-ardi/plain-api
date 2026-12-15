package model

import (
	"errors"
	"fmt"
	"net/http"
)

// ErrorCode defines the canonical snake_case error code returned by the API.
type ErrorCode string

const (
	ErrCodeValidation  ErrorCode = "validation_failed"
	ErrCodeUnauthorized ErrorCode = "unauthorized"
	ErrCodeNotFound    ErrorCode = "not_found"
	ErrCodeConflict    ErrorCode = "conflict"
	ErrCodeRateLimited ErrorCode = "rate_limited"
	ErrCodeInternal    ErrorCode = "internal_error"
)

// DefaultInternalErrorMessage is the safe fallback message returned for unexpected 500 errors.
const DefaultInternalErrorMessage = "Terjadi kendala pada server. Coba lagi."

var (
	ErrValidation  = errors.New("validation failed")
	ErrUnauthorized = errors.New("unauthorized")
	ErrNotFound    = errors.New("not found")
	ErrConflict    = errors.New("conflict")
	ErrRateLimited = errors.New("rate limited")
	ErrInternal    = errors.New("internal error")
)

// ErrorDetail represents the inner error payload in HTTP error responses.
type ErrorDetail struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

// ErrorResponse represents the uniform JSON error envelope mandated by docs/API_Contract.md.
type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

// NewErrorResponse constructs a uniform ErrorResponse.
func NewErrorResponse(code ErrorCode, message string) ErrorResponse {
	return ErrorResponse{
		Error: ErrorDetail{
			Code:    code,
			Message: message,
		},
	}
}

// AppError pairs a client-safe Indonesian message and HTTP status with an optional internal cause.
type AppError struct {
	Status   int
	Code     ErrorCode
	Message  string
	Sentinel error
	Err      error
}

// Error implements the error interface for server-side logging and debugging.
func (e *AppError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Err)
	}
	return e.Message
}

// Unwrap exposes both the domain sentinel error and internal cause to errors.Is and errors.As.
func (e *AppError) Unwrap() []error {
	errs := make([]error, 0, 2)
	if e.Sentinel != nil {
		errs = append(errs, e.Sentinel)
	}
	if e.Err != nil {
		errs = append(errs, e.Err)
	}
	return errs
}

// NewValidationError creates a 400 validation_failed error.
func NewValidationError(message string) *AppError {
	return &AppError{
		Status:   http.StatusBadRequest,
		Code:     ErrCodeValidation,
		Message:  message,
		Sentinel: ErrValidation,
	}
}

// NewUnauthorizedError creates a 401 unauthorized error.
func NewUnauthorizedError(message string) *AppError {
	return &AppError{
		Status:   http.StatusUnauthorized,
		Code:     ErrCodeUnauthorized,
		Message:  message,
		Sentinel: ErrUnauthorized,
	}
}

// NewNotFoundError creates a 404 not_found error.
func NewNotFoundError(message string) *AppError {
	return &AppError{
		Status:   http.StatusNotFound,
		Code:     ErrCodeNotFound,
		Message:  message,
		Sentinel: ErrNotFound,
	}
}

// NewConflictError creates a 409 conflict error.
func NewConflictError(message string) *AppError {
	return &AppError{
		Status:   http.StatusConflict,
		Code:     ErrCodeConflict,
		Message:  message,
		Sentinel: ErrConflict,
	}
}

// NewRateLimitedError creates a 429 rate_limited error.
func NewRateLimitedError(message string) *AppError {
	return &AppError{
		Status:   http.StatusTooManyRequests,
		Code:     ErrCodeRateLimited,
		Message:  message,
		Sentinel: ErrRateLimited,
	}
}

// NewInternalError creates a 500 internal_error wrapping the internal cause without exposing it to clients.
func NewInternalError(message string, cause error) *AppError {
	if message == "" {
		message = DefaultInternalErrorMessage
	}
	return &AppError{
		Status:   http.StatusInternalServerError,
		Code:     ErrCodeInternal,
		Message:  message,
		Sentinel: ErrInternal,
		Err:      cause,
	}
}

type sentinelMapping struct {
	sentinel error
	status   int
	code     ErrorCode
	message  string
}

var sentinelMappings = []sentinelMapping{
	{
		sentinel: ErrValidation,
		status:   http.StatusBadRequest,
		code:     ErrCodeValidation,
		message:  "Data yang dikirim tidak valid",
	},
	{
		sentinel: ErrUnauthorized,
		status:   http.StatusUnauthorized,
		code:     ErrCodeUnauthorized,
		message:  "Sesi tidak valid. Silakan masuk kembali.",
	},
	{
		sentinel: ErrNotFound,
		status:   http.StatusNotFound,
		code:     ErrCodeNotFound,
		message:  "Data tidak ditemukan",
	},
	{
		sentinel: ErrConflict,
		status:   http.StatusConflict,
		code:     ErrCodeConflict,
		message:  "Data sudah ada",
	},
	{
		sentinel: ErrRateLimited,
		status:   http.StatusTooManyRequests,
		code:     ErrCodeRateLimited,
		message:  "Terlalu banyak percobaan. Coba lagi dalam satu menit.",
	},
	{
		sentinel: ErrInternal,
		status:   http.StatusInternalServerError,
		code:     ErrCodeInternal,
		message:  DefaultInternalErrorMessage,
	},
}

// MapError maps any error into an HTTP status code and a safe ErrorResponse without leaking internals.
func MapError(err error) (int, ErrorResponse) {
	if err == nil {
		return http.StatusInternalServerError, NewErrorResponse(ErrCodeInternal, DefaultInternalErrorMessage)
	}

	var appErr *AppError
	if errors.As(err, &appErr) && appErr != nil && appErr.Status != 0 && appErr.Code != "" {
		msg := appErr.Message
		if msg == "" {
			msg = DefaultInternalErrorMessage
		}
		return appErr.Status, NewErrorResponse(appErr.Code, msg)
	}

	for _, m := range sentinelMappings {
		if errors.Is(err, m.sentinel) {
			return m.status, NewErrorResponse(m.code, m.message)
		}
	}

	return http.StatusInternalServerError, NewErrorResponse(ErrCodeInternal, DefaultInternalErrorMessage)
}
