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
	maxTitleLength  = 160
)

var (
	errVideoNotFound    = errors.New("Видео не найдено")
	errFragmentNotFound = errors.New("Заявка не найдена")
	errLoginRequired    = errors.New("Войдите в аккаунт")
	errEditorRequired   = errors.New("Действие доступно редактору")
	errInvalidBounds    = errors.New("Укажите целые секунды: 0 ≤ начало < конец ≤ длительность видео")
	errInvalidTitle     = errors.New("Подпись должна содержать от 1 до 160 символов")
	errInvalidStatus    = errors.New("Допустимые статусы: published, pending, mine")
	errInvalidDecision  = errors.New("Допустимые решения: approve, reject")
	errAlreadyReviewed  = errors.New("По заявке уже принято решение")
	errOverlap          = errors.New("Фрагмент пересекается с опубликованным")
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
	video, exists := c.Video(videoID)
	if !exists {
		return Fragment{}, errVideoNotFound
	}
	if start < 0 || start >= end || end > video.DurationSeconds {
		return Fragment{}, errInvalidBounds
	}
	title = strings.TrimSpace(title)
	if title == "" || len([]rune(title)) > maxTitleLength {
		return Fragment{}, errInvalidTitle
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
	err := c.repo.update(ctx, func(items []Fragment) ([]Fragment, error) {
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
	var result Fragment
	err := c.repo.update(ctx, func(items []Fragment) ([]Fragment, error) {
		for i, item := range items {
			if item.ID != id {
				continue
			}
			if item.Status != StatusPending {
				return nil, errAlreadyReviewed
			}
			item.Status = StatusRejected
			if decision == "approve" {
				for _, other := range items {
					if other.VideoID == item.VideoID && other.Status == StatusPublished &&
						item.StartSeconds < other.EndSeconds && other.StartSeconds < item.EndSeconds {
						return nil, errOverlap
					}
				}
				item.Status = StatusPublished
			}
			items[i] = item
			result = item
			return items, nil
		}
		return nil, errFragmentNotFound
	})
	return result, err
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
