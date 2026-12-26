package gqltest

import (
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

// queryResolverIDsLimitTest finds records by more ids than the default and
// maximum limits, and by more ids than a list may name.
func queryResolverIDsLimitTest(t *testing.T, c *client.Client, cfg model.Config) {
	const n = 1_500
	hartSha1 := "c969427f56d3a645195dd8365cde6d7feae7e99b"
	wmataSha1 := "148d00724546e1526d5d84d1f9d095df24f6517c"
	tooMany := make([]int, gql.RESOLVER_IDS_MAXLIMIT+1)
	for i := range tooMany {
		tooMany[i] = i + 1
	}
	lists := []struct {
		name     string
		sha1     string
		query    string
		selector string
	}{
		{
			name:     "stops",
			sha1:     hartSha1,
			query:    `query($sha1: String!, $ids: [Int!], $limit: Int) { stops(ids: $ids, limit: $limit, where: {feed_version_sha1: $sha1}) { id } }`,
			selector: "stops.#.id",
		},
		{
			name:     "trips",
			sha1:     hartSha1,
			query:    `query($sha1: String!, $ids: [Int!], $limit: Int) { trips(ids: $ids, limit: $limit, where: {feed_version_sha1: $sha1}) { id } }`,
			selector: "trips.#.id",
		},
		{
			name:     "feed version pathways",
			sha1:     wmataSha1,
			query:    `query($sha1: String!, $ids: [Int!], $limit: Int) { feed_versions(where: {sha1: $sha1}) { pathways(limit: $limit, where: {ids: $ids}) { id } } }`,
			selector: "feed_versions.0.pathways.#.id",
		},
	}
	for _, list := range lists {
		t.Run(list.name, func(t *testing.T) {
			var resp map[string]any
			if err := c.Post(list.query, &resp, client.Var("sha1", list.sha1), client.Var("limit", n)); err != nil {
				t.Fatal(err)
			}
			var ids []int64
			var want []string
			for _, v := range gjson.Get(gqlcase.ToJSON(resp), list.selector).Array() {
				ids = append(ids, v.Int())
				want = append(want, v.String())
			}
			if len(ids) != n {
				t.Fatalf("got %d records, need %d", len(ids), n)
			}
			// Below n, so the root lists reach past the maximum to return every id.
			setMaxLimit(t, 1_000)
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
