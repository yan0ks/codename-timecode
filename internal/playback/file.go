package playback

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
)

var uploadedID = regexp.MustCompile(`^v[0-9a-f]{32}$`)

type VideoFileStore struct {
	VideoID string
	Path    string
	Dir     string
}

func (s VideoFileStore) Open(ctx context.Context, videoID string) (Media, error) {
	if err := ctx.Err(); err != nil {
		return Media{}, err
	}
	var path string
	switch {
	case videoID == s.VideoID:
		path = s.Path
	case s.Dir != "" && uploadedID.MatchString(videoID):
		path = filepath.Join(s.Dir, videoID+".mp4")
	}
	if path == "" {
		return Media{}, ErrMediaNotFound
	}
	file, err := os.Open(path)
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
