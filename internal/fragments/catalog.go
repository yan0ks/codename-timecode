package fragments

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/yan0ks/codename-timecode/internal/auth"
	"github.com/yan0ks/codename-timecode/internal/storage"
)

const (
	StatusPending   = "pending"
	StatusPublished = "published"
	StatusRejected  = "rejected"
	StatusWithdrawn = "withdrawn"
	maxTitleLength  = 160
)

var (
	errVideoNotFound     = errors.New("Видео не найдено")
	errFragmentNotFound  = errors.New("Заявка не найдена")
	errLoginRequired     = errors.New("Войдите в аккаунт")
	errEditorRequired    = errors.New("Действие доступно редактору")
	errFragmentForbidden = errors.New("Заявка доступна автору или редактору")
	errInvalidBounds     = errors.New("Укажите целые секунды: 0 ≤ начало < конец ≤ длительность видео")
	errInvalidTitle      = errors.New("Подпись должна содержать от 1 до 160 символов")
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
	videos map[string]Video
	repo   *repository
}

func OpenCatalog(videos []Video, seed []Fragment, path string) (*Catalog, error) {
	videosByID := make(map[string]Video, len(videos))
	for _, video := range videos {
		videosByID[video.ID] = video
	}
	items := slices.Clone(seed)
	found, err := storage.LoadJSON(path, &items)
	if err != nil {
		return nil, err
	}
	if found && items == nil {
		return nil, errors.New("в хранилище заявок ожидался массив")
	}
	return &Catalog{videos: videosByID, repo: &repository{path: path, items: items}}, nil
}

func (c *Catalog) Video(id string) (Video, bool) {
	video, exists := c.videos[id]
	return video, exists
}

func (c *Catalog) Fragment(ctx context.Context, id string, user auth.Principal) (Fragment, error) {
	items, err := c.repo.snapshot(ctx)
	if err != nil {
		return Fragment{}, err
	}
	for _, item := range items {
		if item.ID != id {
			continue
		}
		if item.Status == StatusPublished {
			return item, nil
		}
		if user.ID == "" {
			return Fragment{}, errLoginRequired
		}
		if user.Role != auth.RoleEditor && user.ID != item.AuthorID {
			return Fragment{}, errFragmentForbidden
		}
		return item, nil
	}
	return Fragment{}, errFragmentNotFound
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
	if _, exists := c.Video(videoID); !exists {
		return nil, errVideoNotFound
	}
	items, err := c.repo.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]Fragment, 0)
	for _, item := range items {
		if item.VideoID != videoID {
			continue
		}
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
	title, err := c.validateFragment(videoID, start, end, title)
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
	err = c.repo.update(ctx, func(items []Fragment) ([]Fragment, error) {
		return append(items, created), nil
	})
	return created, err
}

func (c *Catalog) Review(ctx context.Context, id string, user auth.Principal, decision string) (Fragment, error) {
	if err := requireEditor(user); err != nil {
		return Fragment{}, err
	}
	if decision != "approve" && decision != "reject" {
		return Fragment{}, errInvalidDecision
	}
	return c.updateFragment(ctx, id, func(item Fragment, items []Fragment) (Fragment, error) {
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
	return c.updateFragment(ctx, id, func(item Fragment, items []Fragment) (Fragment, error) {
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
		trimmedTitle, err := c.validateFragment(item.VideoID, item.StartSeconds, item.EndSeconds, item.Title)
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
	_, err := c.updateFragment(ctx, id, func(item Fragment, _ []Fragment) (Fragment, error) {
		if item.Status != StatusPublished {
			return Fragment{}, errNotPublished
		}
		item.Status = StatusWithdrawn
		return item, nil
	})
	return err
}

func (c *Catalog) updateFragment(ctx context.Context, id string, change func(Fragment, []Fragment) (Fragment, error)) (Fragment, error) {
	var result Fragment
	err := c.repo.update(ctx, func(items []Fragment) ([]Fragment, error) {
		for i, item := range items {
			if item.ID == id {
				updated, err := change(item, items)
				if err != nil {
					return nil, err
				}
				items[i] = updated
				result = updated
				return items, nil
			}
		}
		return nil, errFragmentNotFound
	})
	if err != nil {
		return Fragment{}, err
	}
	return result, nil
}

func (c *Catalog) validateFragment(videoID string, start, end int, title string) (string, error) {
	video, exists := c.Video(videoID)
	if !exists {
		return "", errVideoNotFound
	}
	if start < 0 || start >= end || end > video.DurationSeconds {
		return "", errInvalidBounds
	}
	title = strings.TrimSpace(title)
	if title == "" || len([]rune(title)) > maxTitleLength {
		return "", errInvalidTitle
	}
	return title, nil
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
