package sync

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/interline-io/transitland-lib/dmfr"
	"github.com/interline-io/transitland-lib/gtfs"
	"github.com/interline-io/transitland-lib/internal/testdb"
	"github.com/interline-io/transitland-lib/tldb"
	"github.com/interline-io/transitland-lib/tt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// oifTestFeed inserts a feed whose active and materialized version holds one agency
// for each agency_id given, an empty one for an agency without an agency_id.
func oifTestFeed(t *testing.T, atx tldb.Adapter, agencyIDs ...string) dmfr.Feed {
	fv := testdb.CreateTestFeedVersion(atx, "")
	fs := dmfr.FeedState{FeedID: fv.FeedID, ActiveFeedVersionID: tt.NewInt(fv.ID), MaterializedFeedVersionID: tt.NewInt(fv.ID)}
	testdb.ShouldInsert(t, atx, &fs)
	for _, id := range agencyIDs {
		agency := gtfs.Agency{AgencyID: tt.NewString(id), AgencyName: tt.NewString("Agency " + id), AgencyURL: tt.NewUrl("https://example.com"), AgencyTimezone: tt.NewTimezone("America/Los_Angeles")}
		agency.FeedVersionID = fv.ID
		testdb.ShouldInsert(t, atx, &agency)
	}
	feed := dmfr.Feed{}
	testdb.ShouldGet(t, atx, &feed, "select * from current_feeds where id = ?", fv.FeedID)
	return feed
}

// oifTestDBs runs fn against an in-memory SQLite database, then against the
// Postgres database at TL_TEST_DATABASE_URL, in a transaction it rolls back.
func oifTestDBs(t *testing.T, fn func(t *testing.T, atx tldb.Adapter)) {
	t.Run("sqlite", func(t *testing.T) {
		err := testdb.TempSqlite(func(atx tldb.Adapter) error {
			fn(t, atx)
			return nil
		})
		require.NoError(t, err)
	})
	t.Run("postgres", func(t *testing.T) {
		dburl := os.Getenv("TL_TEST_DATABASE_URL")
		if dburl == "" {
			t.Skip("TL_TEST_DATABASE_URL is not set")
		}
		testdb.TempPostgresRollback(t, dburl, func(atx tldb.Adapter) { fn(t, atx) })
	})
}

// oifTestOperator inserts an Atlas operator associated with feed.
func oifTestOperator(t *testing.T, atx tldb.Adapter, feed dmfr.Feed) dmfr.Operator {
	operator := dmfr.Operator{OnestopID: tt.NewString("o-test"), Name: tt.NewString("Test"), File: tt.NewString("test.dmfr.json")}
	operator.AssociatedFeeds = dmfr.OperatorAssociatedFeeds{{FeedOnestopID: tt.NewString(feed.FeedID)}}
	operator.ID = testdb.ShouldInsert(t, atx, &operator)
	return operator
}

// oifTestAgencies returns the database's active agencies of every feed.
func oifTestAgencies(t *testing.T, atx tldb.Adapter) map[int][]FeedAgency {
	agencies, err := ActiveFeedAgencies(context.Background(), atx)
	require.NoError(t, err)
	return agencies
}

func TestGetPlaces(t *testing.T) {
	// Places come back in rank order, each once, so a refreshed row holds the
	// same string from one sync to the next.
	ctx := context.Background()
	oifTestDBs(t, func(t *testing.T, atx tldb.Adapter) {
		feed := oifTestFeed(t, atx, "MB")
		agency := gtfs.Agency{}
		testdb.ShouldGet(t, atx, &agency, "select gtfs_agencies.* from gtfs_agencies join feed_states on feed_states.materialized_feed_version_id = gtfs_agencies.feed_version_id where feed_states.feed_id = ?", feed.ID)
		places := []struct {
			rank float64
			name string
		}{{0.3, "Oakland"}, {0.6, "San Francisco"}, {0.3, "Berkeley"}, {0.3, "Oakland"}, {0.1, "Alameda"}}
		for _, p := range places {
			q := atx.Sqrl().Insert("tl_agency_places").SetMap(map[string]any{
				"feed_version_id": agency.FeedVersionID,
				"agency_id":       agency.ID,
				"rank":            p.rank,
				"count":           1,
				"name":            p.name,
				"adm1name":        "California",
				"adm0name":        "United States",
			})
			qstr, qargs, err := q.ToSql()
			require.NoError(t, err)
			_, err = atx.DBX().ExecContext(ctx, qstr, qargs...)
			require.NoError(t, err)
		}
		got, err := getPlaces(ctx, atx, agency.ID)
		require.NoError(t, err)
		assert.Equal(t, "San Francisco, California, United States / Oakland, California, United States / Berkeley, California, United States", got)
	})
}

