package sync

import (
	"context"
	"slices"
	"testing"

	"github.com/interline-io/transitland-lib/dmfr"
	"github.com/interline-io/transitland-lib/gtfs"
	"github.com/interline-io/transitland-lib/internal/feedstate"
	"github.com/interline-io/transitland-lib/internal/testdb"
	"github.com/interline-io/transitland-lib/internal/testpath"
	"github.com/interline-io/transitland-lib/internal/testutil"
	"github.com/interline-io/transitland-lib/tldb"
	"github.com/interline-io/transitland-lib/tt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Full tests
func TestSync(t *testing.T) {
	ctx := context.TODO()
	err := testdb.TempSqlite(func(atx tldb.Adapter) error {
		// Create a feed we will check is soft-deleted
		testdb.CreateTestFeed(atx, "caltrain")
		// Import
		regs := []string{
			testpath.RelPath("testdata/dmfr/rtfeeds.dmfr.json"),
			testpath.RelPath("testdata/dmfr/bayarea-local.dmfr.json"),
		}
		opts := Options{
			Filenames:  regs,
			HideUnseen: true,
		}
		found, err := Sync(ctx, atx, oifTestAgencies(t, atx), opts)
		if err != nil {
			t.Error(err)
		}
		// Check results
		expect := map[int]bool{}
		for _, i := range found.FeedIDs {
			expect[i] = true
		}
		tlfeeds := []dmfr.Feed{}
		testdb.ShouldSelect(t, atx, &tlfeeds, "SELECT * FROM current_feeds WHERE deleted_at IS NULL")
		if len(tlfeeds) != len(expect) {
			t.Errorf("got %d feeds, expect %d", len(tlfeeds), len(expect))
		}
		for _, tlfeed := range tlfeeds {
			if _, ok := expect[tlfeed.ID]; !ok {
				t.Errorf("did not find feed %s", tlfeed.FeedID)
			}
		}
		hf := dmfr.Feed{}
		testdb.ShouldGet(t, atx, &hf, "SELECT * FROM current_feeds WHERE onestop_id = ?", "caltrain")
		if !hf.DeletedAt.Valid {
			t.Errorf("expected DeletedAt to be non-nil")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSync_Update(t *testing.T) {
	ctx := context.TODO()
	err := testdb.TempSqlite(func(atx tldb.Adapter) error {
		// Create existing feed
		exposid := "f-c20-trimet"
		tlfeed := dmfr.Feed{}
		tlfeed.URLs.StaticCurrent = "http://example.com"
		tlfeed.FeedID = exposid
		tlfeed.ID = testdb.ShouldInsert(t, atx, &tlfeed)
		var err error
		// Import
		regs := []string{testpath.RelPath("testdata/dmfr/rtfeeds.dmfr.json")}
		opts := Options{
			Filenames: regs,
		}
		if _, err = Sync(ctx, atx, oifTestAgencies(t, atx), opts); err != nil {
			t.Error(err)
		}
		// Check Updated values
		testdb.ShouldFind(t, atx, &tlfeed)
		expurl := "https://developer.trimet.org/schedule/gtfs.zip"
		if tlfeed.URLs.StaticCurrent != expurl {
			t.Errorf("got '%s' expected '%s'", tlfeed.URLs.StaticCurrent, expurl)
		}
		// Check Preserved values
		if tlfeed.FeedID != exposid {
			t.Errorf("got %s expected %s", tlfeed.FeedID, exposid)
		}
		// Check File
		expFile := "rtfeeds.dmfr.json"
		if tlfeed.File != expFile {
			t.Errorf("got '%s' expected '%s'", tlfeed.File, expFile)
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
}

func TestSync_SuppliedAgencies(t *testing.T) {
	// A feed's generated operators come from the agencies Sync is given, even
	// when the database holds none for the feed.
	ctx := context.Background()
	oifTestDBs(t, func(t *testing.T, atx tldb.Adapter) {
		feed := oifTestFeed(t, atx)
		require.Empty(t, oifTestAgencies(t, atx)[feed.ID], "the database holds no agencies for the feed")
		agency := FeedAgency{Agency: gtfs.Agency{AgencyID: tt.NewString("MB"), AgencyName: tt.NewString("Agency MB")}}
		opts := Options{Registries: []*dmfr.Registry{{Feeds: []dmfr.Feed{feed}}}}
		_, err := Sync(ctx, atx, map[int][]FeedAgency{feed.ID: {agency}}, opts)
		require.NoError(t, err)
		rows := []dmfr.OperatorAssociatedFeed{}
		testdb.ShouldSelect(t, atx, &rows, "select * from current_operators_in_feed where feed_id = ?", feed.ID)
		if assert.Len(t, rows, 1) {
			assert.False(t, rows[0].OperatorID.Valid, "a generated row")
			assert.Equal(t, "MB", rows[0].ResolvedGtfsAgencyID.Val)
		}
	})
}

// Unit tests
func TestUpdateFeed(t *testing.T) {
	ctx := context.TODO()
	t.Run("New", func(t *testing.T) {
		err := testdb.TempSqlite(func(atx tldb.Adapter) error {
			rfeed := dmfr.Feed{}
			rfeed.FeedID = "caltrain"
			rfeed.Spec = "gtfs"
			rfeed.URLs.StaticCurrent = "http://example.com/caltrain.zip"
			rfeed.License.UseWithoutAttribution = "yes"
			rfeed.Authorization.ParamName = "test"
			rfeed.Languages = dmfr.FeedLanguages{"en"}
			feedid, found, _, err := UpdateFeed(ctx, atx, rfeed, nil)
			if err != nil {
				t.Error(err)
			}
			if found {
				t.Errorf("expected new feed")
			}
			//
			dfeed := dmfr.Feed{}
			testdb.ShouldGet(t, atx, &dfeed, "SELECT * FROM current_feeds WHERE id = ?", feedid)
			if a, b := dfeed.FeedID, rfeed.FeedID; a != b {
				t.Errorf("got %s expect %s", a, b)
			}
			if a, b := dfeed.Spec, rfeed.Spec; a != b {
				t.Errorf("got %s expect %s", a, b)
			}
			if a, b := dfeed.URLs.StaticCurrent, rfeed.URLs.StaticCurrent; a != b {
				t.Errorf("got %s expect %s", a, b)
			}
			if a, b := dfeed.License.UseWithoutAttribution, rfeed.License.UseWithoutAttribution; a != b {
				t.Errorf("got %s expect %s", a, b)
			}
			if a, b := dfeed.Authorization.ParamName, rfeed.Authorization.ParamName; a != b {
				t.Errorf("got %s expect %s", a, b)
			}
			if a, b := dfeed.Languages, rfeed.Languages; len(a) != len(b) || len(b) == 0 {
				t.Errorf("got %d expect %d", len(a), len(b))
			} else if a, b := dfeed.Languages[0], rfeed.Languages[0]; a != b {
				t.Errorf("got %s expect %s", a, b)
			}
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	})
	t.Run("Update", func(t *testing.T) {
		err := testdb.TempSqlite(func(atx tldb.Adapter) error {
			rfeed := dmfr.Feed{}
			rfeed.FeedID = "caltrain"
			rfeed.Name = tt.NewString("An Updated Name")
			feedid, found, _, err := UpdateFeed(ctx, atx, rfeed, nil)
			if err != nil {
				t.Error(err)
			}
			if found == true {
				t.Errorf("expected new feed")
			}
			// Reload
			testdb.ShouldGet(t, atx, &rfeed, "SELECT * FROM current_feeds WHERE id = ?", feedid)
			//
			dfeed := dmfr.Feed{}
			dfeed.FeedID = "caltrain"
			feedid2, found2, _, err2 := UpdateFeed(ctx, atx, dfeed, nil)
			if err2 != nil {
				t.Error(err)
			}
			if feedid2 != feedid {
				t.Errorf("got %d expect %d", feedid2, feedid)
			}
			if found2 == false {
				t.Errorf("expected updated feed")
			}
			// Reload
			testdb.ShouldGet(t, atx, &dfeed, "SELECT * FROM current_feeds WHERE id = ?", feedid2)
			// Test
			if a, b := dfeed.FeedID, rfeed.FeedID; a != b {
				t.Errorf("got %s expect %s", a, b)
			}
			if a, b := dfeed.CreatedAt, rfeed.CreatedAt; !a.Equal(b) {
				t.Errorf("expected %s got %s", a, b)
			}
			if a, b := dfeed.UpdatedAt, rfeed.UpdatedAt; !a.After(b) {
				t.Errorf("expected updated_at %s to be greater than %s", a, b)
			}
			if !(dfeed.DeletedAt.IsZero() || dfeed.DeletedAt.Valid) {
				t.Errorf("expected deleted_at to be null, got %s %t", dfeed.DeletedAt.Val, dfeed.DeletedAt.Valid)
			}
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	})
}

func TestUpdateFeed_ExcludeFromGlobal(t *testing.T) {
	// Each sync applies the feed's exclude_from_global_query tag: the feed keeps
	// its active version, and its materialized version follows the tag.
	ctx := context.Background()
	oifTestDBs(t, func(t *testing.T, atx tldb.Adapter) {
		fv := testdb.CreateTestFeedVersion(atx, "")
		agency := gtfs.Agency{AgencyID: tt.NewString("MB"), AgencyName: tt.NewString("Agency MB"), AgencyURL: tt.NewUrl("https://example.com"), AgencyTimezone: tt.NewTimezone("America/Los_Angeles")}
		agency.FeedVersionID = fv.ID
		testdb.ShouldInsert(t, atx, &agency)
		feed := dmfr.Feed{}
		testdb.ShouldGet(t, atx, &feed, "select * from current_feeds where id = ?", fv.FeedID)
		excluded := tt.Tags{Option: tt.NewOption(map[string]string{"exclude_from_global_query": "true"})}
		syncFeed := func(tags tt.Tags) bool {
			t.Helper()
			feed.Tags = tags
			_, _, updated, err := UpdateFeed(ctx, atx, feed, nil)
			require.NoError(t, err)
			return updated
		}
		check := func(exclude bool, materialized tt.Int, agencies int) {
			t.Helper()
			fs := dmfr.FeedState{}
			testdb.ShouldGet(t, atx, &fs, "select * from feed_states where feed_id = ?", fv.FeedID)
			assert.Equal(t, exclude, fs.ExcludeFromGlobal)
			assert.Equal(t, tt.NewInt(fv.ID), fs.ActiveFeedVersionID)
			assert.Equal(t, materialized, fs.MaterializedFeedVersionID)
			count := 0
			testdb.ShouldGet(t, atx, &count, "select count(*) from tl_materialized_active_agencies where feed_version_id = ?", fv.ID)
			assert.Equal(t, agencies, count)
		}
		// Syncing the tagged feed excludes it, so its version activates unmaterialized.
		syncFeed(excluded)
		require.NoError(t, feedstate.NewManager(atx).ActivateFeedVersion(ctx, fv.ID))
		check(true, tt.Int{}, 0)
		// Clearing the tag materializes the active version.
		syncFeed(tt.Tags{})
		check(false, tt.NewInt(fv.ID), 1)
		// Restoring the tag dematerializes the version again.
		syncFeed(excluded)
		check(true, tt.Int{}, 0)
		// A sync that leaves the feed's row unchanged still applies its tag.
		require.NoError(t, feedstate.NewManager(atx).SetExcludeFromGlobal(ctx, fv.FeedID, false))
		check(false, tt.NewInt(fv.ID), 1)
		assert.True(t, syncFeed(excluded), "a changed exclusion counts as an update")
		check(true, tt.Int{}, 0)
	})
}

func TestSync_ExcludeFromGlobalOperators(t *testing.T) {
	// Operators follow a change to a feed's exclude_from_global_query tag in the
	// same sync: an excluded feed's agencies resolve no operator.
	ctx := context.Background()
	oifTestDBs(t, func(t *testing.T, atx tldb.Adapter) {
		feed := oifTestFeed(t, atx, "MB", "CT")
		operator := dmfr.Operator{OnestopID: tt.NewString("o-test"), Name: tt.NewString("Test")}
		operator.AssociatedFeeds = dmfr.OperatorAssociatedFeeds{{FeedOnestopID: tt.NewString(feed.FeedID), GtfsAgencyID: tt.NewString("MB")}}
		excluded := tt.Tags{Option: tt.NewOption(map[string]string{"exclude_from_global_query": "true"})}
		// syncTags syncs the feed with tags and returns its operator rows, each as
		// "atlas" or "generated" and the agency_id it resolves.
		syncTags := func(tags tt.Tags) []string {
			t.Helper()
			feed.Tags = tags
			opts := Options{Registries: []*dmfr.Registry{{Feeds: []dmfr.Feed{feed}, Operators: []dmfr.Operator{operator}}}}
			_, err := Sync(ctx, atx, oifTestAgencies(t, atx), opts)
			require.NoError(t, err)
			rows := []dmfr.OperatorAssociatedFeed{}
			testdb.ShouldSelect(t, atx, &rows, "select * from current_operators_in_feed where feed_id = ?", feed.ID)
			got := []string{}
			for _, row := range rows {
				kind := "generated"
				if row.OperatorID.Valid {
					kind = "atlas"
				}
				got = append(got, kind+":"+row.ResolvedGtfsAgencyID.Val)
			}
			slices.Sort(got)
			return got
		}
		// The Atlas operator claims MB, and CT gets a generated operator.
		assert.Equal(t, []string{"atlas:MB", "generated:CT"}, syncTags(tt.Tags{}))
		// Excluding the feed leaves the Atlas operator without an agency, and CT without an operator.
		assert.Equal(t, []string{"atlas:"}, syncTags(excluded))
		// Including the feed again restores both.
		assert.Equal(t, []string{"atlas:MB", "generated:CT"}, syncTags(tt.Tags{}))
	})
}

func TestHideUnseedFeeds(t *testing.T) {
	ctx := context.TODO()
	err := testdb.TempSqlite(func(atx tldb.Adapter) error {
		feedids := []string{"caltrain", "seen"}
		fids := []int{}
		for _, feedid := range feedids {
			f := testdb.CreateTestFeed(atx, feedid)
			fids = append(fids, f.ID)
		}
		expseen := fids[0:1]
		expunseen := fids[1:]
		count, err := HideUnseedFeeds(ctx, atx, expseen)
		if err != nil {
			t.Error(err)
		}
		if count != len(expunseen) {
			t.Errorf("got %d expect %d", count, len(expunseen))
		}
		// check soft deleted
		seen := []int{}
		testdb.ShouldSelect(t, atx, &seen, "SELECT id FROM current_feeds WHERE deleted_at IS NULL")
		if !testutil.CompareSliceInt(seen, expseen) {
			t.Errorf("%v != %v", seen, expseen)
		}
		unseen := []int{}
		testdb.ShouldSelect(t, atx, &unseen, "SELECT id FROM current_feeds WHERE deleted_at IS NOT NULL")
		if !testutil.CompareSliceInt(unseen, expunseen) {
			t.Errorf("%v != %v", unseen, expunseen)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestUpdateOperator(t *testing.T) {
	ctx := context.TODO()
	t.Run("New", func(t *testing.T) {
		err := testdb.TempSqlite(func(atx tldb.Adapter) error {
			// Import
			regs := []string{
				testpath.RelPath("testdata/dmfr/rtfeeds.dmfr.json"),
			}
			opts := Options{
				Filenames:  regs,
				HideUnseen: true,
			}
			found, err := Sync(ctx, atx, oifTestAgencies(t, atx), opts)
			if err != nil {
				t.Error(err)
			}
			// Check results
			expect := map[int]bool{}
			for _, i := range found.OperatorIDs {
				expect[i] = true
			}
			tlops := []dmfr.Operator{}
			testdb.ShouldSelect(t, atx, &tlops, "SELECT * FROM current_operators WHERE deleted_at IS NULL")
			if len(tlops) == 0 {
				t.Errorf("got no operators")
			}
			if len(tlops) != len(expect) {
				t.Errorf("got %d operators, expect %d", len(tlops), len(expect))
			}
			for _, tlop := range tlops {
				if _, ok := expect[tlop.ID]; !ok {
					t.Errorf("did not find feed %s", tlop.OnestopID.Val)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Update", func(t *testing.T) {
		err := testdb.TempSqlite(func(atx tldb.Adapter) error {
			regs := []string{
				testpath.RelPath("testdata/dmfr/rtfeeds.dmfr.json"),
			}
			opts := Options{Filenames: regs}
			found, err := Sync(ctx, atx, oifTestAgencies(t, atx), opts)
			if err != nil {
				t.Error(err)
			}
			// Manual update so we can test operator updates
			newFile := "test.dmfr.json"
			_ = found
			if _, err := atx.DBX().ExecContext(ctx, "update current_operators set file = ? where onestop_id = ?", newFile, "o-mbta"); err != nil {
				t.Fatal(err)
			}
			// Check updated
			tlops := []dmfr.Operator{}
			testdb.ShouldSelect(t, atx, &tlops, "SELECT * FROM current_operators WHERE deleted_at IS NULL")
			if len(tlops) == 0 {
				t.Errorf("got no operators")
			}
			if tlops[0].File.Val != newFile {
				t.Errorf("did not get updated file value, got '%s' expected '%s'", tlops[0].File.Val, newFile)
			}
			// Resync and check updated file
			if _, err := Sync(ctx, atx, oifTestAgencies(t, atx), opts); err != nil {
				t.Error(err)
			}
			newOps := []dmfr.Operator{}
			testdb.ShouldSelect(t, atx, &newOps, "SELECT * FROM current_operators WHERE deleted_at IS NULL")
			if len(newOps) == 0 {
				t.Errorf("got no operators")
			}
			expFile := "rtfeeds.dmfr.json"
			if newOps[0].File.Val != expFile {
				t.Errorf("did not get updated file value, got '%s' expected '%s'", newOps[0].File.Val, expFile)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

}
