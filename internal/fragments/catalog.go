package fragments

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/yan0ks/codename-timecode/internal/auth"
)

const (
	StatusPending   = "pending"
	StatusPublished = "published"
	StatusRejected  = "rejected"
	StatusWithdrawn = "withdrawn"
	maxTitleLength  = 160
)

var (
	ErrVideoNotFound     = errors.New("Видео не найдено")
	errFragmentNotFound  = errors.New("Заявка не найдена")
	errLoginRequired     = errors.New("Войдите в аккаунт")
	errEditorRequired    = errors.New("Действие доступно редактору")
	errFragmentForbidden = errors.New("Заявка доступна автору или редактору")
	errInvalidBounds     = errors.New("Укажите целые секунды: 0 ≤ начало < конец ≤ длительность видео")
	errInvalidTitle      = errors.New("Подпись должна содержать от 1 до 160 символов без U+0000")
	errInvalidStatus     = errors.New("Допустимые статусы: published, pending, mine")
	errInvalidDecision   = errors.New("Допустимые решения: approve, reject")
	errAlreadyReviewed   = errors.New("По заявке уже принято решение")
	errNotPublished      = errors.New("Фрагмент уже не опубликован")
	errOverlap           = errors.New("Фрагмент пересекается с опубликованным")
	errEmptyPatch        = errors.New("Укажите хотя бы одно поле для изменения")
)

type Video struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	URL             string `json:"url"`
	DurationSeconds int    `json:"duration_seconds"`
}

type Fragment struct {
	ID           string `json:"id"`
	VideoID      string `json:"video_id"`
	StartSeconds int    `json:"start_seconds"`
	EndSeconds   int    `json:"end_seconds"`
	Title        string `json:"title"`
	Status       string `json:"status"`
	AuthorID     string `json:"author_id,omitempty"`
}

type Catalog struct {
	repo repository
}

func OpenCatalog(videos []Video, seed []Fragment, path string) (*Catalog, error) {
	repo, err := openJSONRepository(videos, seed, path)
	if err != nil {
		return nil, err
	}
	return &Catalog{repo: repo}, nil
}

func (c *Catalog) Video(ctx context.Context, id string) (Video, error) {
	if !validID(id) {
		return Video{}, ErrVideoNotFound
	}
	return c.repo.video(ctx, id)
}

func (c *Catalog) Videos(ctx context.Context) ([]Video, error) {
	return c.repo.listVideos(ctx)
}

func (c *Catalog) AddVideo(ctx context.Context, video Video) error {
	return c.repo.addVideo(ctx, video)
}

func (c *Catalog) Fragment(ctx context.Context, id string, user auth.Principal) (Fragment, error) {
	if !validID(id) {
		return Fragment{}, errFragmentNotFound
	}
	item, err := c.repo.fragment(ctx, id)
	if err != nil {
		return Fragment{}, err
	}
	if item.Status != StatusPublished {
		if user.ID == "" {
			return Fragment{}, errLoginRequired
		}
		if user.Role != auth.RoleEditor && user.ID != item.AuthorID {
			return Fragment{}, errFragmentForbidden
		}
	}
	return item, nil
}

func (c *Catalog) List(ctx context.Context, videoID, status string, user auth.Principal) ([]Fragment, error) {
	switch status {
	case StatusPublished:
	case StatusPending:
		if err := requireEditor(user); err != nil {
			return nil, err
		}
	case "mine":
		if user.ID == "" {
			return nil, errLoginRequired
		}
	default:
		return nil, errInvalidStatus
	}
	if _, err := c.Video(ctx, videoID); err != nil {
		return nil, err
	}
	items, err := c.repo.list(ctx, videoID)
	if err != nil {
		return nil, err
	}
	list := make([]Fragment, 0)
	for _, item := range items {
		if (status == "mine" && item.AuthorID == user.ID) || item.Status == status {
			list = append(list, item)
		}
	}
	if status == StatusPublished {
		sort.SliceStable(list, func(i, j int) bool {
			return list[i].StartSeconds < list[j].StartSeconds
		})
	}
	return list, nil
}

