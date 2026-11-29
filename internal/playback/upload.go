package playback

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yan0ks/codename-timecode/internal/auth"
	"github.com/yan0ks/codename-timecode/internal/fragments"
)

var (
	ErrLoginRequired  = errors.New("Войдите в аккаунт")
	ErrEditorRequired = errors.New("Действие доступно редактору")
	ErrVideoTitle     = errors.New("Название должно содержать от 1 до 160 символов")
	ErrInvalidMP4     = errors.New("Выберите MP4 с видеодорожкой и длительностью")
)

func (p *Playback) Upload(ctx context.Context, user auth.Principal, title string, body io.Reader) (fragments.Video, error) {
	if user.ID == "" {
		return fragments.Video{}, ErrLoginRequired
	}
	if user.Role != auth.RoleEditor {
		return fragments.Video{}, ErrEditorRequired
	}
	title = strings.TrimSpace(title)
	if title == "" || !utf8.ValidString(title) || utf8.RuneCountInString(title) > 160 || strings.ContainsRune(title, 0) {
		return fragments.Video{}, ErrVideoTitle
	}

	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return fragments.Video{}, err
	}
	id := "v" + hex.EncodeToString(token[:])
	duration, path, err := p.files.save(ctx, id, body)
	if err != nil {
		return fragments.Video{}, err
	}
	video := fragments.Video{ID: id, Title: title, URL: "/videos/" + id + "/media", DurationSeconds: duration}
	if err := p.catalog.AddVideo(ctx, video); err != nil {
		check, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		if _, lookupErr := p.catalog.Video(check, id); errors.Is(lookupErr, fragments.ErrVideoNotFound) {
			return fragments.Video{}, errors.Join(err, os.Remove(path))
		}
		return fragments.Video{}, err
	}
	return video, nil
}

func (s VideoFileStore) save(ctx context.Context, id string, body io.Reader) (int, string, error) {
	if err := os.MkdirAll(s.Dir, 0700); err != nil {
		return 0, "", err
	}
	file, err := os.CreateTemp(s.Dir, ".upload-*")
	if err != nil {
		return 0, "", err
	}
	defer os.Remove(file.Name())
	defer file.Close()

	size, err := io.Copy(file, body)
	if err != nil {
		return 0, "", err
	}
	duration, err := mp4Duration(ctx, file, size)
	if err != nil {
		return 0, "", err
	}
	if err := file.Sync(); err != nil {
		return 0, "", err
	}
	if err := file.Close(); err != nil {
		return 0, "", err
	}
	if err := ctx.Err(); err != nil {
		return 0, "", err
	}
	path := filepath.Join(s.Dir, id+".mp4")
	if err := os.Rename(file.Name(), path); err != nil {
		return 0, "", err
	}
	return duration, path, nil
}
