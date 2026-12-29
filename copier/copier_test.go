package copier

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/interline-io/transitland-lib/adapters/direct"
	"github.com/interline-io/transitland-lib/gtfs"
	"github.com/interline-io/transitland-lib/internal/testpath"
	"github.com/interline-io/transitland-lib/tlcsv"
	"github.com/interline-io/transitland-lib/tt"
	"github.com/stretchr/testify/assert"
)

type testCopierExpand struct{}

func (ext *testCopierExpand) Expand(ent tt.Entity, emap *tt.EntityMap) ([]tt.Entity, bool, error) {
	var ret []tt.Entity
	v, ok := ent.(*gtfs.Agency)
	if !ok {
		return nil, false, nil
	}
	for i := 0; i < 4; i++ {
		c := *v
		c.AgencyID.Set(fmt.Sprintf("%s:%d", v.AgencyID.Val, i))
		ret = append(ret, &c)
	}
	return ret, true, nil
}

func TestCopier_Expand(t *testing.T) {
	reader := direct.NewReader()
	reader.AgencyList = append(reader.AgencyList, gtfs.Agency{
		AgencyID:       tt.NewString("test"),
		AgencyName:     tt.NewString("ok"),
		AgencyPhone:    tt.NewString("555-123-4567"),
		AgencyEmail:    tt.NewEmail("test@example.com"),
		AgencyURL:      tt.NewUrl("http://example.com"),
		AgencyTimezone: tt.NewTimezone("America/Los_Angeles"),
	})
	writer := direct.NewWriter()
	cpOpts := Options{}
	cpOpts.AddExtension(&testCopierExpand{})

	_, err := CopyWithOptions(context.Background(), reader, writer, cpOpts)
	if err != nil {
		t.Fatal(err)
	}
	//
	agencyIds := map[string]int{}
	wreader, _ := writer.NewReader()
	for ent := range wreader.Agencies() {
		agencyIds[ent.AgencyID.Val] += 1
	}
	assert.Equal(t, 4, len(agencyIds))
	assert.Equal(t, 1, agencyIds["test:0"])
	assert.Equal(t, 1, agencyIds["test:1"])
	assert.Equal(t, 1, agencyIds["test:2"])
	assert.Equal(t, 1, agencyIds["test:3"])
}

////////

// TODO: figure out why the fast benchmark is fast and the slow benchmark is slow
// This relates to copier.checkBatch: why is it faster when
// checkEntity is BEFORE appending to the batch slice,
// vs. appending always and then calling checkEntity during
// other filtering (as in CopyEntity)
var wtfBatchSize = 1_000_000

func BenchmarkWtfSlow(b *testing.B) {
	testWtfCopyEntities := func(ents []tt.Entity) {
		okEnts := make([]tt.Entity, 0, len(ents))
		for _, ent := range ents {
			if err := testWtfCheck(ent); err != nil {
				okEnts = append(okEnts, ent)
			}
		}
		testWtfWriteEntities(okEnts)
	}
	testWtfCheckBatch := func(ents []tt.Entity, ent tt.Entity) []tt.Entity {
		if len(ents) >= wtfBatchSize || ent == nil {
			testWtfCopyEntities(ents)
			return nil
		}
		ents = append(ents, ent)
		return ents
	}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		var ents []tt.Entity
		for i := 0; i < wtfBatchSize; i++ {
			ents = testWtfCheckBatch(ents, &gtfs.StopTime{})
		}
		testWtfCheckBatch(ents, nil)
	}
}

func BenchmarkWtfFast(b *testing.B) {
	testWtfCopyEntities := func(ents []tt.Entity) {
		testWtfWriteEntities(ents)
	}
	testWtfCheckBatch := func(ents []tt.Entity, ent tt.Entity) []tt.Entity {
		if len(ents) >= wtfBatchSize || ent == nil {
			testWtfCopyEntities(ents)
			return nil
		}
		if err := testWtfCheck(ent); err == nil {
			ents = append(ents, ent)
		}
		return ents
	}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		var ents []tt.Entity
		for i := 0; i < wtfBatchSize; i++ {
			ents = testWtfCheckBatch(ents, &gtfs.StopTime{})
		}
		testWtfCheckBatch(ents, nil)
	}
}

func testWtfCheck(ent tt.Entity) error {
	a := ent.Filename()
	b := ent.EntityID()
	_ = a
	_ = b
	return nil
}

func testWtfWriteEntities(ents []tt.Entity) {
	b := len(ents)
	_ = b
	_ = ents
}

