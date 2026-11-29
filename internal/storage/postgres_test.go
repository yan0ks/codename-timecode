package storage

import (
	"context"
	"strings"
	"testing"
)

func TestInvalidPostgresConfigurationOmitsCredentials(t *testing.T) {
	const marker = "sample-password"
	db, err := OpenPostgres(context.Background(), "postgres://timecode:"+marker+"@localhost:%xy/timecode")
	if db != nil {
		db.Close()
	}
	if err == nil || strings.Contains(err.Error(), marker) {
		t.Fatal("expected a connection error without credentials")
	}
}
