package rest

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/interline-io/transitland-lib/internal/testconfig"
	"github.com/interline-io/transitland-lib/server/auth/authn"
	"github.com/interline-io/transitland-lib/server/gql"
	"github.com/interline-io/transitland-lib/server/model"
	"github.com/interline-io/transitland-lib/server/testutil"
	"github.com/interline-io/transitland-lib/testdata"
	"github.com/stretchr/testify/assert"
	"github.com/tidwall/gjson"
)

func TestMain(m *testing.M) {
	// Increase limit for test
	MAXLIMIT = 100_000
	gql.RESOLVER_MAXLIMIT = MAXLIMIT
	if a, ok := testutil.CheckTestDB(); !ok {
		log.Print(a)
		return
	}
	os.Exit(m.Run())
}

type testCase struct {
	name         string
	h            apiHandler
	format       string
	selector     string
	expectSelect []string
	expectLength int
	expectError  bool
	f            func(*testing.T, string)
	user         string
	userRoles    []string
}

func testHandlersWithOptions(t testing.TB, opts testconfig.Options) (http.Handler, http.Handler, model.Config) {
	cfg := testconfig.Config(t, opts)
	graphqlHandler := gql.NewDefaultHandler()
	restHandler, err := NewServer(graphqlHandler)
	if err != nil {
		t.Fatal(err)
	}
	return model.AddConfigAndPerms(cfg, graphqlHandler),
		model.AddConfigAndPerms(cfg, restHandler),
		cfg
}

func checkTestCase(t *testing.T, tc testCase) {
	graphqlHandler, _, _ := testHandlersWithOptions(t, testconfig.Options{
		WhenUtc: "2018-06-01T00:00:00Z",
		RTJsons: testconfig.DefaultRTJson(),
		Storage: testdata.Path("server", "tmp"),
	})
	tested := false

	// Inject user
	// This is not the best place to inject the user
	// But we are calling the handler directly, not through middleware.
	// TODO: Clean this up
	ctx := context.Background()
	if tc.user != "" {
		user := authn.NewCtxUser(tc.user, "", "").WithRoles(tc.userRoles...)
		ctx = authn.WithUser(ctx, user)
	}

	data, err := makeRequest(ctx, graphqlHandler, tc.h, tc.format, nil)
	if err != nil {
		if tc.expectError {
			tested = true
		} else {
			t.Error(err)
			return
		}
	} else if tc.expectError {
		t.Error("expected error")
		return
	}
	jj := string(data)
	if tc.f != nil {
		tested = true
		tc.f(t, jj)
	}
	if tc.selector != "" {
		tested = true
		a := []string{}
		for _, v := range gjson.Get(jj, tc.selector).Array() {
			a = append(a, v.String())
		}
		if len(tc.expectSelect) > 0 {
			if len(a) == 0 {
				t.Errorf("selector '%s' returned zero elements", tc.selector)
			} else {
				if !assert.ElementsMatch(t, a, tc.expectSelect) {
					t.Errorf("got %#v -- expect %#v\n\n", a, tc.expectSelect)
				}
			}
		} else {
			if len(a) != tc.expectLength {
				t.Errorf("got %d elements, expected %d", len(a), tc.expectLength)
			}
		}
	}
	if !tested {
		t.Errorf("no test performed, check test case")
	}
}

func toJson(m map[string]interface{}) string {
	rr, _ := json.Marshal(&m)
	return string(rr)
}

func TestRootRedirect(t *testing.T) {
	_, restSrv, _ := testHandlersWithOptions(t, testconfig.Options{
		Storage: testdata.Path("tmp"),
	})

	t.Run("root redirect to openapi.json", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/", nil)
		rr := httptest.NewRecorder()
		restSrv.ServeHTTP(rr, req)

		if sc := rr.Result().StatusCode; sc != http.StatusMovedPermanently {
			t.Errorf("got status code %d, expected %d", sc, http.StatusMovedPermanently)
		}

		location := rr.Header().Get("Location")
		if location != "/openapi.json" {
			t.Errorf("got location %s, expected /openapi.json", location)
		}
	})

	t.Run("openapi.json endpoint returns json", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/openapi.json", nil)
		rr := httptest.NewRecorder()
		restSrv.ServeHTTP(rr, req)

		if sc := rr.Result().StatusCode; sc != http.StatusOK {
			t.Errorf("got status code %d, expected %d", sc, http.StatusOK)
		}

		contentType := rr.Header().Get("Content-Type")
		if contentType != "application/json" {
			t.Errorf("got content type %s, expected application/json", contentType)
		}

		// Verify it's valid JSON
		var schema map[string]interface{}
		if err := json.Unmarshal(rr.Body.Bytes(), &schema); err != nil {
			t.Errorf("response is not valid JSON: %v", err)
		}
	})
}

