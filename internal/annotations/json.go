package annotations

import (
	"context"
	"errors"
	"maps"
	"sort"
	"sync"

	"github.com/yan0ks/codename-timecode/internal/fragments"
	"github.com/yan0ks/codename-timecode/internal/storage"
)

type storedShare struct {
	Key      string   `json:"key"`
	Snapshot Snapshot `json:"snapshot"`
}

type bookmarkRecord struct {
	ID       string       `json:"id"`
	Owner    string       `json:"owner_id"`
	Snapshot Snapshot     `json:"bookmark"`
	Share    *storedShare `json:"share,omitempty"`
	Question *Question    `json:"question,omitempty"`
}

func (item bookmarkRecord) bookmark() Bookmark {
	return Bookmark{ID: item.ID, Snapshot: item.Snapshot, Shared: item.Share != nil, Question: item.Question}
}

type jsonRepository struct {
	mu      sync.Mutex
	path    string
	records map[string]bookmarkRecord
}

func NewJSON(path string, catalog *fragments.Catalog) (*Service, error) {
	records := make(map[string]bookmarkRecord)
	if _, err := storage.LoadJSON(path, &records); err != nil {
		return nil, err
	}
	if records == nil {
		return nil, errors.New("в хранилище закладок ожидался объект")
	}
	return &Service{repo: &jsonRepository{path: path, records: records}, catalog: catalog}, nil
}

func (r *jsonRepository) bookmarks(ctx context.Context, videoID, owner string) ([]Bookmark, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	items := make([]Bookmark, 0)
	for _, entry := range r.records {
		if entry.Snapshot.VideoID == videoID && entry.Owner == owner {
			items = append(items, entry.bookmark())
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].StartSeconds != items[j].StartSeconds {
			return items[i].StartSeconds < items[j].StartSeconds
		}
		return items[i].ID < items[j].ID
	})
	return items, ctx.Err()
}

func (r *jsonRepository) bookmark(ctx context.Context, id, owner string) (Bookmark, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, found := r.records[id]
	if !found || entry.Owner != owner {
		return Bookmark{}, errBookmarkNotFound
	}
	return entry.bookmark(), ctx.Err()
}

func (r *jsonRepository) create(ctx context.Context, id, owner string, item Snapshot) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.records[id]; exists {
		return errors.New("duplicate bookmark ID")
	}
	next := maps.Clone(r.records)
	next[id] = bookmarkRecord{ID: id, Owner: owner, Snapshot: item}
	return r.save(ctx, next)
}

func (r *jsonRepository) update(ctx context.Context, id, owner string, item Snapshot) (Bookmark, error) {
	entry, err := r.change(ctx, id, owner, func(entry *bookmarkRecord) error {
		item.VideoID = entry.Snapshot.VideoID
		entry.Snapshot = item
		return nil
	})
	return entry.bookmark(), err
}

func (r *jsonRepository) remove(ctx context.Context, id, owner string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, found := r.records[id]
	if !found || entry.Owner != owner {
		return errBookmarkNotFound
	}
	next := maps.Clone(r.records)
	delete(next, id)
	return r.save(ctx, next)
}

func (r *jsonRepository) setShare(ctx context.Context, id, owner, key string) error {
	_, err := r.change(ctx, id, owner, func(entry *bookmarkRecord) error {
		if key == "" {
			entry.Share = nil
		} else {
			entry.Share = &storedShare{Key: key, Snapshot: entry.Snapshot}
		}
		return nil
	})
	return err
}

func (r *jsonRepository) shared(ctx context.Context, key string) (Snapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, entry := range r.records {
		if entry.Share != nil && entry.Share.Key == key {
			return entry.Share.Snapshot, ctx.Err()
		}
	}
	return Snapshot{}, errSharedNotFound
}

func (r *jsonRepository) createQuestion(ctx context.Context, id, owner, text string) (Question, error) {
	entry, err := r.change(ctx, id, owner, func(entry *bookmarkRecord) error {
		if entry.Question != nil {
			return errQuestionExists
		}
		questionID, err := randomHex(16)
		if err != nil {
			return err
		}
		entry.Question = &Question{ID: questionID, AuthorID: owner, timeRange: entry.Snapshot.timeRange, Text: text}
		return nil
	})
	if err != nil {
		return Question{}, err
	}
	return *entry.Question, nil
}

func (r *jsonRepository) removeQuestion(ctx context.Context, id, owner string) error {
	_, err := r.change(ctx, id, owner, func(entry *bookmarkRecord) error {
		entry.Question = nil
		return nil
	})
	return err
}

func (r *jsonRepository) questions(ctx context.Context, videoID string) ([]Question, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	items := make([]Question, 0)
	for _, entry := range r.records {
		if entry.Snapshot.VideoID == videoID && entry.Question != nil {
			items = append(items, *entry.Question)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].StartSeconds != items[j].StartSeconds {
			return items[i].StartSeconds < items[j].StartSeconds
		}
		return items[i].ID < items[j].ID
	})
	return items, ctx.Err()
}

func (r *jsonRepository) answer(ctx context.Context, id, text string) (Question, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for bookmarkID, entry := range r.records {
		if entry.Question == nil || entry.Question.ID != id {
			continue
		}
		question := *entry.Question
		question.Answer = text
		entry.Question = &question
		next := maps.Clone(r.records)
		next[bookmarkID] = entry
		return question, r.save(ctx, next)
	}
	return Question{}, errQuestionNotFound
}

func (r *jsonRepository) change(ctx context.Context, id, owner string, edit func(*bookmarkRecord) error) (bookmarkRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, found := r.records[id]
	if !found || entry.Owner != owner {
		return bookmarkRecord{}, errBookmarkNotFound
	}
	if err := edit(&entry); err != nil {
		return bookmarkRecord{}, err
	}
	next := maps.Clone(r.records)
	next[id] = entry
	return entry, r.save(ctx, next)
}

func (r *jsonRepository) save(ctx context.Context, next map[string]bookmarkRecord) error {
	if err := storage.SaveJSON(ctx, r.path, next); err != nil {
		return err
	}
	r.records = next
	return nil
}
