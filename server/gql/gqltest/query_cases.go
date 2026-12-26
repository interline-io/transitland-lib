package gqltest

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"github.com/99designs/gqlgen/client"
	"github.com/interline-io/transitland-lib/server/gql"
	"github.com/interline-io/transitland-lib/server/gql/internal/gqlcase"
	"github.com/interline-io/transitland-lib/server/model"
	"github.com/tidwall/gjson"
)

func queryResolverTestcases(t testing.TB, cfg model.Config) []testcase {
	q := `query{me{id name email external_data roles}}`
	testcases := []testcase{
		{
			Name:         "basic",
			Query:        q,
			Selector:     "me.id",
			SelectExpect: []string{"testuser"},
		},
		{
			Name:         "basic",
			Query:        q,
			Selector:     "me.roles",
			SelectExpect: []string{"testrole"},
		},
	}
	return testcases
}

// queryResolverIDsLimitTest finds records by more ids than the default limit,
// and by more ids than a list's maximum limit.
func queryResolverIDsLimitTest(t *testing.T, c *client.Client, cfg model.Config) {
	// Run raises the root lists' maximum; restore the API's own.
	const maxLimit = 1_000
	setMaxLimit(t, maxLimit)
	const n = 500
	hartSha1 := "c969427f56d3a645195dd8365cde6d7feae7e99b"
	wmataSha1 := "148d00724546e1526d5d84d1f9d095df24f6517c"
	lists := []struct {
		name     string
		sha1     string
		query    string
		selector string
		maxLimit int
	}{
		{
			name:     "stops",
			sha1:     hartSha1,
			query:    `query($sha1: String!, $ids: [Int!], $limit: Int) { stops(ids: $ids, limit: $limit, where: {feed_version_sha1: $sha1}) { id } }`,
			selector: "stops.#.id",
			maxLimit: maxLimit,
		},
		{
			name:     "trips",
			sha1:     hartSha1,
			query:    `query($sha1: String!, $ids: [Int!], $limit: Int) { trips(ids: $ids, limit: $limit, where: {feed_version_sha1: $sha1}) { id } }`,
			selector: "trips.#.id",
			maxLimit: maxLimit,
		},
		{
			name:     "feed version pathways",
			sha1:     wmataSha1,
			query:    `query($sha1: String!, $ids: [Int!], $limit: Int) { feed_versions(where: {sha1: $sha1}) { pathways(limit: $limit, where: {ids: $ids}) { id } } }`,
			selector: "feed_versions.0.pathways.#.id",
			maxLimit: gql.RESOLVER_GTFS_TABLE_MAXLIMIT,
		},
	}
	for _, list := range lists {
		t.Run(list.name, func(t *testing.T) {
			var resp map[string]any
			if err := c.Post(list.query, &resp, client.Var("sha1", list.sha1), client.Var("limit", 2*n)); err != nil {
				t.Fatal(err)
			}
			records := gjson.Get(gqlcase.ToJSON(resp), list.selector).Array()
			if len(records) != 2*n {
				t.Fatalf("got %d records, need %d", len(records), 2*n)
			}
			// Every other record, so a finder that ignored the ids would return a
			// different set.
			var ids []int64
			var want []string
			for i := 0; i < len(records); i += 2 {
				ids = append(ids, records[i].Int())
				want = append(want, records[i].String())
			}
			tooMany := make([]int, list.maxLimit+1)
			for i := range tooMany {
				tooMany[i] = i + 1
			}
			gqlcase.QueryTestcases(t, c, []testcase{
				{
					Name:         "every id",
					Query:        list.query,
					Vars:         hw{"sha1": list.sha1, "ids": ids},
					Selector:     list.selector,
					SelectExpect: want,
				},
				{
					Name:              "limit",
					Query:             list.query,
					Vars:              hw{"sha1": list.sha1, "ids": ids, "limit": 10},
					Selector:          list.selector,
					SelectExpectCount: 10,
				},
				{
					Name:                "too many ids",
					Query:               list.query,
					Vars:                hw{"sha1": list.sha1, "ids": tooMany},
					ExpectErrorContains: "too many ids",
				},
			})
		})
	}
}