// TestRequestParams sends each parameter that fills a typed GraphQL argument in a
// form the API reads and in one it refuses, and each search past a server limit.
// REST or GraphQL may refuse the request, and either way it gets a 400.
func TestRequestParams(t *testing.T) {
	_, restSrv, _ := testHandlersWithOptions(t, testconfig.Options{
		WhenUtc: "2018-06-01T00:00:00Z",
		Storage: testdata.Path("server", "tmp"),
	})
	// A row without wantError expects a 200.
	tests := []struct {
		name      string
		path      string
		wantError string
	}{
		{"departures date", "/stops/BA:FTVL/departures?date=2018-05-30", ""},
		{"departures malformed date", "/stops/BA:FTVL/departures?date=2018-02-30", `date "2018-02-30" is not a date in YYYY-MM-DD form`},
		{"departures service date", "/stops/BA:FTVL/departures?service_date=2018-05-30", ""},
		{"departures malformed service date", "/stops/BA:FTVL/departures?service_date=tomorrow", `service_date "tomorrow" is not a date in YYYY-MM-DD form`},
		{"departures relative date", "/stops/BA:FTVL/departures?relative_date=monday", ""},
		{"departures unknown relative date", "/stops/BA:FTVL/departures?relative_date=someday", `relative_date "someday" is not a relative date`},
		{"departures times", "/stops/BA:FTVL/departures?service_date=2018-05-30&start_time=10:00:00&end_time=11:00:00", ""},
		{"departures malformed start time", "/stops/BA:FTVL/departures?service_date=2018-05-30&start_time=ten", `start_time "ten" is not a time in HH:MM:SS form`},
		{"departures malformed end time", "/stops/BA:FTVL/departures?service_date=2018-05-30&end_time=ten", `end_time "ten" is not a time in HH:MM:SS form`},
		{"trips service date", "/routes/BA:03/trips?service_date=2018-05-30", ""},
		{"trips malformed service date", "/routes/BA:03/trips?service_date=tomorrow", `service_date "tomorrow" is not a date in YYYY-MM-DD form`},
		{"trips relative date", "/routes/BA:03/trips?relative_date=monday", ""},
		{"trips unknown relative date", "/routes/BA:03/trips?relative_date=someday", `relative_date "someday" is not a relative date`},
		{"feed versions covers dates", "/feed_versions?covers_start_date=2018-01-01&covers_end_date=2018-12-31", ""},
		{"feed versions malformed covers start date", "/feed_versions?covers_start_date=tomorrow", `covers_start_date "tomorrow" is not a date in YYYY-MM-DD form`},
		{"feed versions malformed covers end date", "/feed_versions?covers_end_date=tomorrow", `covers_end_date "tomorrow" is not a date in YYYY-MM-DD form`},
		{"feed versions fetched times", "/feed_versions?fetched_after=2009-01-01T00:00:00Z&fetched_before=2099-01-01T00:00:00Z", ""},
		{"feed versions malformed fetched after", "/feed_versions?fetched_after=yesterday", `fetched_after "yesterday" is not a time in RFC 3339 form`},
		{"feed versions malformed fetched before", "/feed_versions?fetched_before=yesterday", `fetched_before "yesterday" is not a time in RFC 3339 form`},
		{"feeds spec", "/feeds?spec=gtfs-rt", ""},
		{"feeds unknown spec", "/feeds?spec=gtfx", `spec "gtfx" is not a feed spec`},
		{"feeds url type", "/feeds?url_type=static_current", ""},
		{"feeds unknown url type", "/feeds?url_type=current", `url_type "current" is not a feed source URL type`},
		{"routes route type", "/routes?route_type=3", ""},
		{"routes malformed route type", "/routes?route_type=bus", "parameter error"},
		{"routes route types", "/routes?route_types=1,3", ""},
		{"routes malformed route types", "/routes?route_types=1,bus", `route_types "1,bus" is not a comma-separated list of integers`},
		{"stops route types", "/stops?served_by_route_types=0,4", ""},
		{"stops malformed route types", "/stops?served_by_route_types=tram", `served_by_route_types "tram" is not a comma-separated list of integers`},
		{"stops radius", "/stops?lat=37.8&lon=-122.27&radius=1000", ""},
		{"stops radius too large", "/stops?lat=37.8&lon=-122.27&radius=200000", "radius too large"},
		{"stops bbox too large", "/stops?bbox=-130,30,-110,45", "bbox too large"},
		{"stops non-finite bbox", "/stops?bbox=NaN,0,0,0", "parameter error"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req, _ := http.NewRequest("GET", tc.path, nil)
			rr := httptest.NewRecorder()
			restSrv.ServeHTTP(rr, req)
			if tc.wantError == "" {
				assert.Equal(t, http.StatusOK, rr.Result().StatusCode, tc.path)
				return
			}
			assert.Equal(t, http.StatusBadRequest, rr.Result().StatusCode, tc.path)
			assert.Contains(t, gjson.Get(rr.Body.String(), "error").String(), tc.wantError, tc.path)
		})
	}
}

