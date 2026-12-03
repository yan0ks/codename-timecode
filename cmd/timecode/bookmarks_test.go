package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yan0ks/codename-timecode/internal/annotations"
)

func TestBookmarkWorkflow(t *testing.T) {
	for _, mode := range []string{"JSON", "PostgreSQL"} {
		t.Run(mode, func(t *testing.T) {
			var db *sql.DB
			if mode == "PostgreSQL" {
				db = postgresTestDB(t, postgresTestURL(t))
			}
			dir := t.TempDir()
			open := func() http.Handler {
				t.Helper()
				catalog, err := openDemoCatalog(t.Context(), db, filepath.Join(dir, "fragments.json"))
				if err != nil {
					t.Fatal(err)
				}
				sessions, err := openAuth(t.Context(), db, filepath.Join(dir, "sessions.json"), "viewer-test-password", "editor-test-password", false)
				if err != nil {
					t.Fatal(err)
				}
				bookmarks, err := openBookmarks(db, filepath.Join(dir, "bookmarks.json"), catalog)
				if err != nil {
					t.Fatal(err)
				}
				return newMux("", "", catalog, sessions, bookmarks)
			}
			app := open()
			editor, viewer := logIn(t, app, "editor"), logIn(t, app, "viewer")
			const collection = "/videos/1/bookmarks"
			const inbox = "/videos/1/bookmark-questions"
			const note = `{"start_seconds":0,"end_seconds":60,"title":"Private title","text":"Private note"}`
			const edit = `{"start_seconds":4,"end_seconds":9,"title":"Edited title","text":"Edited note"}`
			const questionBody = `{"text":"Почему здесь берём первые пять секунд?"}`
			const reply = `{"text":"Это граница выбранного примера."}`
			assertStatus(t, request(app, "GET", collection, "", nil), 401)
			assertStatus(t, request(app, "POST", collection, note, viewer), 403)
			assertStatus(t, request(app, "GET", collection, "", editor), 403)
			student := createBookmarkAccount(t, app, editor, "student-a")
			other := createBookmarkAccount(t, app, editor, "student-b")
			for _, body := range []string{
				`{"end_seconds":60,"title":"Missing start"}`,
				`{"start_seconds":0,"end_seconds":61,"title":"Too long"}`,
				`{"start_seconds":10,"end_seconds":10,"title":"No interval"}`,
			} {
				assertStatus(t, request(app, "POST", collection, body, student), 400)
			}
			created := request(app, "POST", collection, note, student)
			assertStatus(t, created, 201)
			var bookmark annotations.Bookmark
			decode(t, created, &bookmark)
			if bookmark.ID == "" || bookmark.StartSeconds != 0 || bookmark.EndSeconds != 60 {
				t.Fatalf("unexpected bookmark: %+v", bookmark)
			}
			assertStatus(t, request(app, "POST", collection, `{"start_seconds":7,"end_seconds":12,"title":"Overlapping range"}`, student), 201)
			item := "/bookmarks/" + bookmark.ID
			for _, method := range []string{"PUT", "DELETE"} {
				assertStatus(t, request(app, method, item, edit, other), 404)
			}
			assertStatus(t, request(app, "POST", item+"/share", "", other), 404)
			assertStatus(t, request(app, "POST", item+"/question", questionBody, other), 404)
			emptyList := request(app, "GET", collection, "", other)
			assertStatus(t, emptyList, 200)
			var others []annotations.Bookmark
			decode(t, emptyList, &others)
			if len(others) != 0 {
				t.Fatal("student can see other accounts' bookmarks")
			}

			share := func() string {
				t.Helper()
				rec := request(app, "POST", item+"/share", "", student)
				assertStatus(t, rec, 201)
				var link struct{ URL string }
				decode(t, rec, &link)
				token, ok := strings.CutPrefix(link.URL, "/#bookmark=")
				if !ok || len(token) != 64 {
					t.Fatalf("unexpected shared link: %q", link.URL)
				}
				return "/shared-bookmarks/" + token
			}
			link := share()
			question := request(app, "POST", item+"/question", questionBody, student)
			assertStatus(t, question, 201)
			assertStatus(t, request(app, "POST", item+"/question", questionBody, student), 409)
			assertStatus(t, request(app, "PUT", item, edit, student), 200)
			assertStatus(t, request(app, "GET", inbox, "", other), 403)
			app = open()
			shared := request(app, "GET", link, "", nil)
			assertStatus(t, shared, 200)
			if shared.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("shared snapshot must not be cached")
			}
			var sharedData map[string]any
			decode(t, shared, &sharedData)
			want := map[string]any{"video_id": "1", "start_seconds": float64(0), "end_seconds": float64(60), "title": "Private title", "text": "Private note"}
			if !reflect.DeepEqual(sharedData, want) {
				t.Fatalf("unexpected public snapshot: %+v", sharedData)
			}
			queue := request(app, "GET", inbox, "", editor)
			assertStatus(t, queue, 200)
			if strings.Contains(queue.Body.String(), "Private") || strings.Contains(queue.Body.String(), "Edited") {
				t.Fatal("teacher received a private bookmark title or note")
			}
			var incoming []annotations.Question
			decode(t, queue, &incoming)
			if len(incoming) != 1 || incoming[0].AuthorID != "student-a" || incoming[0].StartSeconds != 0 || incoming[0].EndSeconds != 60 {
				t.Fatalf("unexpected questions: %+v", incoming)
			}
			answerPath := "/bookmark-questions/" + incoming[0].ID + "/answer"
			assertStatus(t, request(app, "PUT", answerPath, reply, other), 403)
			assertStatus(t, request(app, "PUT", answerPath, reply, editor), 200)
			listed := request(app, "GET", collection, "", student)
			assertStatus(t, listed, 200)
			var own []annotations.Bookmark
			decode(t, listed, &own)
			if len(own) != 2 || own[0].ID != bookmark.ID || own[0].Question == nil || own[0].Question.Answer != "Это граница выбранного примера." {
				t.Fatalf("answer missing on student's bookmark: %+v", own)
			}
			currentLink := share()
			assertStatus(t, request(app, "GET", link, "", nil), 404)
			assertStatus(t, request(app, "DELETE", item+"/share", "", other), 404)
			assertStatus(t, request(app, "GET", currentLink, "", nil), 200)
			assertStatus(t, request(app, "DELETE", item+"/share", "", student), 204)
			assertStatus(t, request(app, "GET", currentLink, "", nil), 404)
			currentLink = share()
			assertStatus(t, request(app, "DELETE", item+"/question", "", other), 404)
			assertStatus(t, request(app, "DELETE", item+"/question", "", student), 204)
			assertStatus(t, request(app, "PUT", answerPath, reply, editor), 404)
			assertStatus(t, request(app, "POST", item+"/question", questionBody, student), 201)
			assertStatus(t, request(app, "PUT", answerPath, reply, editor), 404)
			assertStatus(t, request(app, "DELETE", item, "", student), 204)
			assertStatus(t, request(app, "GET", currentLink, "", nil), 404)
			finalQueue := request(app, "GET", inbox, "", editor)
			assertStatus(t, finalQueue, 200)
			decode(t, finalQueue, &incoming)
			if len(incoming) != 0 {
				t.Fatal("deleting the bookmark left a question in the teacher's list")
			}
		})
	}
}

func createBookmarkAccount(t *testing.T, app http.Handler, editor *http.Cookie, login string) *http.Cookie {
	t.Helper()
	created := request(app, "POST", "/accounts", `{"login":"`+login+`"}`, editor)
	assertStatus(t, created, 201)
	var credentials struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	decode(t, created, &credentials)
	body, err := json.Marshal(credentials)
	if err != nil {
		t.Fatal(err)
	}
	signedIn := request(app, "POST", "/login", string(body), nil)
	assertStatus(t, signedIn, 200)
	return signedIn.Result().Cookies()[0]
}