func (c *Catalog) Submit(ctx context.Context, videoID string, user auth.Principal, start, end int, title string) (Fragment, error) {
	if user.ID == "" {
		return Fragment{}, errLoginRequired
	}
	video, err := c.Video(ctx, videoID)
	if err != nil {
		return Fragment{}, err
	}
	title, err = validateFragment(video, start, end, title)
	if err != nil {
		return Fragment{}, err
	}

	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return Fragment{}, err
	}
	created := Fragment{
		ID:           hex.EncodeToString(id[:]),
		VideoID:      videoID,
		StartSeconds: start,
		EndSeconds:   end,
		Title:        title,
		Status:       StatusPending,
		AuthorID:     user.ID,
	}
	if err := c.repo.insert(ctx, created); err != nil {
		return Fragment{}, err
	}
	return created, nil
}

func (c *Catalog) Review(ctx context.Context, id string, user auth.Principal, decision string) (Fragment, error) {
	if err := requireEditor(user); err != nil {
		return Fragment{}, err
	}
	if decision != "approve" && decision != "reject" {
		return Fragment{}, errInvalidDecision
	}
	if !validID(id) {
		return Fragment{}, errFragmentNotFound
	}
	return c.repo.change(ctx, id, func(_ Video, item Fragment, items []Fragment) (Fragment, error) {
		if item.Status != StatusPending {
			return Fragment{}, errAlreadyReviewed
		}
		if decision == "reject" {
			item.Status = StatusRejected
			return item, nil
		}
		if overlapsPublished(item, items) {
			return Fragment{}, errOverlap
		}
		item.Status = StatusPublished
		return item, nil
	})
}

func (c *Catalog) EditPublished(ctx context.Context, id string, user auth.Principal, start, end *int, title *string) (Fragment, error) {
	if err := requireEditor(user); err != nil {
		return Fragment{}, err
	}
	if start == nil && end == nil && title == nil {
		return Fragment{}, errEmptyPatch
	}
	if !validID(id) {
		return Fragment{}, errFragmentNotFound
	}
	return c.repo.change(ctx, id, func(video Video, item Fragment, items []Fragment) (Fragment, error) {
		if item.Status != StatusPublished {
			return Fragment{}, errNotPublished
		}
		if start != nil {
			item.StartSeconds = *start
		}
		if end != nil {
			item.EndSeconds = *end
		}
		if title != nil {
			item.Title = *title
		}
		trimmedTitle, err := validateFragment(video, item.StartSeconds, item.EndSeconds, item.Title)
		if err != nil {
			return Fragment{}, err
		}
		item.Title = trimmedTitle
		if overlapsPublished(item, items) {
			return Fragment{}, errOverlap
		}
		return item, nil
	})
}

func (c *Catalog) WithdrawPublished(ctx context.Context, id string, user auth.Principal) error {
	if err := requireEditor(user); err != nil {
		return err
	}
	if !validID(id) {
		return errFragmentNotFound
	}
	_, err := c.repo.change(ctx, id, func(_ Video, item Fragment, _ []Fragment) (Fragment, error) {
		if item.Status != StatusPublished {
			return Fragment{}, errNotPublished
		}
		item.Status = StatusWithdrawn
		return item, nil
	})
	return err
}

func validateFragment(video Video, start, end int, title string) (string, error) {
	if start < 0 || start >= end || end > video.DurationSeconds {
		return "", errInvalidBounds
	}
	title = strings.TrimSpace(title)
	if title == "" || strings.ContainsRune(title, 0) || utf8.RuneCountInString(title) > maxTitleLength {
		return "", errInvalidTitle
	}
	return title, nil
}

func validID(id string) bool {
	return id != "" && utf8.ValidString(id) && !strings.ContainsRune(id, 0)
}

func overlapsPublished(item Fragment, items []Fragment) bool {
	for _, other := range items {
		if other.ID != item.ID && other.VideoID == item.VideoID && other.Status == StatusPublished &&
			item.StartSeconds < other.EndSeconds && other.StartSeconds < item.EndSeconds {
			return true
		}
	}
	return false
}

func requireEditor(user auth.Principal) error {
	if user.ID == "" {
		return errLoginRequired
	}
	if user.Role != auth.RoleEditor {
		return errEditorRequired
	}
	return nil
}