// TestClientHangUp checks that a request gets a 499 when its client closes the
// connection.
func TestClientHangUp(t *testing.T) {
	_, restSrv, _ := testHandlersWithOptions(t, testconfig.Options{
		Storage: testdata.Path("server", "tmp"),
	})
	// net/http cancels a request's context when its client closes the connection.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "/stops", nil)
	rr := httptest.NewRecorder()
	restSrv.ServeHTTP(rr, req)
	assert.Equal(t, statusClientClosedRequest, rr.Result().StatusCode)
}

func TestSingleEntityNotFound(t *testing.T) {
	_, restSrv, _ := testHandlersWithOptions(t, testconfig.Options{
		Storage: testdata.Path("server", "tmp"),
	})

	tests := []struct {
		name       string
		path       string
		wantStatus int
	}{
		// Single entity requests that don't exist should return 404
		{"feed not found", "/feeds/f-nonexistent", http.StatusNotFound},
		{"route not found", "/routes/r-nonexistent", http.StatusNotFound},
		{"stop not found", "/stops/s-nonexistent", http.StatusNotFound},
		{"agency not found", "/agencies/o-nonexistent", http.StatusNotFound},
		{"operator not found", "/operators/o-nonexistent", http.StatusNotFound},
		{"feed_version not found", "/feed_versions/nonexistent-sha1", http.StatusNotFound},
		{"trip not found", "/routes/r-9q9-bu~1u-e535e4/trips/99999999", http.StatusNotFound},

		// Single entity requests that exist should return 200
		{"feed exists", "/feeds/BA", http.StatusOK},
		{"feed exists by id", "/feeds/1", http.StatusOK},

		// Collection requests with no results should return 200 with empty array
		{"feeds collection empty filter", "/feeds?onestop_id=nonexistent", http.StatusOK},
		{"routes collection empty filter", "/routes?onestop_id=nonexistent", http.StatusOK},
		{"trips collection for route", "/routes/r-9q9-bu~1u-e535e4/trips", http.StatusOK},

		// GeoJSON format should also return 404 for not found
		{"feed not found geojson", "/feeds/f-nonexistent.geojson", http.StatusNotFound},
		{"feed exists geojson", "/feeds/BA.geojson", http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := http.NewRequest("GET", tt.path, nil)
			rr := httptest.NewRecorder()
			restSrv.ServeHTTP(rr, req)

			if sc := rr.Result().StatusCode; sc != tt.wantStatus {
				t.Errorf("got status %d, want %d for path %s", sc, tt.wantStatus, tt.path)
			}
		})
	}
}
