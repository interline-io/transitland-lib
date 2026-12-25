package dbfinder

import (
	"context"
	"testing"

	"github.com/interline-io/transitland-lib/server/model"
	"github.com/interline-io/transitland-lib/server/testutil"
	"github.com/interline-io/transitland-lib/tlxy"
	"github.com/stretchr/testify/assert"
)

// Fruitvale's onestop ID changed between BART's versions, and both name its
// stop_id once.
func TestFinder_StopOnestopIDHistory(t *testing.T) {
	ctx := context.Background()
	f := NewFinder(testutil.MustOpenTestDB(t))
	ba := "BA"
	feeds, err := f.FindFeeds(ctx, nil, nil, nil, &model.FeedFilter{OnestopID: &ba})
	if err != nil || len(feeds) != 1 {
		t.Fatalf("feed BA: %v", err)
	}
	got, err := f.StopOnestopIDHistory(ctx, []string{"s-9q9nfsxn67-fruitvale", "s-9q9nfswzpg-fruitvale", "s-0000000000-nowhere"})
	if err != nil {
		t.Fatal(err)
	}
	assert.Equal(t, []model.FeedEntityID{{FeedID: feeds[0].ID, EntityID: "FTVL"}}, got)
}

// Stops that share an id, as a validation's stops do, each get the admin area
// holding their own point.
func TestFinder_StopPlacesByStopID(t *testing.T) {
	f := NewFinder(testutil.MustOpenTestDB(t))
	params := []model.StopPlaceParam{
		{ID: 0, Point: tlxy.Point{Lon: -122.431297, Lat: 37.773972}},
		{ID: 0, Point: tlxy.Point{Lon: -74.132285, Lat: 40.625665}},
		{ID: 0, Point: tlxy.Point{Lon: -94.237, Lat: 26.874}},
	}
	places, errs := f.StopPlacesByStopID(context.Background(), params)
	assert.Nil(t, errs)
	var got []string
	for _, p := range places {
		if p == nil {
			got = append(got, "")
			continue
		}
		got = append(got, *p.Adm1Iso)
	}
	assert.Equal(t, []string{"US-CA", "US-NY", ""}, got)
}
