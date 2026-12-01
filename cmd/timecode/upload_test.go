package main

import (
	"bytes"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/yan0ks/codename-timecode/internal/fragments"
)

func TestVideoUpload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fragments.json")
	testVideoUpload(t, func() http.Handler { return testApp(t, path) })
}

func testVideoUpload(t *testing.T, openApp func() http.Handler) {
	t.Helper()
	app := openApp()
	viewer := logIn(t, app, "viewer")
	editor := logIn(t, app, "editor")
	box := func(name string, payload []byte) []byte {
		var header [8]byte
		binary.BigEndian.PutUint32(header[:4], uint32(len(payload)+8))
		copy(header[4:], name)
		return append(header[:], payload...)
	}
	movieHeader := make([]byte, 100)
	binary.BigEndian.PutUint32(movieHeader[12:16], 1000)
	binary.BigEndian.PutUint32(movieHeader[16:20], 42000)
	handler := make([]byte, 25)
	copy(handler[8:12], "vide")
	track := box("trak", box("mdia", box("hdlr", handler)))
	media := box("ftyp", []byte("isom\x00\x00\x00\x00"))
	media = append(media, box("moov", append(box("mvhd", movieHeader), track...))...)
	media = append(media, box("mdat", []byte{1})...)

	upload := func(path, contentType string, body []byte, cookie *http.Cookie, length int64) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, bytes.NewReader(body))
		req.ContentLength = length
		req.Header.Set("Content-Type", contentType)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}
	const uploadPath = "/videos?title=Second+video"
	const mp4 = "video/mp4"
	size := int64(len(media))
	assertStatus(t, upload(uploadPath, mp4, media, nil, size), 401)
	assertStatus(t, upload(uploadPath, mp4, media, viewer, size), 403)
	assertStatus(t, upload(uploadPath, "text/plain", media, editor, size), 415)
	assertStatus(t, upload(uploadPath, mp4, media, editor, 100<<20+1), 413)
	assertStatus(t, upload("/videos?title=+", mp4, media, editor, size), 400)
	assertStatus(t, upload(uploadPath, mp4, media[:len(media)-1], editor, size-1), 400)
	assertStatus(t, upload(uploadPath, mp4, []byte("not mp4"), editor, 7), 400)
	created := upload(uploadPath, mp4, media, editor, size)
	assertStatus(t, created, 201)
	var video fragments.Video
	decode(t, created, &video)
	if video.Title != "Second video" || video.DurationSeconds != 42 || video.ID == demoVideoID {
		t.Fatalf("uploaded video = %+v", video)
	}
	videoPath := "/videos/" + video.ID
	assertStatus(t, request(app, "POST", videoPath+"/fragments", `{"start_seconds":0,"end_seconds":10,"title":"New"}`, viewer), 201)

	app = openApp()
	var videos []fragments.Video
	decode(t, request(app, "GET", "/videos", "", nil), &videos)
	if len(videos) != 2 || videos[0].ID != demoVideoID || videos[1] != video {
		t.Fatalf("catalog after reopening = %+v", videos)
	}
	var mine []fragments.Fragment
	decode(t, request(app, "GET", videoPath+"/fragments?status=mine", "", viewer), &mine)
	if len(mine) != 1 || mine[0].VideoID != video.ID {
		t.Fatalf("uploaded video's fragments = %+v", mine)
	}
	if rec := request(app, "GET", "/videos/1/fragments?status=mine", "", viewer); rec.Body.String() != "[]\n" {
		t.Fatalf("demo video's fragments = %s", rec.Body)
	}
	req := httptest.NewRequest("GET", video.URL, nil)
	req.Header.Set("Range", "bytes=0-15")
	partial := httptest.NewRecorder()
	app.ServeHTTP(partial, req)
	assertStatus(t, partial, 206)
	if !bytes.Equal(partial.Body.Bytes(), media[:16]) {
		t.Fatal("partial response differs from original file")
	}
}
