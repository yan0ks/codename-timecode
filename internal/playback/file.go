package playback

import (
	"context"
	"errors"
	"os"
)

type VideoFileStore struct {
	VideoID string
	Path    string
}

func (s VideoFileStore) Open(ctx context.Context, videoID string) (Media, error) {
	if err := ctx.Err(); err != nil {
		return Media{}, err
	}
	if videoID != s.VideoID || s.Path == "" {
		return Media{}, ErrMediaNotFound
	}
	file, err := os.Open(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return Media{}, ErrMediaNotFound
	}
	if err != nil {
		return Media{}, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return Media{}, err
	}
	if !info.Mode().IsRegular() {
		file.Close()
		return Media{}, ErrMediaNotFound
	}
	return Media{Name: info.Name(), Modified: info.ModTime(), Content: file}, nil
}
