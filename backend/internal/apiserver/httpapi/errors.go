package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/mmoldabe-dev/QOR/backend/internal/gen/api"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

var errNotImplemented = apperr.New(apperr.NotImplemented, "not_implemented", "this operation is not implemented yet")

var statusByKind = map[apperr.Kind]int{
	apperr.Validation:      http.StatusBadRequest,
	apperr.Unauthenticated: http.StatusUnauthorized,
	apperr.Forbidden:       http.StatusForbidden,
	apperr.NotFound:        http.StatusNotFound,
	apperr.Conflict:        http.StatusConflict,
	apperr.Gone:            http.StatusGone,
	apperr.RateLimited:     http.StatusTooManyRequests,
	apperr.NotImplemented:  http.StatusNotImplemented,
	apperr.Unprocessable:   http.StatusUnprocessableEntity,
	apperr.Unavailable:     http.StatusServiceUnavailable,
}

// writeProblem отвечает в формате RFC 9457. Внутренние ошибки наружу не показываются.
func writeProblem(w http.ResponseWriter, status int, code, detail string) {
	problem := api.Problem{
		Type:   "https://qor.app/problems/" + code,
		Title:  http.StatusText(status),
		Status: int32(status),
		Code:   code,
	}
	if detail != "" {
		problem.Detail = &detail
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(problem)
}

// errorHandler превращает ошибки обработчиков в problem+json.
func errorHandler(logger *slog.Logger) func(http.ResponseWriter, *http.Request, error) {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		if appErr, ok := apperr.As(err); ok {
			status := statusByKind[appErr.Kind]
			if status == 0 {
				status = http.StatusInternalServerError
			}
			if appErr.Kind == apperr.RateLimited {
				w.Header().Set("Retry-After", "60")
			}
			writeProblem(w, status, appErr.Code, appErr.Message)
			return
		}
		logger.ErrorContext(r.Context(), "unhandled error", "error", err, "route", r.Pattern)
		writeProblem(w, http.StatusInternalServerError, "internal_error", "")
	}
}

// requestErrorHandler отвечает на запросы, которые не прошли разбор или проверку формата.
func requestErrorHandler(w http.ResponseWriter, _ *http.Request, err error) {
	var maxBytes *http.MaxBytesError
	if errors.As(err, &maxBytes) {
		writeProblem(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body is too large")
		return
	}
	writeProblem(w, http.StatusBadRequest, "validation_failed", "request is malformed")
}
