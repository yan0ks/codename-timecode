package fragments

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/yan0ks/codename-timecode/internal/auth"
)

func TestFailedWriteLeavesCatalogUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fragments.json")
	catalog, err := OpenCatalog([]Video{{ID: "1", DurationSeconds: 60}}, nil, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	viewer := auth.Principal{ID: "viewer", Role: auth.RoleViewer}
	if _, err := catalog.Submit(t.Context(), "1", viewer, 10, 20, "Demo"); err == nil {
		t.Fatal("submission succeeded with unavailable storage")
	}
	items, err := catalog.List(t.Context(), "1", "mine", viewer)
	if err != nil || len(items) != 0 {
		t.Fatalf("failed write changed the catalog: %+v, error %v", items, err)
	}
}

func TestCanceledSubmissionLeavesCatalogUnchanged(t *testing.T) {
	catalog, err := OpenCatalog([]Video{{ID: "1", DurationSeconds: 60}}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	viewer := auth.Principal{ID: "viewer", Role: auth.RoleViewer}
	if _, err := catalog.Submit(ctx, "1", viewer, 10, 20, "Demo"); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
	items, err := catalog.List(t.Context(), "1", "mine", viewer)
	if err != nil || len(items) != 0 {
		t.Fatalf("canceled submission changed the catalog: %+v, error %v", items, err)
	}
}
