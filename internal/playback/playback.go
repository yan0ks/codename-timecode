package playback

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/yan0ks/codename-timecode/internal/fragments"
)

var ErrMediaNotFound = errors.New("файл видео недоступен")

type Media struct {
	Name     string
	Modified time.Time
	Content  io.ReadSeekCloser
}

type Playback struct {
	catalog *fragments.Catalog
	files   VideoFileStore
}

func New(catalog *fragments.Catalog, files VideoFileStore) *Playback {
	return &Playback{catalog: catalog, files: files}
}

func (p *Playback) Open(ctx context.Context, id string) (Media, error) {
	video, err := p.catalog.Video(ctx, id)
	if err != nil {
		return Media{}, err
	}
	return p.files.Open(ctx, video.ID)
}
