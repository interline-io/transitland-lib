package gqltest

import (
	"context"
	"testing"

	"github.com/99designs/gqlgen/client"
	"github.com/interline-io/transitland-lib/server/gql/internal/gqlcase"
	"github.com/interline-io/transitland-lib/server/model"
)

// With previous IDs allowed, a current ID is answered without the history, and
// anything else by it. Fruitvale's onestop_id changed between BART's versions;
// either way the stop comes back with its current one.
func stopResolverPreviousOnestopIDTestcases(t testing.TB, cfg model.Config) []testcase {
	return []testcase{
		{
			Name:         "previous allowed, current id",
			Query:        `query{stops(where:{onestop_id:"s-9q9nfsxn67-fruitvale", allow_previous_onestop_ids:true}) {stop_id} }`,
			Selector:     "stops.#.stop_id",
			SelectExpect: []string{"FTVL"},
		},
		{
			Name:  "previous allowed, previous id",
			Query: `query{stops(where:{onestop_id:"s-9q9nfswzpg-fruitvale", allow_previous_onestop_ids:true}) {stop_id onestop_id} }`,
			Sel: []testcaseSelector{
				{Selector: "stops.#.stop_id", Expect: []string{"FTVL"}},
				{Selector: "stops.#.onestop_id", Expect: []string{"s-9q9nfsxn67-fruitvale"}},
			},
		},
		{
			Name:         "previous allowed, current and previous ids",
			Query:        `query{stops(where:{onestop_ids:["s-9q9k658fd1-sanjosediridoncaltrain","s-9q9nfswzpg-fruitvale"], allow_previous_onestop_ids:true}) {stop_id} }`,
			Selector:     "stops.#.stop_id",
			SelectExpect: []string{"70262", "FTVL"},
		},
		{
			Name:         "previous allowed, current and previous ids of one stop",
			Query:        `query{stops(where:{onestop_ids:["s-9q9nfsxn67-fruitvale","s-9q9nfswzpg-fruitvale"], allow_previous_onestop_ids:true}) {stop_id} }`,
			Selector:     "stops.#.stop_id",
			SelectExpect: []string{"FTVL"},
		},
		{
			Name:         "previous allowed, unknown id",
			Query:        `query{stops(where:{onestop_id:"s-0000000000-nowhere", allow_previous_onestop_ids:true}) {stop_id} }`,
			Selector:     "stops.#.stop_id",
			SelectExpect: []string{},
		},
		{
			Name:         "default",
			Query:        `query($osid:String!, $previous:Boolean!) { stops(where:{onestop_id:$osid, allow_previous_onestop_ids:$previous}) { stop_id onestop_id }}`,
			Vars:         hw{"osid": "s-9q9nfsxn67-fruitvale", "previous": false},
			Selector:     "stops.#.onestop_id",
			SelectExpect: []string{"s-9q9nfsxn67-fruitvale"},
		},
		{
			Name:         "old id no result",
			Query:        `query($osid:String!, $previous:Boolean!) { stops(where:{onestop_id:$osid, allow_previous_onestop_ids:$previous}) { stop_id onestop_id }}`,
			Vars:         hw{"osid": "s-9q9nfswzpg-fruitvale", "previous": false},
			Selector:     "stops.#.onestop_id",
			SelectExpect: []string{},
		},
		{
			Name:         "old id specify fv",
			Query:        `query($osid:String!, $previous:Boolean!) { stops(where:{onestop_id:$osid, allow_previous_onestop_ids:$previous, feed_version_sha1:"dd7aca4a8e4c90908fd3603c097fabee75fea907"}) { stop_id onestop_id }}`,
			Vars:         hw{"osid": "s-9q9nfswzpg-fruitvale", "previous": false},
			Selector:     "stops.#.onestop_id",
			SelectExpect: []string{"s-9q9nfswzpg-fruitvale"},
		},
		{
			Name:         "use previous",
			Query:        `query($osid:String!, $previous:Boolean!) { stops(where:{onestop_id:$osid, allow_previous_onestop_ids:$previous}) { stop_id onestop_id }}`,
			Vars:         hw{"osid": "s-9q9nfswzpg-fruitvale", "previous": true},
			Selector:     "stops.#.onestop_id",
			SelectExpect: []string{"s-9q9nfsxn67-fruitvale"},
		},
	}
}

