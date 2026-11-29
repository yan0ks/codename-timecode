package fragments

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/yan0ks/codename-timecode/internal/storage"
)

type fragmentChange func(Video, Fragment, []Fragment) (Fragment, error)

type repository interface {
	video(context.Context, string) (Video, error)
	fragment(context.Context, string) (Fragment, error)
	list(context.Context, string) ([]Fragment, error)
	insert(context.Context, Fragment) error
	change(context.Context, string, fragmentChange) (Fragment, error)
}

type jsonRepository struct {
	mu     sync.Mutex
	path   string
	items  []Fragment
	videos map[string]Video
}

func openJSONRepository(videos []Video, seed []Fragment, path string) (*jsonRepository, error) {
	videosByID := make(map[string]Video, len(videos))
	for _, video := range videos {
		videosByID[video.ID] = video
	}
	items, err := loadFragments(seed, path)
	if err != nil {
		return nil, err
	}
	return &jsonRepository{path: path, items: items, videos: videosByID}, nil
}

func loadFragments(seed []Fragment, path string) ([]Fragment, error) {
	items := slices.Clone(seed)
	found, err := storage.LoadJSON(path, &items)
	if err != nil {
		return nil, err
	}
	if found && items == nil {
		return nil, errors.New("в хранилище заявок ожидался массив")
	}
	return items, nil
}

func (r *jsonRepository) video(ctx context.Context, id string) (Video, error) {
	if err := ctx.Err(); err != nil {
		return Video{}, err
	}
	video, ok := r.videos[id]
	if !ok {
		return Video{}, ErrVideoNotFound
	}
	return video, nil
}

func (r *jsonRepository) fragment(ctx context.Context, id string) (Fragment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Fragment{}, err
	}
	for _, item := range r.items {
		if item.ID == id {
			return item, nil
		}
	}
	return Fragment{}, errFragmentNotFound
}

func (r *jsonRepository) list(ctx context.Context, videoID string) ([]Fragment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var list []Fragment
	for _, item := range r.items {
		if item.VideoID == videoID {
			list = append(list, item)
		}
	}
	return list, nil
}

func (r *jsonRepository) insert(ctx context.Context, item Fragment) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.save(ctx, append(slices.Clone(r.items), item))
}

func (r *jsonRepository) change(ctx context.Context, id string, edit fragmentChange) (Fragment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Fragment{}, err
	}
	for i, item := range r.items {
		if item.ID != id {
			continue
		}
		video, err := r.video(ctx, item.VideoID)
		if err != nil {
			return Fragment{}, err
		}
		updated, err := edit(video, item, r.items)
		if err != nil {
			return Fragment{}, err
		}
		items := slices.Clone(r.items)
		items[i] = updated
		if err := r.save(ctx, items); err != nil {
			return Fragment{}, err
		}
		return updated, nil
	}
	return Fragment{}, errFragmentNotFound
}

func (r *jsonRepository) save(ctx context.Context, items []Fragment) error {
	if err := storage.SaveJSON(ctx, r.path, items); err != nil {
		return err
	}
	r.items = items
	return nil
}
