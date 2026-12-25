package gql

import (
	"context"
	"fmt"
	"testing"

	"github.com/99designs/gqlgen/client"
	"github.com/interline-io/transitland-lib/dmfr"
	"github.com/interline-io/transitland-lib/internal/testconfig"
	"github.com/interline-io/transitland-lib/server/auth/mw/usercheck"
	"github.com/interline-io/transitland-lib/server/gql/internal/gqlcase"
	"github.com/interline-io/transitland-lib/server/model"
	"github.com/interline-io/transitland-lib/stats"
	"github.com/stretchr/testify/assert"
	"github.com/tidwall/gjson"
)

func TestStopResolver(t *testing.T) {
	c, cfg := newTestClient(t)
	gqlcase.QueryTestcases(t, c, stopResolverTestcases(t, cfg))
}

func BenchmarkStopResolver(b *testing.B) {
	c, cfg := newTestClient(b)
	gqlcase.BenchmarkTestcases(b, c, stopResolverTestcases(b, cfg))
}

// Onestop ID lookups read the materialized table's own onestop_id when the server
// uses materialized tables, and the onestop ID history otherwise. Both must agree.
func TestStopResolver_OnestopID_Materialized(t *testing.T) {
	testcases := []testcase{
		{
			Name:         "where onestop_id",
			Query:        `query{stops(where:{onestop_id:"s-9q9k658fd1-sanjosediridoncaltrain"}) {stop_id} }`,
			Selector:     "stops.#.stop_id",
			SelectExpect: []string{"70262"},
		},
		{
			Name:         "where onestop_ids",
			Query:        `query{stops(where:{onestop_ids:["s-9q9k658fd1-sanjosediridoncaltrain","s-9q9p1wxf72-macarthur"]}) {stop_id} }`,
			Selector:     "stops.#.stop_id",
			SelectExpect: []string{"70262", "MCAR", "MCAR_S"},
		},
		{
			// Two records share MacArthur's onestop_id.
			Name:         "selected onestop_id",
			Query:        `query{stops(where:{onestop_id:"s-9q9p1wxf72-macarthur"}) {stop_id onestop_id} }`,
			Selector:     "stops.#.onestop_id",
			SelectExpect: []string{"s-9q9p1wxf72-macarthur", "s-9q9p1wxf72-macarthur"},
		},
		{
			Name:         "unknown onestop_id",
			Query:        `query{stops(where:{onestop_id:"s-0000000000-nowhere"}) {stop_id} }`,
			Selector:     "stops.#.stop_id",
			SelectExpect: []string{},
		},
	}
	for _, materialized := range []bool{false, true} {
		t.Run(fmt.Sprintf("UseMaterialized=%t", materialized), func(t *testing.T) {
			c, _ := newTestClientWithOpts(t, testconfig.Options{UseMaterialized: materialized})
			gqlcase.QueryTestcases(t, c, testcases)
		})
	}
}

// With previous IDs allowed, a current match that the rest of the filter excludes
// leaves the ID to the history. Here the old BART version gives Fruitvale the
// onestop ID San Jose Diridon has now.
func TestStopResolver_OnestopID_PreviousFiltered(t *testing.T) {
	sanJose := "s-9q9k658fd1-sanjosediridoncaltrain"
	testcases := []testcase{
		{
			Name:         "current match",
			Query:        `query($osid:String!){stops(where:{onestop_id:$osid, allow_previous_onestop_ids:true}) {stop_id} }`,
			Vars:         hw{"osid": sanJose},
			Selector:     "stops.#.stop_id",
			SelectExpect: []string{"70262"},
		},
		{
			Name:         "current match filtered out",
			Query:        `query($osid:String!){stops(where:{onestop_id:$osid, allow_previous_onestop_ids:true, feed_onestop_id:"BA"}) {stop_id} }`,
			Vars:         hw{"osid": sanJose},
			Selector:     "stops.#.stop_id",
			SelectExpect: []string{"FTVL"},
		},
	}
	for _, materialized := range []bool{false, true} {
		t.Run(fmt.Sprintf("UseMaterialized=%t", materialized), func(t *testing.T) {
			testconfig.ConfigTxRollback(t, testconfig.Options{UseMaterialized: materialized}, func(cfg model.Config) {
				ctx := context.Background()
				sha1 := "dd7aca4a8e4c90908fd3603c097fabee75fea907"
				fvs, err := cfg.Finder.FindFeedVersions(ctx, nil, nil, nil, &model.FeedVersionFilter{Sha1: &sha1})
				if err != nil || len(fvs) != 1 {
					t.Fatalf("feed version %s: %v", sha1, err)
				}
				previous := stats.FeedVersionStats{StopOnestopIDs: []dmfr.FeedVersionStopOnestopID{{EntityID: "FTVL", OnestopID: sanJose}}}
				if err := stats.WriteFeedVersionStats(ctx, cfg.Adapter, previous, fvs[0].ID, stats.WriteOptions{Stats: []string{stats.StatOnestopIDs}}); err != nil {
					t.Fatal(err)
				}
				srv := model.AddConfigAndPerms(cfg, NewDefaultHandler())
				gqlcase.QueryTestcases(t, client.New(usercheck.UserDefaultMiddleware("test")(srv)), testcases)
			})
		})
	}
}