func TestResult_CheckErrorThreshold(t *testing.T) {
	testCases := []struct {
		name           string
		entityCount    map[string]int
		errorCount     map[string]int
		refErrorCount  map[string]int
		thresholds     map[string]float64
		expectExceeded bool
		expectFiles    []string // files that should exceed threshold
	}{
		{
			name:           "no errors",
			entityCount:    map[string]int{"stops.txt": 100},
			errorCount:     map[string]int{},
			refErrorCount:  map[string]int{},
			thresholds:     map[string]float64{"*": 10},
			expectExceeded: false,
		},
		{
			name:           "under threshold",
			entityCount:    map[string]int{"stops.txt": 95},
			errorCount:     map[string]int{"stops.txt": 5},
			refErrorCount:  map[string]int{},
			thresholds:     map[string]float64{"*": 10},
			expectExceeded: false, // 5/100 = 5%
		},
		{
			name:           "over threshold",
			entityCount:    map[string]int{"stops.txt": 80},
			errorCount:     map[string]int{"stops.txt": 20},
			refErrorCount:  map[string]int{},
			thresholds:     map[string]float64{"*": 10},
			expectExceeded: true, // 20/100 = 20%
			expectFiles:    []string{"stops.txt"},
		},
		{
			name:           "combined entity and reference errors",
			entityCount:    map[string]int{"trips.txt": 85},
			errorCount:     map[string]int{"trips.txt": 10},
			refErrorCount:  map[string]int{"trips.txt": 5},
			thresholds:     map[string]float64{"*": 10},
			expectExceeded: true, // 15/100 = 15%
			expectFiles:    []string{"trips.txt"},
		},
		{
			name:           "one file over one under with default threshold",
			entityCount:    map[string]int{"stops.txt": 95, "trips.txt": 80},
			errorCount:     map[string]int{"stops.txt": 5, "trips.txt": 20},
			refErrorCount:  map[string]int{},
			thresholds:     map[string]float64{"*": 10},
			expectExceeded: true,
			expectFiles:    []string{"trips.txt"},
		},
		{
			name:           "per-file threshold stricter",
			entityCount:    map[string]int{"stops.txt": 95, "trips.txt": 85},
			errorCount:     map[string]int{"stops.txt": 5, "trips.txt": 15},
			refErrorCount:  map[string]int{},
			thresholds:     map[string]float64{"*": 20, "stops.txt": 3}, // stops.txt has stricter threshold
			expectExceeded: true,
			expectFiles:    []string{"stops.txt"}, // 5% > 3%
		},
		{
			name:           "per-file threshold more lenient",
			entityCount:    map[string]int{"stops.txt": 80, "trips.txt": 85},
			errorCount:     map[string]int{"stops.txt": 20, "trips.txt": 15},
			refErrorCount:  map[string]int{},
			thresholds:     map[string]float64{"*": 10, "stops.txt": 25}, // stops.txt has more lenient threshold
			expectExceeded: true,
			expectFiles:    []string{"trips.txt"}, // trips.txt uses default 10%, 15% > 10%
		},
		{
			name:           "empty thresholds",
			entityCount:    map[string]int{"stops.txt": 50},
			errorCount:     map[string]int{"stops.txt": 50},
			refErrorCount:  map[string]int{},
			thresholds:     nil,
			expectExceeded: false, // disabled
		},
		{
			name:           "exactly at threshold",
			entityCount:    map[string]int{"stops.txt": 90},
			errorCount:     map[string]int{"stops.txt": 10},
			refErrorCount:  map[string]int{},
			thresholds:     map[string]float64{"*": 10},
			expectExceeded: false, // 10% is not > 10%
		},
		{
			name:           "file-specific only no default",
			entityCount:    map[string]int{"stops.txt": 80, "trips.txt": 80},
			errorCount:     map[string]int{"stops.txt": 20, "trips.txt": 20},
			refErrorCount:  map[string]int{},
			thresholds:     map[string]float64{"stops.txt": 10}, // only stops.txt has threshold
			expectExceeded: true,
			expectFiles:    []string{"stops.txt"}, // trips.txt has no threshold so not checked
		},
		{
			name:           "zero threshold with errors",
			entityCount:    map[string]int{"stops.txt": 100},
			errorCount:     map[string]int{"stops.txt": 1},
			refErrorCount:  map[string]int{},
			thresholds:     map[string]float64{"*": 0}, // any error is failure
			expectExceeded: true,
			expectFiles:    []string{"stops.txt"},
		},
		{
			name:           "zero threshold with no errors",
			entityCount:    map[string]int{"stops.txt": 100},
			errorCount:     map[string]int{},
			refErrorCount:  map[string]int{},
			thresholds:     map[string]float64{"*": 0}, // any error is failure
			expectExceeded: false,
		},
		{
			name:           "zero threshold for specific file",
			entityCount:    map[string]int{"stops.txt": 100, "trips.txt": 100},
			errorCount:     map[string]int{"stops.txt": 0, "trips.txt": 1},
			refErrorCount:  map[string]int{},
			thresholds:     map[string]float64{"stops.txt": 0, "trips.txt": 10}, // stops.txt has zero tolerance
			expectExceeded: false,                                               // stops has 0 errors, trips has 1% < 10%
		},
		{
			name:           "zero threshold for specific file with error",
			entityCount:    map[string]int{"stops.txt": 100, "trips.txt": 100},
			errorCount:     map[string]int{"stops.txt": 1, "trips.txt": 5},
			refErrorCount:  map[string]int{},
			thresholds:     map[string]float64{"stops.txt": 0, "trips.txt": 10}, // stops.txt has zero tolerance
			expectExceeded: true,
			expectFiles:    []string{"stops.txt"}, // stops has 1 error with 0 threshold
		},
		{
			name:           "multiple files over threshold",
			entityCount:    map[string]int{"stops.txt": 80, "trips.txt": 80, "routes.txt": 80},
			errorCount:     map[string]int{"stops.txt": 20, "trips.txt": 20, "routes.txt": 5},
			refErrorCount:  map[string]int{},
			thresholds:     map[string]float64{"*": 10},
			expectExceeded: true,
			expectFiles:    []string{"stops.txt", "trips.txt"}, // both exceed, routes.txt is under
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := NewResult(10)
			result.EntityCount = tc.entityCount
			result.SkipEntityErrorCount = tc.errorCount
			result.SkipEntityReferenceCount = tc.refErrorCount

			thresholdResult := result.CheckErrorThreshold(tc.thresholds)

			expectOK := !tc.expectExceeded
			assert.Equal(t, expectOK, thresholdResult.OK, "OK mismatch")

			if tc.expectExceeded {
				for _, fn := range tc.expectFiles {
					detail, ok := thresholdResult.Details[fn]
					assert.True(t, ok, "Expected file %s in details", fn)
					assert.False(t, detail.OK, "Expected file %s to exceed threshold", fn)
				}
			}
		})
	}
}