func TestUpdateOifs_NullAgencyID(t *testing.T) {
	// An association written before its feed had a version holds a NULL resolved
	// agency id. Once the feed's only agency, which has no agency_id, resolves it
	// to '', the row is rewritten in place, and a later sync changes nothing.
	ctx := context.Background()
	oifTestDBs(t, func(t *testing.T, atx tldb.Adapter) {
		feed := oifTestFeed(t, atx, "")
		operator := oifTestOperator(t, atx, feed)
		prev := dmfr.OperatorAssociatedFeed{OperatorID: tt.NewInt(operator.ID), FeedID: feed.ID, ResolvedOnestopID: tt.NewString("o-test")}
		prevID := testdb.ShouldInsert(t, atx, &prev)

		updated, err := updateOifs(ctx, atx, operator, oifTestAgencies(t, atx))
		require.NoError(t, err)
		assert.True(t, updated)
		count := 0
		testdb.ShouldGet(t, atx, &count, "select count(*) from current_operators_in_feed where id = ? and resolved_gtfs_agency_id = ''", prevID)
		assert.Equal(t, 1, count, "the row now holds ''")
		testdb.ShouldGet(t, atx, &count, "select count(*) from current_operators_in_feed where operator_id = ?", operator.ID)
		assert.Equal(t, 1, count, "rewritten rather than replaced")

		updated, err = updateOifs(ctx, atx, operator, oifTestAgencies(t, atx))
		require.NoError(t, err)
		assert.False(t, updated, "a second sync finds nothing to change")
	})
}

func TestUpdateOifs_Rename(t *testing.T) {
	// A matched row picks up its operator's new name after a rename in Atlas.
	ctx := context.Background()
	oifTestDBs(t, func(t *testing.T, atx tldb.Adapter) {
		feed := oifTestFeed(t, atx, "MB")
		operator := oifTestOperator(t, atx, feed)
		prev := dmfr.OperatorAssociatedFeed{OperatorID: tt.NewInt(operator.ID), FeedID: feed.ID, ResolvedGtfsAgencyID: tt.NewString("MB"), ResolvedOnestopID: tt.NewString("o-test"), ResolvedName: tt.NewString("Old name")}
		prevID := testdb.ShouldInsert(t, atx, &prev)

		updated, err := updateOifs(ctx, atx, operator, oifTestAgencies(t, atx))
		require.NoError(t, err)
		assert.True(t, updated)
		names := []string{}
		testdb.ShouldSelect(t, atx, &names, "select resolved_name from current_operators_in_feed where id = ?", prevID)
		assert.Equal(t, []string{"Test"}, names)

		updated, err = updateOifs(ctx, atx, operator, oifTestAgencies(t, atx))
		require.NoError(t, err)
		assert.False(t, updated, "a second sync finds nothing to change")
	})
}

func TestActiveFeedAgencies(t *testing.T) {
	// A feed's agencies come from its active version alone, each with the
	// onestop id its version's stats gave it, if any.
	ctx := context.Background()
	oifTestDBs(t, func(t *testing.T, atx tldb.Adapter) {
		feed := oifTestFeed(t, atx, "MB", "CT")
		other := oifTestFeed(t, atx, "AC")
		bare := testdb.CreateTestFeed(atx, feed.FeedID+"-bare")
		fvid := 0
		testdb.ShouldGet(t, atx, &fvid, "select active_feed_version_id from feed_states where feed_id = ?", feed.ID)
		osid := dmfr.FeedVersionAgencyOnestopID{EntityID: "MB", OnestopID: "o-test-mb"}
		osid.FeedVersionID = fvid
		_, err := atx.MultiInsert(ctx, []any{&osid})
		require.NoError(t, err)
		// An older version of the feed, which isn't active.
		old := dmfr.FeedVersion{SHA1: feed.FeedID + "-old"}
		old.FeedID = feed.ID
		old.EarliestCalendarDate = tt.NewDate(time.Now())
		old.LatestCalendarDate = tt.NewDate(time.Now())
		old.ID = testdb.ShouldInsert(t, atx, &old)
		oldAgency := gtfs.Agency{AgencyID: tt.NewString("OLD"), AgencyName: tt.NewString("Old"), AgencyURL: tt.NewUrl("https://example.com"), AgencyTimezone: tt.NewTimezone("America/Los_Angeles")}
		oldAgency.FeedVersionID = old.ID
		testdb.ShouldInsert(t, atx, &oldAgency)

		agencies, err := ActiveFeedAgencies(ctx, atx)
		require.NoError(t, err)
		got := map[string]string{}
		for _, a := range agencies[feed.ID] {
			got[a.AgencyID.Val] = a.OnestopID.Val
		}
		assert.Equal(t, map[string]string{"MB": "o-test-mb", "CT": ""}, got)
		if assert.Len(t, agencies[other.ID], 1) {
			assert.Equal(t, "AC", agencies[other.ID][0].AgencyID.Val)
		}
		_, ok := agencies[bare.ID]
		assert.False(t, ok, "a feed with no active version has no entry")
	})
}

