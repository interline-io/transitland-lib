package stats

import (
	"testing"
	"time"

	"github.com/interline-io/transitland-lib/adapters/direct"
	"github.com/interline-io/transitland-lib/gtfs"
	"github.com/interline-io/transitland-lib/internal/testreader"
	"github.com/interline-io/transitland-lib/tlcsv"
	"github.com/interline-io/transitland-lib/tt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewFeedVersionServiceWindowsFromReader(t *testing.T) {
	tcs := []struct {
		name                  string
		url                   string
		feedStartDate         tt.Date
		feedEndDate           tt.Date
		expectEarliest        tt.Date
		expectLatest          tt.Date
		expectFallbackWeek    tt.Date
		expectDefaultTimezone string
	}{
		{
			"example",
			testreader.ExampleZip.URL,
			pd(""),
			pd(""),
			pd("2007-01-01"),
			pd("2010-12-31"),
			pd("2007-01-01"),
			"America/Los_Angeles",
		},
		{
			"bart",
			testreader.ExampleFeedBART.URL,
			pd("2018-05-26"),
			pd("2019-07-01"),
			pd("2018-05-26"),
			pd("2019-07-01"),
			pd("2018-06-04"),
			"America/Los_Angeles",
		},
		{
			"caltrain",
			testreader.ExampleFeedCaltrain.URL,
			pd(""),
			pd(""),
			pd("2017-10-02"),
			pd("2019-10-06"),
			pd("2018-06-18"),
			"America/Los_Angeles",
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			reader, err := tlcsv.NewReader(tc.url)
			if err != nil {
				t.Fatal(err)
			}
			fvsls, err := NewFeedVersionServiceLevelsFromReader(reader)
			if err != nil {
				t.Error(err)
			}
			fvsw, err := NewFeedVersionServiceWindowFromReader(reader)
			if err != nil {
				t.Error(err)
			}

			if d, err := ServiceLevelDefaultWeek(fvsw.FeedStartDate, fvsw.FeedEndDate, fvsls); err != nil {
				t.Error(err)
			} else {
				fvsw.FallbackWeek = d
			}
			// t.Log("fvsw:", fvsw.FeedStartDate)
			assert.EqualValues(t, tc.feedStartDate.String(), fvsw.FeedStartDate.String())
			assert.EqualValues(t, tc.feedEndDate.String(), fvsw.FeedEndDate.String())
			assert.EqualValues(t, tc.expectEarliest.String(), fvsw.EarliestCalendarDate.String())
			assert.EqualValues(t, tc.expectLatest.String(), fvsw.LatestCalendarDate.String())
			assert.EqualValues(t, tc.expectFallbackWeek.String(), fvsw.FallbackWeek.String())
			assert.EqualValues(t, tc.expectDefaultTimezone, fvsw.DefaultTimezone.Val)
		})
	}
}

// A service with only calendar dates widens the window as a service with a
// calendar does, in the fetch's stats as well as on its own.
func TestNewFeedVersionServiceWindowFromReader_CalendarDates(t *testing.T) {
	day := func(month time.Month, d int) tt.Date {
		return tt.NewDate(time.Date(2026, month, d, 0, 0, 0, 0, time.UTC))
	}
	on, off := tt.NewInt(1), tt.NewInt(0)
	weekdays := gtfs.Calendar{
		ServiceID: tt.NewString("weekdays"),
		Monday:    on, Tuesday: on, Wednesday: on, Thursday: on, Friday: on, Saturday: off, Sunday: off,
		StartDate: day(time.March, 2),
		EndDate:   day(time.March, 27),
	}
	// A service that runs one day before the weekday calendar starts, and one
	// day after it ends.
	special := []gtfs.CalendarDate{
		{ServiceID: tt.NewKey("special"), Date: day(time.February, 14), ExceptionType: on},
		{ServiceID: tt.NewKey("special"), Date: day(time.April, 4), ExceptionType: on},
	}
	tcs := []struct {
		name          string
		calendars     []gtfs.Calendar
		calendarDates []gtfs.CalendarDate
		earliest      tt.Date
		latest        tt.Date
	}{
		{"calendar", []gtfs.Calendar{weekdays}, nil, day(time.March, 2), day(time.March, 27)},
		{"calendar dates only", nil, special, day(time.February, 14), day(time.April, 4)},
		{"both", []gtfs.Calendar{weekdays}, special, day(time.February, 14), day(time.April, 4)},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			reader := direct.NewReader()
			reader.AgencyList = []gtfs.Agency{{
				AgencyID:       tt.NewString("a"),
				AgencyName:     tt.NewString("A"),
				AgencyURL:      tt.NewUrl("http://example.com"),
				AgencyTimezone: tt.NewTimezone("America/Los_Angeles"),
			}}
			reader.CalendarList = tc.calendars
			reader.CalendarDateList = tc.calendarDates

			fvsw, err := NewFeedVersionServiceWindowFromReader(reader)
			require.NoError(t, err)
			assert.Equal(t, tc.earliest.String(), fvsw.EarliestCalendarDate.String())
			assert.Equal(t, tc.latest.String(), fvsw.LatestCalendarDate.String())

			fvStats, err := NewFeedStatsFromReader(reader)
			require.NoError(t, err)
			assert.Equal(t, tc.earliest.String(), fvStats.ServiceWindow.EarliestCalendarDate.String())
			assert.Equal(t, tc.latest.String(), fvStats.ServiceWindow.LatestCalendarDate.String())
		})
	}
}
