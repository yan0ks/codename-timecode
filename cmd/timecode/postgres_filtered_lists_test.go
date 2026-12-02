package main

import (
	"context"
	"slices"
	"testing"

	"github.com/yan0ks/codename-timecode/internal/auth"
	"github.com/yan0ks/codename-timecode/internal/fragments"
)

func TestPostgresFragmentListFilters(t *testing.T) {
	ctx := context.Background()
	db := postgresTestDB(t, postgresTestURL(t))
	videos := []fragments.Video{
		{ID: "one", Title: "One", DurationSeconds: 60},
		{ID: "two", Title: "Two", DurationSeconds: 60},
	}
	items := []fragments.Fragment{
		{ID: "published-late", VideoID: "one", StartSeconds: 10, EndSeconds: 20, Status: fragments.StatusPublished, AuthorID: "editor"},
		{ID: "mine-pending", VideoID: "one", StartSeconds: 5, EndSeconds: 12, Status: fragments.StatusPending, AuthorID: "viewer"},
		{ID: "published-early", VideoID: "one", StartSeconds: 0, EndSeconds: 10, Status: fragments.StatusPublished, AuthorID: "viewer"},
		{ID: "other-pending", VideoID: "one", StartSeconds: 3, EndSeconds: 9, Status: fragments.StatusPending, AuthorID: "editor"},
		{ID: "mine-rejected", VideoID: "one", StartSeconds: 14, EndSeconds: 16, Status: fragments.StatusRejected, AuthorID: "viewer"},
		{ID: "other-video", VideoID: "two", StartSeconds: 0, EndSeconds: 10, Status: fragments.StatusPending, AuthorID: "viewer"},
	}
	catalog, err := fragments.OpenPostgresCatalog(ctx, db, videos, items, "")
	if err != nil {
		t.Fatal(err)
	}
	viewer := auth.Principal{ID: "viewer", Role: auth.RoleViewer}
	editor := auth.Principal{ID: "editor", Role: auth.RoleEditor}
	for _, tc := range []struct {
		status, videoID string
		user            auth.Principal
		want            []string
	}{
		{fragments.StatusPublished, "one", auth.Principal{}, []string{"published-early", "published-late"}},
		{fragments.StatusPending, "one", editor, []string{"mine-pending", "other-pending"}},
		{"mine", "one", viewer, []string{"mine-pending", "published-early", "mine-rejected"}},
		{fragments.StatusPublished, "two", auth.Principal{}, []string{}},
	} {
		t.Run(tc.status+"/"+tc.videoID, func(t *testing.T) {
			got, err := catalog.List(ctx, tc.videoID, tc.status, tc.user)
			if err != nil {
				t.Fatal(err)
			}
			ids := make([]string, 0, len(got))
			for _, item := range got {
				ids = append(ids, item.ID)
			}
			if got == nil || !slices.Equal(ids, tc.want) {
				t.Fatalf("fragment IDs = %v, want %v", ids, tc.want)
			}
		})
	}
}
