package stats

import (
	"github.com/interline-io/transitland-lib/gtfs"
	"github.com/interline-io/transitland-lib/service"
	"github.com/interline-io/transitland-lib/tt"
)

// serviceSet collects the services of the calendars and calendar dates a copy
// writes, by service id. It includes a service with only calendar dates, which
// has no calendar unless the copier's NormalizeServiceIDs option generates one.
type serviceSet map[string]*service.Service

// add adds a calendar's service, or a calendar date to its service.
func (s serviceSet) add(ent tt.Entity) {
	switch v := ent.(type) {
	case *gtfs.Calendar:
		s[v.ServiceID.Val] = service.NewService(*v)
	case *gtfs.CalendarDate:
		svc, ok := s[v.ServiceID.Val]
		if !ok {
			svc = service.NewService(gtfs.Calendar{ServiceID: tt.NewString(v.ServiceID.Val)})
			s[v.ServiceID.Val] = svc
		}
		// Without validators, a date with an invalid exception type can arrive
		// here. The service leaves it out, as NewService does.
		_ = svc.AddCalendarDate(*v)
	}
}
