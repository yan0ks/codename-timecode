package webapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJSONEncodingFailureReturns500(t *testing.T) {
	rec := httptest.NewRecorder()
	rec.Header().Set("Location", "/fragments/example")
	JSON(rec, http.StatusCreated, make(chan int))
	if rec.Code != http.StatusInternalServerError || rec.Header().Get("Location") != "" {
		t.Fatalf("response status = %d, Location = %q", rec.Code, rec.Header().Get("Location"))
	}
	var body errorResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "internal_error" || strings.Contains(body.Error.Message, "chan") {
		t.Fatalf("unexpected public error: %+v", body.Error)
	}
}
