package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yan0ks/codename-timecode/internal/auth"
	"github.com/yan0ks/codename-timecode/internal/fragments"
)

func TestFragmentWorkflow(t *testing.T) {
	dataFile := filepath.Join(t.TempDir(), "fragments.json")
	app := testApp(t, dataFile)
	viewer := logIn(t, app, "viewer")
	editor := logIn(t, app, "editor")
	pendingPath := "/videos/1/fragments?status=pending"
	publishedPath := "/videos/1/fragments?status=published"
	fragmentPath := "/videos/1/fragments"
	valid := `{"start_seconds":10,"end_seconds":20,"title":" Новый фрагмент "}`

	assertStatus(t, request(app, "POST", fragmentPath, valid, nil), 401)
	assertStatus(t, request(app, "GET", pendingPath, "", viewer), 403)
	assertStatus(t, request(app, "POST", fragmentPath, `{"start_seconds":-1,"end_seconds":10,"title":"Bad"}`, viewer), 400)
	assertStatus(t, request(app, "POST", fragmentPath, `{"start_seconds":10,"end_seconds":61,"title":"Bad"}`, viewer), 400)
	assertStatus(t, request(app, "POST", fragmentPath, `{"end_seconds":20,"title":"Bad"}`, viewer), 400)
	assertStatus(t, request(app, "POST", fragmentPath, valid+`{}`, viewer), 400)
	assertStatus(t, request(app, "POST", "/videos/99/fragments", valid, viewer), 404)

	created := request(app, "POST", fragmentPath, valid, viewer)
	assertStatus(t, created, 201)
	var fragment fragments.Fragment
	decode(t, created, &fragment)
	if fragment.ID == "" || fragment.Status != "pending" || fragment.Title != "Новый фрагмент" {
		t.Fatalf("unexpected created fragment: %+v", fragment)
	}
	mine := request(app, "GET", "/videos/1/fragments?status=mine", "", viewer)
	assertStatus(t, mine, 200)
	var own []fragments.Fragment
	decode(t, mine, &own)
	if len(own) != 1 || own[0].ID != fragment.ID {
		t.Fatalf("unexpected viewer applications: %+v", own)
	}
	mine = request(app, "GET", "/videos/1/fragments?status=mine", "", editor)
	assertStatus(t, mine, 200)
	if mine.Body.String() != "[]\n" {
		t.Fatalf("editor can see another user's applications in mine: %s", mine.Body)
	}
	reviewPath := "/fragments/" + fragment.ID + "/review"
	assertStatus(t, request(app, "PATCH", reviewPath, `{"decision":"approve"}`, viewer), 403)
	assertStatus(t, request(app, "PATCH", reviewPath, `{"decision":"unknown"}`, editor), 400)
	assertStatus(t, request(app, "PATCH", reviewPath, `{"decision":"approve"}`, editor), 200)
	assertStatus(t, request(app, "PATCH", reviewPath, `{"decision":"reject"}`, editor), 409)

	conflict := request(app, "POST", fragmentPath, `{"start_seconds":15,"end_seconds":30,"title":"Пересечение"}`, viewer)
	assertStatus(t, conflict, 201)
	var overlapping fragments.Fragment
	decode(t, conflict, &overlapping)
	overlapPath := "/fragments/" + overlapping.ID + "/review"
	assertStatus(t, request(app, "PATCH", overlapPath, `{"decision":"approve"}`, editor), 409)
	queue := request(app, "GET", pendingPath, "", editor)
	assertStatus(t, queue, 200)
	var pending []fragments.Fragment
	decode(t, queue, &pending)
	if len(pending) != 1 || pending[0].ID != overlapping.ID {
		t.Fatalf("unexpected queue: %+v", pending)
	}
	assertStatus(t, request(app, "PATCH", overlapPath, `{"decision":"reject"}`, editor), 200)

	reopened := testApp(t, dataFile)
	assertStatus(t, request(reopened, "GET", "/me", "", editor), 200)
	published := request(reopened, "GET", publishedPath, "", nil)
	assertStatus(t, published, 200)
	var list []fragments.Fragment
	decode(t, published, &list)
	if len(list) != 2 || list[0].StartSeconds != 0 || list[1].ID != fragment.ID {
		t.Fatalf("unexpected published fragments after reopening: %+v", list)
	}
	queue = request(reopened, "GET", pendingPath, "", logIn(t, reopened, "editor"))
	assertStatus(t, queue, 200)
	if queue.Body.String() != "[]\n" {
		t.Fatalf("unexpected queue after reopening: %s", queue.Body)
	}
}

