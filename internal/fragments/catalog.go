package fragments

import (
	"slices"
	"sort"
)

const StatusPublished = "published"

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
}

type Catalog struct {
	videos    map[string]Video
	fragments []Fragment
}

func NewCatalog(videos []Video, fragments []Fragment) *Catalog {
	videosByID := make(map[string]Video, len(videos))
	for _, video := range videos {
		videosByID[video.ID] = video
	}
	return &Catalog{videos: videosByID, fragments: slices.Clone(fragments)}
}

func (c *Catalog) Video(id string) (Video, bool) {
	video, exists := c.videos[id]
	return video, exists
}

func (c *Catalog) Published(videoID string) ([]Fragment, bool) {
	if _, exists := c.Video(videoID); !exists {
		return nil, false
	}

	published := make([]Fragment, 0)
	for _, fragment := range c.fragments {
		if fragment.VideoID == videoID && fragment.Status == StatusPublished {
			published = append(published, fragment)
		}
	}
	sort.Slice(published, func(i, j int) bool {
		return published[i].StartSeconds < published[j].StartSeconds
	})
	return published, true
}
