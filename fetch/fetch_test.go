package fetch

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/interline-io/transitland-lib/feedmanager"
	"github.com/interline-io/transitland-lib/internal/testdb"
	"github.com/interline-io/transitland-lib/tldb"
	"github.com/stretchr/testify/assert"
)

// TestRecordFeedFetch_LargeResponse records a response over 2 GiB, which
// overflows a 32-bit column.
func TestRecordFeedFetch_LargeResponse(t *testing.T) {
	dburl := os.Getenv("TL_TEST_DATABASE_URL")
	if dburl == "" {
		t.Skip("TL_TEST_DATABASE_URL is not set")
	}
	const size = 2_155_595_192
	testdb.TempPostgresRollback(t, dburl, func(atx tldb.Adapter) {
		feed := testdb.CreateTestFeed(atx, "http://example.com/large.zip")
		opts := Options{FeedID: feed.ID, URLType: "static_current", FeedURL: feed.URLs.StaticCurrent, FetchedAt: time.Now().UTC()}
		result := Result{ResponseCode: 200, ResponseSize: size}
		if err := recordFeedFetch(context.Background(), feedmanager.NewDBFeedManager(atx), &feed, opts, result, fetchDurations{}, ""); err != nil {
			t.Fatal(err)
		}
		var got int
		testdb.ShouldGet(t, atx, &got, `SELECT response_size FROM feed_fetches WHERE feed_id = ?`, feed.ID)
		assert.Equal(t, size, got)
	})
}
