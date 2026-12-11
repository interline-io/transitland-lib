package stats

import (
	"context"

	"github.com/interline-io/transitland-lib/adapters"
	"github.com/interline-io/transitland-lib/adapters/empty"
	"github.com/interline-io/transitland-lib/copier"
	"github.com/interline-io/transitland-lib/dmfr"
	"github.com/interline-io/transitland-lib/gtfs"
	"github.com/interline-io/transitland-lib/tt"
)

type FeedVersionServiceWindowBuilder struct {
	fvsw     dmfr.FeedVersionServiceWindow
	services serviceSet
}

func NewFeedVersionServiceWindowFromReader(reader adapters.Reader) (dmfr.FeedVersionServiceWindow, error) {
	ret := dmfr.FeedVersionServiceWindow{}
	fvswBuilder := NewFeedVersionServiceWindowBuilder()
	if _, err := copier.QuietCopy(
		context.TODO(),
		reader,
		&empty.Writer{},
		func(o *copier.Options) {
			o.AddExtension(fvswBuilder)
		},
	); err != nil {
		return ret, err
	}
	ret, err := fvswBuilder.ServiceWindow()
	if err != nil {
		return ret, err
	}
	return ret, nil
}

func NewFeedVersionServiceWindowBuilder() *FeedVersionServiceWindowBuilder {
	return &FeedVersionServiceWindowBuilder{services: serviceSet{}}
}

func (pp *FeedVersionServiceWindowBuilder) AfterWrite(eid string, ent tt.Entity, emap *tt.EntityMap) error {
	pp.services.add(ent)
	switch v := ent.(type) {
	case *gtfs.Agency:
		if tz, ok := tt.IsValidTimezone(v.AgencyTimezone.Val); ok {
			pp.fvsw.DefaultTimezone.Set(tz)
		}
	case *gtfs.FeedInfo:
		pp.fvsw.FeedStartDate = v.FeedStartDate
		pp.fvsw.FeedEndDate = v.FeedEndDate
	}
	return nil
}

func (pp *FeedVersionServiceWindowBuilder) Copy(adapters.EntityCopier) error {
	return nil
}

// ServiceWindow returns the window, with the earliest and latest dates of the
// feed's services, whether a service has a calendar or only calendar dates.
func (pp *FeedVersionServiceWindowBuilder) ServiceWindow() (dmfr.FeedVersionServiceWindow, error) {
	ret := pp.fvsw
	for _, svc := range pp.services {
		start, end := svc.ServicePeriod()
		// A service without dates has no period.
		if start.IsZero() || end.IsZero() {
			continue
		}
		if !ret.EarliestCalendarDate.Valid || start.Before(ret.EarliestCalendarDate.Val) {
			ret.EarliestCalendarDate.Set(start)
		}
		if !ret.LatestCalendarDate.Valid || end.After(ret.LatestCalendarDate.Val) {
			ret.LatestCalendarDate.Set(end)
		}
	}
	return ret, nil
}
