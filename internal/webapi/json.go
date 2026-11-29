package webapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
)

const requestIDHeader = "X-Request-ID"
const maxJSONBytes = 8 * 1024

type errorResponse struct {
	Error errorDetails `json:"error"`
}

type errorDetails struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}

func WithRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID(w)
		next.ServeHTTP(w, r)
	})
}

func Decode(w http.ResponseWriter, r *http.Request, target any) bool {
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" {
		Error(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Ожидается Content-Type: application/json")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBytes)
	data, err := io.ReadAll(r.Body)
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		Error(w, http.StatusRequestEntityTooLarge, "body_too_large", "Тело запроса превышает 8 КиБ")
		return false
	}
	if err != nil {
		Error(w, http.StatusBadRequest, "invalid_json", "Не удалось прочитать тело запроса")
		return false
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 || data[0] != '{' {
		Error(w, http.StatusBadRequest, "invalid_json", "Ожидается объект JSON")
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		Error(w, http.StatusBadRequest, "invalid_json", "Некорректный JSON: проверьте поля и их типы")
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		Error(w, http.StatusBadRequest, "invalid_json", "Ожидается один объект JSON")
		return false
	}
	return true
}

func JSON(w http.ResponseWriter, status int, body any) {
	data, err := json.Marshal(body)
	if err != nil {
		slog.Error("encode JSON response", "request_id", requestID(w), "error", err)
		w.Header().Del("Location")
		Error(w, http.StatusInternalServerError, "internal_error", "Внутренняя ошибка сервиса")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if _, err := w.Write(append(data, '\n')); err != nil {
		slog.Error("write JSON response", "request_id", requestID(w), "error", err)
	}
}

func Error(w http.ResponseWriter, status int, code, message string) {
	JSON(w, status, errorResponse{Error: errorDetails{Code: code, Message: message, RequestID: requestID(w)}})
}

func InternalError(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		Error(w, http.StatusServiceUnavailable, "operation_timeout", "Время ожидания операции истекло")
		return
	}
	slog.ErrorContext(r.Context(), "HTTP operation failed",
		"request_id", requestID(w), "method", r.Method, "path", r.URL.Path, "error", err)
	Error(w, http.StatusInternalServerError, "internal_error", "Внутренняя ошибка сервиса")
}

func requestID(w http.ResponseWriter) string {
	if id := w.Header().Get(requestIDHeader); id != "" {
		return id
	}
	id := rand.Text()
	w.Header().Set(requestIDHeader, id)
	return id
}