// queryResolverIDsPermissionsTest names records of the private feed EG and of a
// public feed by id: each list returns only the public feed's records.
func queryResolverIDsPermissionsTest(t *testing.T, c *client.Client, cfg model.Config) {
	// The suite's client reads only public feeds; the lookups read every feed.
	ctx := model.WithPermFilter(model.WithConfig(context.Background(), cfg), &model.PermFilter{IsGlobalAdmin: true})
	limit := 5
	lists := []struct {
		name     string
		query    string
		selector string
		find     func(feed string) ([]int, error) // ids of some of a feed's records
	}{
		{
			name:     "agencies",
			query:    `query($ids: [Int!]) { agencies(ids: $ids) { id } }`,
			selector: "agencies.#.id",
			find: func(feed string) ([]int, error) {
				ents, err := cfg.Finder.FindAgencies(ctx, &limit, nil, nil, &model.AgencyFilter{FeedOnestopID: &feed})
				return idsOf(ents, func(e *model.Agency) int { return e.ID }), err
			},
		},
		{
			name:     "routes",
			query:    `query($ids: [Int!]) { routes(ids: $ids) { id } }`,
			selector: "routes.#.id",
			find: func(feed string) ([]int, error) {
				ents, err := cfg.Finder.FindRoutes(ctx, &limit, nil, nil, &model.RouteFilter{FeedOnestopID: &feed})
				return idsOf(ents, func(e *model.Route) int { return e.ID }), err
			},
		},
		{
			name:     "stops",
			query:    `query($ids: [Int!]) { stops(ids: $ids) { id } }`,
			selector: "stops.#.id",
			find: func(feed string) ([]int, error) {
				ents, err := cfg.Finder.FindStops(ctx, &limit, nil, nil, &model.StopFilter{FeedOnestopID: &feed})
				return idsOf(ents, func(e *model.Stop) int { return e.ID }), err
			},
		},
		{
			name:     "trips",
			query:    `query($ids: [Int!]) { trips(ids: $ids) { id } }`,
			selector: "trips.#.id",
			find: func(feed string) ([]int, error) {
				ents, err := cfg.Finder.FindTrips(ctx, &limit, nil, nil, &model.TripFilter{FeedOnestopID: &feed})
				return idsOf(ents, func(e *model.Trip) int { return e.ID }), err
			},
		},
		{
			name:     "feeds",
			query:    `query($ids: [Int!]) { feeds(ids: $ids) { id } }`,
			selector: "feeds.#.id",
			find: func(feed string) ([]int, error) {
				ents, err := cfg.Finder.FindFeeds(ctx, &limit, nil, nil, &model.FeedFilter{OnestopID: &feed})
				return idsOf(ents, func(e *model.Feed) int { return e.ID }), err
			},
		},
		{
			name:     "feed versions",
			query:    `query($ids: [Int!]) { feed_versions(ids: $ids) { id } }`,
			selector: "feed_versions.#.id",
			find: func(feed string) ([]int, error) {
				ents, err := cfg.Finder.FindFeedVersions(ctx, &limit, nil, nil, &model.FeedVersionFilter{FeedOnestopID: &feed})
				return idsOf(ents, func(e *model.FeedVersion) int { return e.ID }), err
			},
		},
		{
			name:     "operators",
			query:    `query($ids: [Int!]) { operators(ids: $ids) { id } }`,
			selector: "operators.#.id",
			find: func(feed string) ([]int, error) {
				ents, err := cfg.Finder.FindOperators(ctx, &limit, nil, nil, &model.OperatorFilter{FeedOnestopID: &feed})
				return idsOf(ents, func(e *model.Operator) int { return e.ID }), err
			},
		},
	}
	for _, list := range lists {
		t.Run(list.name, func(t *testing.T) {
			private, err := list.find("EG")
			if err != nil {
				t.Fatal(err)
			}
			public, err := list.find("BA")
			if err != nil {
				t.Fatal(err)
			}
			// Without records of each feed, the case would pass without the filter.
			if len(private) == 0 || len(public) == 0 {
				t.Fatalf("found %d EG and %d BA records, need some of each", len(private), len(public))
			}
			var want []string
			for _, id := range public {
				want = append(want, strconv.Itoa(id))
			}
			gqlcase.QueryTestcase(t, c, testcase{
				Name:         list.name,
				Query:        list.query,
				Vars:         hw{"ids": slices.Concat(private, public)},
				Selector:     list.selector,
				SelectExpect: want,
			})
		})
	}
}

// idsOf returns the id of each of ents.
func idsOf[T any](ents []T, id func(T) int) []int {
	out := make([]int, len(ents))
	for i, ent := range ents {
		out[i] = id(ent)
	}
	return out
}