func TestFeedUpdateOifs_GeneratedRowBesideAtlasRow(t *testing.T) {
	// A generated row left beside an Atlas row for the same agency is deleted and
	// the Atlas row kept. The generated row is inserted second, so it is also the
	// one the database returns last.
	ctx := context.Background()
	oifTestDBs(t, func(t *testing.T, atx tldb.Adapter) {
		feed := oifTestFeed(t, atx, "MB")
		operator := oifTestOperator(t, atx, feed)
		atlas := dmfr.OperatorAssociatedFeed{OperatorID: tt.NewInt(operator.ID), FeedID: feed.ID, ResolvedGtfsAgencyID: tt.NewString("MB"), ResolvedOnestopID: tt.NewString("o-test")}
		atlasID := testdb.ShouldInsert(t, atx, &atlas)
		generated := dmfr.OperatorAssociatedFeed{FeedID: feed.ID, ResolvedGtfsAgencyID: tt.NewString("MB"), ResolvedOnestopID: tt.NewString("o-test")}
		testdb.ShouldInsert(t, atx, &generated)

		updated, err := feedUpdateOifs(ctx, atx, feed, oifTestAgencies(t, atx)[feed.ID])
		require.NoError(t, err)
		assert.True(t, updated)
		ids := []int{}
		testdb.ShouldSelect(t, atx, &ids, "select id from current_operators_in_feed where feed_id = ?", feed.ID)
		assert.Equal(t, []int{atlasID}, ids)
	})
}

func TestFeedUpdateOifs_HiddenOperatorRow(t *testing.T) {
	// A soft-deleted operator's row in the rebuilt feed gives way to a generated
	// row. Its row in a feed this sync doesn't rebuild stays.
	ctx := context.Background()
	oifTestDBs(t, func(t *testing.T, atx tldb.Adapter) {
		feed := oifTestFeed(t, atx, "MB")
		other := oifTestFeed(t, atx, "MB")
		operator := dmfr.Operator{OnestopID: tt.NewString("o-gone"), Name: tt.NewString("Gone"), File: tt.NewString("test.dmfr.json"), DeletedAt: tt.NewTime(time.Now())}
		operator.ID = testdb.ShouldInsert(t, atx, &operator)
		for _, feedID := range []int{feed.ID, other.ID} {
			hidden := dmfr.OperatorAssociatedFeed{OperatorID: tt.NewInt(operator.ID), FeedID: feedID, ResolvedGtfsAgencyID: tt.NewString("MB"), ResolvedOnestopID: tt.NewString("o-gone")}
			testdb.ShouldInsert(t, atx, &hidden)
		}

		updated, err := feedUpdateOifs(ctx, atx, feed, oifTestAgencies(t, atx)[feed.ID])
		require.NoError(t, err)
		assert.True(t, updated)
		rows := []dmfr.OperatorAssociatedFeed{}
		testdb.ShouldSelect(t, atx, &rows, "select * from current_operators_in_feed where feed_id = ?", feed.ID)
		if assert.Len(t, rows, 1) {
			assert.False(t, rows[0].OperatorID.Valid, "a generated row")
			assert.Equal(t, "MB", rows[0].ResolvedGtfsAgencyID.Val)
		}
		count := 0
		testdb.ShouldGet(t, atx, &count, "select count(*) from current_operators_in_feed where feed_id = ? and operator_id = ?", other.ID, operator.ID)
		assert.Equal(t, 1, count, "the other feed's row stays")
	})
}