func TestCopier_CreateMissingShapes_FlexTrips(t *testing.T) {
	// Test that CreateMissingShapes only creates shapes when ALL stop_times have stop_id
	// Feed contains:
	// - trip_regular: all stop_times have stop_id -> should get generated shape
	// - trip_flex: one stop_time uses location_id instead of stop_id -> should NOT get shape
	// - trip_with_shape: has existing shape -> should keep it
	reader, err := tlcsv.NewReader(testpath.RelPath("testdata/gtfs-builders/flex-trip-create-shapes"))
	if err != nil {
		t.Fatal(err)
	}

	writer := direct.NewWriter()
	cpOpts := Options{
		CreateMissingShapes: true,
	}

	cpResult, err := CopyWithOptions(context.Background(), reader, writer, cpOpts)
	if err != nil {
		t.Fatal(err)
	}

	// Verify results
	wreader, _ := writer.NewReader()

	// Collect trips and their shape IDs
	tripShapes := map[string]string{}
	for trip := range wreader.Trips() {
		tripShapes[trip.TripID.Val] = trip.ShapeID.Val
	}

	// Trip with all stop_ids should have a generated shape
	assert.NotEmpty(t, tripShapes["trip_regular"], "regular trip should have a shape")
	assert.Contains(t, tripShapes["trip_regular"], "generated", "regular trip should have a generated shape")

	// Flex trip should NOT have a shape (no shape generated because not all stop_times have stop_id)
	assert.Empty(t, tripShapes["trip_flex"], "flex trip should not have a shape")

	// Trip with existing shape should keep it
	assert.Equal(t, "existing_shape", tripShapes["trip_with_shape"], "trip with existing shape should keep it")

	// Verify generated shapes count
	assert.Equal(t, 1, cpResult.GeneratedCount["shapes.txt"], "should have generated exactly 1 shape")
}