// As for stops. Route 01's onestop_id changed between BART's versions.
func routeResolverPreviousOnestopIDTestcases(t testing.TB, cfg model.Config) []testcase {
	return []testcase{
		{
			Name:         "previous allowed, current id",
			Query:        `query {routes(where:{onestop_id:"r-9q9-antioch~sfia~millbrae", allow_previous_onestop_ids:true}) {route_id} }`,
			Selector:     "routes.#.route_id",
			SelectExpect: []string{"01"},
		},
		{
			Name:  "previous allowed, previous id",
			Query: `query {routes(where:{onestop_id:"r-9q9-pittsburg~baypoint~sfia~millbrae", allow_previous_onestop_ids:true}) {route_id onestop_id} }`,
			Sel: []testcaseSelector{
				{Selector: "routes.#.route_id", Expect: []string{"01"}},
				{Selector: "routes.#.onestop_id", Expect: []string{"r-9q9-antioch~sfia~millbrae"}},
			},
		},
		{
			Name:         "previous allowed, current and previous ids",
			Query:        `query {routes(where:{onestop_ids:["r-9q9j-bullet","r-9q9-pittsburg~baypoint~sfia~millbrae"], allow_previous_onestop_ids:true}) {route_id} }`,
			Selector:     "routes.#.route_id",
			SelectExpect: []string{"Bu-130", "01"},
		},
		{
			Name:         "previous allowed, unknown id",
			Query:        `query {routes(where:{onestop_id:"r-0000-nowhere", allow_previous_onestop_ids:true}) {route_id} }`,
			Selector:     "routes.#.route_id",
			SelectExpect: []string{},
		},
		{
			Name:         "default",
			Query:        `query($osid:String!, $previous:Boolean!) { routes(where:{onestop_id:$osid, allow_previous_onestop_ids:$previous}) { route_id onestop_id }}`,
			Vars:         hw{"osid": "r-9q9-antioch~sfia~millbrae", "previous": false},
			Selector:     "routes.#.onestop_id",
			SelectExpect: []string{"r-9q9-antioch~sfia~millbrae"},
		},
		{
			Name:         "old id no result",
			Query:        `query($osid:String!, $previous:Boolean!) { routes(where:{onestop_id:$osid, allow_previous_onestop_ids:$previous}) { route_id onestop_id }}`,
			Vars:         hw{"osid": "r-9q9-pittsburg~baypoint~sfia~millbrae", "previous": false},
			Selector:     "routes.#.onestop_id",
			SelectExpect: []string{},
		},
		{
			Name:         "old id specify fv",
			Query:        `query($osid:String!, $previous:Boolean!) { routes(where:{onestop_id:$osid, allow_previous_onestop_ids:$previous, feed_version_sha1:"dd7aca4a8e4c90908fd3603c097fabee75fea907"}) { route_id onestop_id }}`,
			Vars:         hw{"osid": "r-9q9-pittsburg~baypoint~sfia~millbrae", "previous": false},
			Selector:     "routes.#.onestop_id",
			SelectExpect: []string{"r-9q9-pittsburg~baypoint~sfia~millbrae"},
		},
		{
			Name:         "use previous",
			Query:        `query($osid:String!, $previous:Boolean!) { routes(where:{onestop_id:$osid, allow_previous_onestop_ids:$previous}) { route_id onestop_id }}`,
			Vars:         hw{"osid": "r-9q9-pittsburg~baypoint~sfia~millbrae", "previous": true},
			Selector:     "routes.#.onestop_id",
			SelectExpect: []string{"r-9q9-antioch~sfia~millbrae"},
		},
	}
}

