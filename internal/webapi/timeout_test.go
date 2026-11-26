package webapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInternalErrorUsesRequestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "/me", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	InternalError(rec, req, errors.New("database query canceled"))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "operation_timeout") {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}
