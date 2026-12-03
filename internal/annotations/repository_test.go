package annotations

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestJSONPreservesSnapshotsAcrossBookmarkEditAndRestart(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "annotations.json")
	service, err := NewJSON(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	repo := service.repo
	original := Snapshot{timeRange: timeRange{"video", 2, 8}, Title: "Title", Text: "Private notes"}
	if err := repo.create(ctx, "bookmark", "student", original); err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("a", 64)
	if err := repo.setShare(ctx, "bookmark", "student", shareKey(token)); err != nil {
		t.Fatal(err)
	}
	question, err := repo.createQuestion(ctx, "bookmark", "student", "Why?")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.answer(ctx, question.ID, "Because"); err != nil {
		t.Fatal(err)
	}
	edited := Snapshot{timeRange: timeRange{"video", 3, 10}, Title: "Revised", Text: "More private notes"}
	if _, err := repo.update(ctx, "bookmark", "student", edited); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), token) {
		t.Fatal("snapshot token was written to disk")
	}
	service, err = NewJSON(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	repo = service.repo
	if shared, err := repo.shared(ctx, shareKey(token)); err != nil || shared != original {
		t.Fatalf("shared bookmark = %+v, %v", shared, err)
	}
	teacher, err := repo.questions(ctx, "video")
	if err != nil || len(teacher) != 1 || teacher[0].timeRange != original.timeRange ||
		teacher[0].Text != "Why?" || teacher[0].Answer != "Because" {
		t.Fatalf("teacher questions = %+v, %v", teacher, err)
	}
	bookmark, err := repo.bookmark(ctx, "bookmark", "student")
	if err != nil || bookmark.Snapshot != edited || !bookmark.Shared ||
		bookmark.Question == nil || *bookmark.Question != teacher[0] {
		t.Fatalf("student bookmark = %+v, %v", bookmark, err)
	}
	if _, err := repo.bookmark(ctx, "bookmark", "different-student"); !errors.Is(err, errBookmarkNotFound) {
		t.Fatalf("bookmark accessible to another student: %v", err)
	}
	nextKey := shareKey(strings.Repeat("b", 64))
	if err := repo.setShare(ctx, "bookmark", "student", nextKey); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.shared(ctx, shareKey(token)); !errors.Is(err, errSharedNotFound) {
		t.Fatalf("old share still active: %v", err)
	}
	if err := repo.remove(ctx, "bookmark", "student"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.shared(ctx, nextKey); !errors.Is(err, errSharedNotFound) {
		t.Fatalf("deleted bookmark share still active: %v", err)
	}
	if remaining, err := repo.questions(ctx, "video"); err != nil || len(remaining) != 0 {
		t.Fatalf("deleted bookmark still in teacher list: %+v, %v", remaining, err)
	}
}

func TestJSONOnlyOneConcurrentQuestionIsCreated(t *testing.T) {
	ctx := t.Context()
	service, err := NewJSON("", nil)
	if err != nil {
		t.Fatal(err)
	}
	repo := service.repo
	item := Snapshot{timeRange: timeRange{"video", 0, 8}, Title: "Title"}
	if err := repo.create(ctx, "bookmark", "student", item); err != nil {
		t.Fatal(err)
	}
	var requests sync.WaitGroup
	errorsSeen := make(chan error, 2)
	for range 2 {
		requests.Add(1)
		go func() {
			defer requests.Done()
			_, err := repo.createQuestion(ctx, "bookmark", "student", "Why?")
			errorsSeen <- err
		}()
	}
	requests.Wait()
	close(errorsSeen)
	success, conflict := 0, 0
	for err := range errorsSeen {
		switch {
		case err == nil:
			success++
		case errors.Is(err, errQuestionExists):
			conflict++
		default:
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("created %d, conflicts %d", success, conflict)
	}
}