// An unrecognized language must not cost the feed its agency.txt. Before, a
// value this library did not know was an entity level error, and with the
// default AllowEntityErrors=false the copier skipped the agency and then every
// route, trip and stop_time that referenced it.
func TestCopier_UnrecognizedLanguageIsAWarning(t *testing.T) {
	newAgency := func(id string, lang string) gtfs.Agency {
		return gtfs.Agency{
			AgencyID:       tt.NewString(id),
			AgencyName:     tt.NewString("ok"),
			AgencyURL:      tt.NewUrl("http://example.com"),
			AgencyTimezone: tt.NewTimezone("America/Los_Angeles"),
			AgencyLang:     tt.NewLanguage(lang),
		}
	}
	reader := direct.NewReader()
	reader.AgencyList = append(reader.AgencyList,
		// Names no language, so it is reported.
		newAgency("unrecognized", "xyz"),
		// Halkomelem. A three letter code with no two letter equivalent, which
		// this library used to reject outright.
		newAgency("iso639-3", "hur"),
		// A region this library does not recognize still leaves the language
		// readable, so nothing is reported.
		newAgency("unknown-region", "en-EN"),
	)
	writer := direct.NewWriter()

	// The strict setting, as used by the importer and by "transitland copy".
	cpOpts := Options{}
	cpOpts.AllowEntityErrors = false
	result, err := CopyWithOptions(context.Background(), reader, writer, cpOpts)
	if err != nil {
		t.Fatal(err)
	}

	// Every agency is written, and keeps the language it came in with. Reporting
	// a value is not a reason to alter it.
	agencyLangs := map[string]string{}
	wreader, _ := writer.NewReader()
	for ent := range wreader.Agencies() {
		agencyLangs[ent.AgencyID.Val] = ent.AgencyLang.Val
	}
	assert.Equal(t, 3, len(agencyLangs), "expected every agency to be written")
	assert.Equal(t, "xyz", agencyLangs["unrecognized"])
	assert.Equal(t, "hur", agencyLangs["iso639-3"])
	assert.Equal(t, "en-EN", agencyLangs["unknown-region"])
	assert.Equal(t, 0, result.SkipEntityErrorCount["agency.txt"], "expected no agency to be skipped")

	// The one bad value is still reported, as a warning.
	assert.Empty(t, result.Errors, "expected no errors")
	var got []string
	for _, eg := range result.Warnings {
		got = append(got, fmt.Sprintf("%s:%s:%s", eg.Filename, eg.Field, eg.ErrorType))
		assert.Equal(t, 1, eg.Count, "expected only the one unrecognized value to be reported")
	}
	assert.Equal(t, []string{"agency.txt:agency_lang:InvalidLanguageError"}, got)
}

// newBookingRuleReader returns a feed with one trip, which names the rule for
// pickup at stop "a" and for drop-off at stop "b".
func newBookingRuleReader(rule gtfs.BookingRule) *direct.Reader {
	reader := direct.NewReader()
	reader.AgencyList = []gtfs.Agency{{
		AgencyID:       tt.NewString("agency"),
		AgencyName:     tt.NewString("ok"),
		AgencyURL:      tt.NewUrl("http://example.com"),
		AgencyTimezone: tt.NewTimezone("America/Los_Angeles"),
	}}
	reader.RouteList = []gtfs.Route{{
		RouteID:        tt.NewString("route"),
		AgencyID:       tt.NewKey("agency"),
		RouteShortName: tt.NewString("ok"),
		RouteType:      tt.NewInt(3),
	}}
	reader.CalendarDateList = []gtfs.CalendarDate{{
		ServiceID:     tt.NewKey("service"),
		Date:          tt.NewDate(time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)),
		ExceptionType: tt.NewInt(1),
	}}
	reader.StopList = []gtfs.Stop{
		{StopID: tt.NewString("a"), StopName: tt.NewString("A"), Geometry: tt.NewPoint(-122.27, 37.80)},
		{StopID: tt.NewString("b"), StopName: tt.NewString("B"), Geometry: tt.NewPoint(-122.28, 37.81)},
	}
	reader.TripList = []gtfs.Trip{{
		TripID:    tt.NewString("trip"),
		RouteID:   tt.NewKey("route"),
		ServiceID: tt.NewKey("service"),
	}}
	reader.BookingRuleList = []gtfs.BookingRule{rule}
	reader.StopTimeList = []gtfs.StopTime{
		{
			TripID:              tt.NewString("trip"),
			StopID:              tt.NewKey("a"),
			StopSequence:        tt.NewInt(1),
			ArrivalTime:         tt.NewSeconds(28800),
			DepartureTime:       tt.NewSeconds(28800),
			PickupBookingRuleID: tt.NewKey(rule.BookingRuleID.Val),
		},
		{
			TripID:               tt.NewString("trip"),
			StopID:               tt.NewKey("b"),
			StopSequence:         tt.NewInt(2),
			ArrivalTime:          tt.NewSeconds(29400),
			DepartureTime:        tt.NewSeconds(29400),
			DropOffBookingRuleID: tt.NewKey(rule.BookingRuleID.Val),
		},
	}
	return reader
}

