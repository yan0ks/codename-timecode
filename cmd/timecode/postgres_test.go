package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yan0ks/codename-timecode/internal/auth"
	"github.com/yan0ks/codename-timecode/internal/fragments"
	"github.com/yan0ks/codename-timecode/internal/storage"
)

func postgresTestURL(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("TIMECODE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TIMECODE_TEST_DATABASE_URL for PostgreSQL integration tests")
	}
	connection, err := url.Parse(dsn)
	if err != nil || (connection.Scheme != "postgres" && connection.Scheme != "postgresql") {
		t.Fatal("TIMECODE_TEST_DATABASE_URL must be a PostgreSQL URL")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	schema := fmt.Sprintf("timecode_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Error(err)
		}
	})
	query := connection.Query()
	query.Set("search_path", schema)
	connection.RawQuery = query.Encode()
	return connection.String()
}

func postgresTestDB(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := storage.MigratePostgres(ctx, db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestPostgresConcurrentModeration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dsn := postgresTestURL(t)
	legacyPath := filepath.Join(t.TempDir(), "fragments.json")
	legacy := `[{"id":"old","video_id":"1","start_seconds":0,"end_seconds":10,"title":"Legacy","status":"published"}]`
	if err := os.WriteFile(legacyPath, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	first, err := newPostgresDemoCatalog(ctx, postgresTestDB(t, dsn), legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	second, err := newPostgresDemoCatalog(ctx, postgresTestDB(t, dsn), legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	legacyItem, err := second.Fragment(ctx, "old", auth.Principal{})
	if err != nil || legacyItem.Title != "Legacy" {
		t.Fatalf("legacy fragment = %+v, error = %v", legacyItem, err)
	}
	viewer := auth.Principal{ID: "viewer", Role: auth.RoleViewer}
	editor := auth.Principal{ID: "editor", Role: auth.RoleEditor}
	a, err := first.Submit(ctx, "1", viewer, 20, 35, "A")
	if err != nil {
		t.Fatal(err)
	}
	b, err := second.Submit(ctx, "1", viewer, 30, 45, "B")
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan int, 2)
	for _, entry := range []struct {
		catalog *fragments.Catalog
		id      string
	}{{first, a.ID}, {second, b.ID}} {
		sessions, err := auth.New("", "viewer-test-password", "editor-test-password", false)
		if err != nil {
			t.Fatal(err)
		}
		app := newMux("", "", entry.catalog, sessions, nil)
		cookie := logIn(t, app, editor.ID)
		go func(app http.Handler, path string, cookie *http.Cookie) {
			<-start
			results <- request(app, "PATCH", path, `{"decision":"approve"}`, cookie).Code
		}(app, "/fragments/"+entry.id+"/review", cookie)
	}
	close(start)
	counts := make(map[int]int)
	for i := 0; i < cap(results); i++ {
		select {
		case code := <-results:
			counts[code]++
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if counts[200] != 1 || counts[409] != 1 {
		t.Fatalf("review statuses = %v", counts)
	}
	published, err := second.List(ctx, "1", fragments.StatusPublished, auth.Principal{})
	if err != nil || len(published) != 2 || published[0].ID != "old" {
		t.Fatalf("published fragments = %+v, error = %v", published, err)
	}
}

func TestPostgresSessionAcrossInstances(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dsn := postgresTestURL(t)
	path := filepath.Join(t.TempDir(), "sessions.json")
	legacy, err := auth.New(path, "viewer-test-password", "editor-test-password", false)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := newDemoCatalog("")
	if err != nil {
		t.Fatal(err)
	}
	legacyCookie := logIn(t, newMux("", "", catalog, legacy, nil), "editor")
	firstDB := postgresTestDB(t, dsn)
	first, err := auth.NewPostgres(ctx, firstDB, path, "viewer-test-password", "editor-test-password", false)
	if err != nil {
		t.Fatal(err)
	}
	secondDB := postgresTestDB(t, dsn)
	second, err := auth.NewPostgres(ctx, secondDB, path, "viewer-test-password", "editor-test-password", false)
	if err != nil {
		t.Fatal(err)
	}
	appA, appB := newMux("", "", catalog, first, nil), newMux("", "", catalog, second, nil)
	assertStatus(t, request(appB, "GET", "/me", "", legacyCookie), 200)
	cookie := logIn(t, appA, "editor")
	me := request(appB, "GET", "/me", "", cookie)
	assertStatus(t, me, 200)
	var user auth.Principal
	decode(t, me, &user)
	if user.Role != auth.RoleEditor || user.ID != "editor" {
		t.Fatalf("session restored as %+v", user)
	}
	assertStatus(t, request(appB, "GET", "/videos/1/fragments?status=pending", "", cookie), 200)
	var rawTokens int
	if err := secondDB.QueryRowContext(ctx, `SELECT count(*) FROM sessions WHERE token_hash = $1`, cookie.Value).Scan(&rawTokens); err != nil || rawTokens != 0 {
		t.Fatalf("stored raw tokens = %d, error = %v", rawTokens, err)
	}
	assertStatus(t, request(appB, "POST", "/logout", "", cookie), 204)
	assertStatus(t, request(appA, "GET", "/me", "", cookie), 401)
	if _, err := secondDB.ExecContext(ctx, `UPDATE sessions SET expires_at = now() - interval '1 second' WHERE user_id = 'editor'`); err != nil {
		t.Fatal(err)
	}
	assertStatus(t, request(appA, "GET", "/me", "", legacyCookie), 401)
}

func TestPostgresVideoUpload(t *testing.T) {
	dsn := postgresTestURL(t)
	videoDir := t.TempDir()
	testVideoUpload(t, func() http.Handler {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		db := postgresTestDB(t, dsn)
		catalog, err := newPostgresDemoCatalog(ctx, db, "")
		if err != nil {
			t.Fatal(err)
		}
		sessions, err := auth.NewPostgres(ctx, db, "", "viewer-test-password", "editor-test-password", false)
		if err != nil {
			t.Fatal(err)
		}
		return newMux("", videoDir, catalog, sessions, nil)
	})
}
