package fragments

import (
	"context"
	"slices"
	"sync"

	"github.com/yan0ks/codename-timecode/internal/storage"
)

type repository struct {
	mu    sync.Mutex
	path  string
	items []Fragment
}

func (r *repository) snapshot(ctx context.Context) ([]Fragment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return slices.Clone(r.items), nil
}

func (r *repository) update(ctx context.Context, edit func([]Fragment) ([]Fragment, error)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	items, err := edit(slices.Clone(r.items))
	if err != nil {
		return err
	}
	if err := storage.SaveJSON(ctx, r.path, items); err != nil {
		return err
	}
	r.items = items
	return nil
}