func stopResolverTestcases(t testing.TB, cfg model.Config) []testcase {
	stopObsFvid := 0
	if err := cfg.Adapter.DBX().QueryRowx("select feed_version_id from ext_performance_stop_observations limit 1").Scan(&stopObsFvid); err != nil {
		t.Errorf("could not get fvid for stop observation test: %s", err.Error())
	}
	testcases := []testcase{
		// stop external references
		{
			Name: "external reference: working",
			Query: `query {
				stops(where:{feed_onestop_id: "BA", stop_id:"FTVL"}) {
				  external_reference {
					target_stop_id
					target_feed_onestop_id
					target_active_stop {
					  stop_id
					}
				  }
				}
			  }`,
			F: func(t *testing.T, jj string) {
				assert.EqualValues(t, "CT", gjson.Get(jj, "stops.0.external_reference.target_feed_onestop_id").String())
				assert.EqualValues(t, "70041", gjson.Get(jj, "stops.0.external_reference.target_stop_id").String())
				assert.EqualValues(t, "70041", gjson.Get(jj, "stops.0.external_reference.target_active_stop.stop_id").String())
			},
		},
		{
			Name: "external reference: broken",
			Query: `query {
				stops(where:{feed_onestop_id: "BA", stop_id:"POWL"}) {
				  external_reference {
					target_stop_id
					target_feed_onestop_id
					target_active_stop {
					  stop_id
					}
				  }
				}
			  }`,
			F: func(t *testing.T, jj string) {
				assert.EqualValues(t, "CT", gjson.Get(jj, "stops.0.external_reference.target_feed_onestop_id").String())
				assert.EqualValues(t, "missing", gjson.Get(jj, "stops.0.external_reference.target_stop_id").String())
				assert.EqualValues(t, nil, gjson.Get(jj, "stops.0.external_reference.target_active_stop").Value())
			},
		},
		// stop observations
		{
			Name: "observations: found",
			Query: `query($fvid:Int!,$day:Date!) {
				stops(where:{feed_onestop_id: "BA", stop_id:"FTVL"}) {
					observations(where:{feed_version_id:$fvid, source:"TripUpdate", trip_start_date:$day}) {
						trip_id
						route_id
						observed_arrival_time
						observed_departure_time
					}
				}
			  }`,
			Vars: hw{"fvid": stopObsFvid, "day": "2023-03-09"},
			F: func(t *testing.T, jj string) {
				assert.EqualValues(t, "test", gjson.Get(jj, "stops.0.observations.0.trip_id").String())
				assert.EqualValues(t, "03", gjson.Get(jj, "stops.0.observations.0.route_id").String())
				assert.EqualValues(t, "10:00:00", gjson.Get(jj, "stops.0.observations.0.observed_arrival_time").String())
				assert.EqualValues(t, "10:00:10", gjson.Get(jj, "stops.0.observations.0.observed_departure_time").String())
				assert.EqualValues(t, 1, len(gjson.Get(jj, "stops.0.observations").Array()))
			},
		},
		{
			Name: "observations: none",
			Query: `query($fvid:Int!,$day:Date!) {
				stops(where:{feed_onestop_id: "BA", stop_id:"FTVL"}) {
					observations(where:{feed_version_id:$fvid, source:"TripUpdate", trip_start_date:$day}) {
						trip_id
						route_id
						observed_arrival_time
						observed_departure_time
					}
				}
			  }`,
			Vars:         hw{"fvid": stopObsFvid, "day": "2023-03-08"},
			Selector:     "stops.0.observations.#.trip_id",
			SelectExpect: []string{},
		},
	}
	return testcases
}