func stopResolverStopTimesPreviousRouteOnestopIDTestcases(t testing.TB, cfg model.Config) []testcase {
	return []testcase{
		// Allow previous route onestop ids
		// OLD: r-9q9n-fremont~richmond
		// NEW: r-9q9n-warmsprings~southfremont~richmond
		{
			Name:         "departure route_onestop_ids use previous id current ok",
			Query:        `query{ stops(where:{stop_id:"RICH"}) { departures(where:{allow_previous_route_onestop_ids: false, route_onestop_ids: ["r-9q9n-warmsprings~southfremont~richmond"], service_date:"2018-05-30", start_time: 36000, end_time: 39600}) {departure_time}}}`,
			Selector:     "stops.0.departures.#.departure_time",
			SelectExpect: []string{"10:05:00", "10:20:00", "10:35:00", "10:50:00"},
		},
		{
			Name:         "departure route_onestop_ids, use previous id, both at once ok",
			Query:        `query{ stops(where:{stop_id:"RICH"}) { departures(where:{allow_previous_route_onestop_ids: false, route_onestop_ids: ["r-9q9n-warmsprings~southfremont~richmond","r-9q9n-fremont~richmond"], service_date:"2018-05-30", start_time: 36000, end_time: 39600}) {departure_time}}}`,
			Selector:     "stops.0.departures.#.departure_time",
			SelectExpect: []string{"10:05:00", "10:20:00", "10:35:00", "10:50:00"},
		},
		{
			Name:         "departure route_onestop_ids, use previous id, both at once, no duplicates",
			Query:        `query{ stops(where:{stop_id:"RICH"}) { departures(where:{allow_previous_route_onestop_ids: true, route_onestop_ids: ["r-9q9n-warmsprings~southfremont~richmond","r-9q9n-fremont~richmond"], service_date:"2018-05-30", start_time: 36000, end_time: 39600}) {departure_time}}}`,
			Selector:     "stops.0.departures.#.departure_time",
			SelectExpect: []string{"10:05:00", "10:20:00", "10:35:00", "10:50:00"},
		},
		{
			Name:         "departure route_onestop_ids, use previous id, old, fail",
			Query:        `query{ stops(where:{stop_id:"RICH"}) { departures(where:{allow_previous_route_onestop_ids: false, route_onestop_ids: ["r-9q9n-fremont~richmond"], service_date:"2018-05-30", start_time: 36000, end_time: 39600}) {departure_time}}}`,
			Selector:     "stops.0.departures.#.departure_time",
			SelectExpect: []string{},
		},
		{
			Name:         "departure route_onestop_ids, use previous id, old, ok",
			Query:        `query{ stops(where:{stop_id:"RICH"}) { departures(where:{allow_previous_route_onestop_ids: true, route_onestop_ids: ["r-9q9n-fremont~richmond"], service_date:"2018-05-30", start_time: 36000, end_time: 39600}) {departure_time}}}`,
			Selector:     "stops.0.departures.#.departure_time",
			SelectExpect: []string{"10:05:00", "10:20:00", "10:35:00", "10:50:00"},
		},
	}
}

// Stops found with previous IDs allowed page like any others.
func stopResolverPreviousOnestopIDCursorTest(t *testing.T, c *client.Client, cfg model.Config) {
	osid := "s-9q9p1wxf72-macarthur"
	ents, err := cfg.Finder.FindStops(model.WithConfig(context.Background(), cfg), nil, nil, nil, &model.StopFilter{OnestopID: &osid})
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 2 {
		t.Fatalf("got %d stops for %s, expected 2", len(ents), osid)
	}
	query := `query($after:Int){stops(after:$after, limit:1, where:{onestop_id:"s-9q9p1wxf72-macarthur", allow_previous_onestop_ids:true}) {stop_id} }`
	gqlcase.QueryTestcases(t, c, []testcase{
		{
			Name:         "first page",
			Query:        query,
			Selector:     "stops.#.stop_id",
			SelectExpect: []string{ents[0].StopID.Val},
		},
		{
			Name:         "second page",
			Query:        query,
			Vars:         hw{"after": ents[0].ID},
			Selector:     "stops.#.stop_id",
			SelectExpect: []string{ents[1].StopID.Val},
		},
	})
}
