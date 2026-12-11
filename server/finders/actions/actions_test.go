package actions

import (
	"context"
	"testing"

	"github.com/interline-io/transitland-lib/server/model"
	"github.com/stretchr/testify/assert"
)

// Without a FeedManager, the actions that import or fetch return
// ErrNoFeedManager instead of calling the importer or fetcher with nil.
func TestNoFeedManager(t *testing.T) {
	ctx := model.WithConfig(context.Background(), model.Config{})
	_, err := FeedVersionImport(ctx, 1)
	assert.ErrorIs(t, err, ErrNoFeedManager)
	_, err = StaticFetch(ctx, "BA", nil, "")
	assert.ErrorIs(t, err, ErrNoFeedManager)
	err = RTFetch(ctx, "", "BA", "", "realtime_trip_updates")
	assert.ErrorIs(t, err, ErrNoFeedManager)
}