// A problem with a booking rule never drops the stop times that name the rule.
func TestCopier_BookingRuleProblemsKeepStopTimes(t *testing.T) {
	groupNames := func(egs map[string]*ValidationErrorGroup) []string {
		var ret []string
		for _, eg := range egs {
			ret = append(ret, fmt.Sprintf("%s:%s:%s", eg.Filename, eg.Field, eg.ErrorType))
		}
		return ret
	}
	testcases := []struct {
		name            string
		rule            gtfs.BookingRule
		expectRules     int
		expectStopTimes []string // stop:pickup rule:drop-off rule
		expectErrors    []string
		expectWarnings  []string
	}{
		{
			name: "rule missing a conditionally required field is kept",
			rule: gtfs.BookingRule{
				BookingRuleID:      tt.NewString("rule"),
				BookingType:        tt.NewInt(2),
				PriorNoticeLastDay: tt.NewInt(1),
			},
			expectRules:     1,
			expectStopTimes: []string{"a:rule:", "b::rule"},
			expectWarnings:  []string{"booking_rules.txt:prior_notice_last_time:ConditionallyRequiredFieldError"},
		},
		{
			name:            "rule missing a required field is dropped, and only the references go with it",
			rule:            gtfs.BookingRule{BookingRuleID: tt.NewString("rule")},
			expectRules:     0,
			expectStopTimes: []string{"a::", "b::"},
			expectErrors:    []string{"booking_rules.txt:booking_type:RequiredFieldError"},
			expectWarnings: []string{
				"stop_times.txt:pickup_booking_rule_id:InvalidReferenceError",
				"stop_times.txt:drop_off_booking_rule_id:InvalidReferenceError",
			},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			writer := direct.NewWriter()
			result, err := CopyWithOptions(context.Background(), newBookingRuleReader(tc.rule), writer, Options{})
			if err != nil {
				t.Fatal(err)
			}
			var stopTimes []string
			for _, st := range writer.Reader.StopTimeList {
				stopTimes = append(stopTimes, fmt.Sprintf("%s:%s:%s", st.StopID.Val, st.PickupBookingRuleID.Val, st.DropOffBookingRuleID.Val))
			}
			assert.Equal(t, tc.expectRules, result.EntityCount["booking_rules.txt"])
			assert.Equal(t, tc.expectStopTimes, stopTimes)
			assert.ElementsMatch(t, tc.expectErrors, groupNames(result.Errors))
			assert.ElementsMatch(t, tc.expectWarnings, groupNames(result.Warnings))
		})
	}
}

// The partition in checkEntity decides severity from the cause, so a cause that
// does not ask for warning level has to keep dropping the entity. This pins the
// default, which is what every cause but one relies on.
func TestCopier_CauseWithoutLevelIsStillAnError(t *testing.T) {
	reader := direct.NewReader()
	reader.AgencyList = append(reader.AgencyList,
		gtfs.Agency{
			AgencyID:       tt.NewString("ok"),
			AgencyName:     tt.NewString("ok"),
			AgencyURL:      tt.NewUrl("http://example.com"),
			AgencyTimezone: tt.NewTimezone("America/Los_Angeles"),
		},
		// agency_name is required, and RequiredFieldError asks for no level.
		gtfs.Agency{
			AgencyID:       tt.NewString("missing-name"),
			AgencyURL:      tt.NewUrl("http://example.com"),
			AgencyTimezone: tt.NewTimezone("America/Los_Angeles"),
		},
	)
	writer := direct.NewWriter()
	cpOpts := Options{}
	cpOpts.AllowEntityErrors = false
	result, err := CopyWithOptions(context.Background(), reader, writer, cpOpts)
	if err != nil {
		t.Fatal(err)
	}

	agencyIds := map[string]int{}
	wreader, _ := writer.NewReader()
	for ent := range wreader.Agencies() {
		agencyIds[ent.AgencyID.Val] += 1
	}
	assert.Equal(t, 1, len(agencyIds), "expected the invalid agency to be skipped")
	assert.Equal(t, 1, agencyIds["ok"])
	assert.Equal(t, 1, result.SkipEntityErrorCount["agency.txt"])
	var got []string
	for _, eg := range result.Errors {
		got = append(got, fmt.Sprintf("%s:%s:%s", eg.Filename, eg.Field, eg.ErrorType))
	}
	assert.Equal(t, []string{"agency.txt:agency_name:RequiredFieldError"}, got)
}