func TestConcurrentApprovals(t *testing.T) {
	app := testApp(t, filepath.Join(t.TempDir(), "fragments.json"))
	viewer := logIn(t, app, "viewer")
	editor := logIn(t, app, "editor")
	var reviewPaths []string
	for _, body := range []string{
		`{"start_seconds":20,"end_seconds":35,"title":"Первый"}`,
		`{"start_seconds":30,"end_seconds":45,"title":"Второй"}`,
	} {
		rec := request(app, "POST", "/videos/1/fragments", body, viewer)
		assertStatus(t, rec, 201)
		var item fragments.Fragment
		decode(t, rec, &item)
		reviewPaths = append(reviewPaths, "/fragments/"+item.ID+"/review")
	}
	start := make(chan struct{})
	codes := make(chan int, len(reviewPaths))
	var wg sync.WaitGroup
	for _, path := range reviewPaths {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			codes <- request(app, "PATCH", path, `{"decision":"approve"}`, editor).Code
		}()
	}
	close(start)
	wg.Wait()
	close(codes)
	counts := make(map[int]int)
	for code := range codes {
		counts[code]++
	}
	if counts[200] != 1 || counts[409] != 1 {
		t.Fatalf("unexpected review results: %v", counts)
	}
	var published []fragments.Fragment
	decode(t, request(app, "GET", "/videos/1/fragments?status=published", "", nil), &published)
	if len(published) != 2 {
		t.Fatalf("unexpected published fragments: %+v", published)
	}
}

func TestCorrectPublishedFragment(t *testing.T) {
	dataFile := filepath.Join(t.TempDir(), "fragments.json")
	app := testApp(t, dataFile)
	viewer := logIn(t, app, "viewer")
	editor := logIn(t, app, "editor")
	newFragment := request(app, "POST", "/videos/1/fragments", `{"start_seconds":10,"end_seconds":20,"title":"Первая версия"}`, viewer)
	assertStatus(t, newFragment, 201)
	var item fragments.Fragment
	decode(t, newFragment, &item)
	path := "/fragments/" + item.ID
	edit := `{"start_seconds":10,"end_seconds":25,"title":" Исправленная версия "}`
	assertStatus(t, request(app, "PATCH", path, edit, nil), 401)
	assertStatus(t, request(app, "PATCH", path, edit, viewer), 403)
	assertStatus(t, request(app, "DELETE", path, "", viewer), 403)
	assertStatus(t, request(app, "PATCH", path, edit, editor), 409)
	assertStatus(t, request(app, "PATCH", path+"/review", `{"decision":"approve"}`, editor), 200)

	assertStatus(t, request(app, "PATCH", path, `{"start_seconds":9,"end_seconds":22,"title":"Пересечение"}`, editor), 409)
	assertStatus(t, request(app, "PATCH", path, `{"start_seconds":10,"end_seconds":61,"title":"Выход за границы"}`, editor), 400)
	assertStatus(t, request(app, "PATCH", path, `{"start_seconds":10,"end_seconds":25,"title":" "}`, editor), 400)
	edited := request(app, "PATCH", path, edit, editor)
	assertStatus(t, edited, 200)
	var corrected fragments.Fragment
	decode(t, edited, &corrected)
	if corrected.ID != item.ID || corrected.Status != "published" || corrected.EndSeconds != 25 || corrected.Title != "Исправленная версия" {
		t.Fatalf("unexpected corrected fragment: %+v", corrected)
	}
	assertStatus(t, request(app, "DELETE", path, "", nil), 401)
	assertStatus(t, request(app, "DELETE", path, "", editor), 204)
	assertStatus(t, request(app, "PATCH", path, edit, editor), 409)
	assertStatus(t, request(app, "DELETE", "/fragments/unknown", "", editor), 404)

	reopened := testApp(t, dataFile)
	var published []fragments.Fragment
	decode(t, request(reopened, "GET", "/videos/1/fragments?status=published", "", nil), &published)
	if len(published) != 1 || published[0].ID != "1" {
		t.Fatalf("withdrawn fragment stayed published: %+v", published)
	}
	var mine []fragments.Fragment
	decode(t, request(reopened, "GET", "/videos/1/fragments?status=mine", "", viewer), &mine)
	if len(mine) != 1 || mine[0].ID != item.ID || mine[0].Status != "withdrawn" || mine[0].Title != corrected.Title {
		t.Fatalf("unexpected history after withdrawal: %+v", mine)
	}
}

func testApp(t *testing.T, dataFile string) http.Handler {
	t.Helper()
	catalog, err := newDemoCatalog(dataFile)
	if err != nil {
		t.Fatal(err)
	}
	var sessionFile string
	var videoDir string
	if dataFile != "" {
		sessionFile = filepath.Join(filepath.Dir(dataFile), "sessions.json")
		videoDir = filepath.Join(filepath.Dir(dataFile), "videos")
	}
	sessions, err := auth.New(sessionFile, "viewer-test-password", "editor-test-password", false)
	if err != nil {
		t.Fatal(err)
	}
	return newMux("", videoDir, catalog, sessions, nil)
}

func logIn(t *testing.T, app http.Handler, role string) *http.Cookie {
	t.Helper()
	rec := request(app, "POST", "/login", `{"login":"`+role+`","password":"`+role+`-test-password"}`, nil)
	assertStatus(t, rec, 200)
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly {
		t.Fatalf("unexpected session cookies: %v", cookies)
	}
	return cookies[0]
}

func request(app http.Handler, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func assertStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status = %d, want %d. Body: %s", rec.Code, want, rec.Body)
	}
}

func decode(t *testing.T, rec *httptest.ResponseRecorder, target any) {
	t.Helper()
	if err := json.NewDecoder(rec.Body).Decode(target); err != nil {
		t.Fatal(err)
	}
}
