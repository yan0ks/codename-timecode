package annotations

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"regexp"
	"strings"

	"github.com/yan0ks/codename-timecode/internal/fragments"
)

type timeRange struct {
	VideoID      string `json:"video_id"`
	StartSeconds int    `json:"start_seconds"`
	EndSeconds   int    `json:"end_seconds"`
}

type Snapshot struct {
	timeRange
	Title string `json:"title"`
	Text  string `json:"text"`
}

type Bookmark struct {
	ID string `json:"id"`
	Snapshot
	Shared   bool      `json:"shared"`
	Question *Question `json:"question,omitempty"`
}

type Question struct {
	ID string `json:"id"`
	timeRange
	AuthorID string `json:"author_id"`
	Text     string `json:"text"`
	Answer   string `json:"answer,omitempty"`
}

type repository interface {
	bookmarks(ctx context.Context, videoID, owner string) ([]Bookmark, error)
	bookmark(ctx context.Context, id, owner string) (Bookmark, error)
	create(ctx context.Context, id, owner string, item Snapshot) error
	update(ctx context.Context, id, owner string, item Snapshot) (Bookmark, error)
	remove(ctx context.Context, id, owner string) error
	setShare(ctx context.Context, id, owner, key string) error
	shared(ctx context.Context, key string) (Snapshot, error)
	createQuestion(ctx context.Context, id, owner, text string) (Question, error)
	removeQuestion(ctx context.Context, id, owner string) error
	questions(ctx context.Context, videoID string) ([]Question, error)
	answer(ctx context.Context, id, text string) (Question, error)
}

type Service struct {
	repo    repository
	catalog *fragments.Catalog
}

type annotationError struct {
	status  int
	code    string
	message string
}

func (e *annotationError) Error() string { return e.message }

var (
	errLoginRequired     = &annotationError{http.StatusUnauthorized, "login_required", "Войдите в аккаунт"}
	errPersonalRequired  = &annotationError{http.StatusForbidden, "personal_account_required", "Действие доступно в личном аккаунте"}
	errEditorRequired    = &annotationError{http.StatusForbidden, "editor_required", "Действие доступно преподавателю"}
	errBookmarkNotFound  = &annotationError{http.StatusNotFound, "bookmark_not_found", "Закладка не найдена"}
	errSharedNotFound    = &annotationError{http.StatusNotFound, "shared_bookmark_not_found", "Ссылка на закладку недоступна"}
	errQuestionNotFound  = &annotationError{http.StatusNotFound, "bookmark_question_not_found", "Вопрос не найден"}
	errQuestionExists    = &annotationError{http.StatusConflict, "bookmark_question_exists", "Вопрос по закладке уже отправлен"}
	errInvalidBounds     = &annotationError{http.StatusBadRequest, "invalid_bounds", "Укажите целые секунды: 0 ≤ начало < конец ≤ длительность видео"}
	errInvalidTitle      = &annotationError{http.StatusBadRequest, "invalid_title", "Название должно содержать от 1 до 160 байт без U+0000"}
	errInvalidNote       = &annotationError{http.StatusBadRequest, "invalid_text", "Заметка должна содержать не более 1000 байт без U+0000"}
	errInvalidQuestion   = &annotationError{http.StatusBadRequest, "invalid_text", "Вопрос должен содержать от 1 до 500 байт без U+0000"}
	errInvalidAnswer     = &annotationError{http.StatusBadRequest, "invalid_text", "Ответ должен содержать от 1 до 1000 байт без U+0000"}
	bookmarkIDPattern    = regexp.MustCompile(`^[a-f0-9]{32}$`)
	bookmarkTokenPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

func randomHex(size int) (string, error) {
	raw := make([]byte, size)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func shareKey(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

func validText(text string, min, max int) bool {
	return len(text) >= min && len(text) <= max && !strings.ContainsRune(text, 0)
}
