package gql

import (
	"context"

	"github.com/99designs/gqlgen/graphql"
	"github.com/interline-io/transitland-lib/internal/generated/gqlout"
	"github.com/interline-io/transitland-lib/server/model"
	"github.com/interline-io/transitland-lib/tlxy"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

// RESOLVER_DEFAULT_LIMIT is the default API limit
const (
	RESOLVER_DEFAULT_LIMIT             = 100
	RESOLVER_FEED_MAXLIMIT             = 100_000
	RESOLVER_CENSUS_MAXLIMIT           = 100_000
	RESOLVER_GEOHASH_MAXLIMIT          = 100_000
	RESOLVER_STOP_OBSERVATION_MAXLIMIT = 100_000
	RESOLVER_LOCATION_MAXLIMIT         = 100_000
	RESOLVER_SEGMENT_MAXLIMIT          = 100_000
	RESOLVER_SHAPE_MAXLIMIT            = 100_000
	// A busy route runs close to 1,000 trips in a week, so the default limit
	// truncates a multi-week range without an error.
	RESOLVER_TRIP_MAXLIMIT = 100_000
	// Route.patterns and a pattern's timetable take no limit argument, but their
	// grouped loaders still need one, and the API-wide limits would cut a long
	// route's patterns or a long trip's stop times short without an error.
	RESOLVER_PATTERN_MAXLIMIT = 100_000
	// A large feed can have tens of thousands of fare products, stop areas,
	// pathways, transfers or translations; clients can fetch each of these
	// tables in one request.
	RESOLVER_GTFS_TABLE_MAXLIMIT = 100_000
)

// RESOLVER_MAXLIMIT is the API limit maximum
var RESOLVER_MAXLIMIT = 1_000

// BadUserInputCode is the extensions.code of an error the request caused, such
// as an argument past a limit.
const BadUserInputCode = "BAD_USER_INPUT"

// badUserInput returns an error the request caused.
func badUserInput(msg string) error {
	return &gqlerror.Error{Message: msg, Extensions: map[string]any{"code": BadUserInputCode}}
}

// resolverCheckLimit checks the limit is positive and below the maximum limit.
func resolverCheckLimit(limit *int) *int {
	return resolverCheckLimitMax(limit, RESOLVER_MAXLIMIT)
}

// checkLimit checks the limit is positive and below the maximum limit.
func resolverCheckLimitMax(limit *int, maxLimit int) *int {
	return resolverCheckLimitDefault(limit, RESOLVER_DEFAULT_LIMIT, maxLimit)
}

// resolverCheckLimitDefault clamps limit into [0, maxLimit], substituting
// defaultLimit when the caller passed none. Fields whose natural result set is
// much larger than the API-wide default set their own.
func resolverCheckLimitDefault(limit *int, defaultLimit int, maxLimit int) *int {
	a := defaultLimit
	if limit == nil {
		return &a
	} else {
		a = *limit
	}
	if a < 0 {
		a = 0
	} else if a >= maxLimit {
		a = maxLimit
	}
	return &a
}

// resolverCheckLimitIDs checks the limit of a list that can name its records by
// id. Its default rises to the number of ids, so without a limit the list returns
// every record they name, and naming more ids than maxLimit is an error.
func resolverCheckLimitIDs(limit *int, ids []int, maxLimit int) (*int, error) {
	if len(ids) > maxLimit {
		return nil, badUserInput("too many ids")
	}
	return resolverCheckLimitDefault(limit, max(RESOLVER_DEFAULT_LIMIT, len(ids)), maxLimit), nil
}

func checkCursor(after *int) *model.Cursor {
	var cursor *model.Cursor
	if after != nil {
		c := model.NewCursor(0, *after)
		cursor = &c
	}
	return cursor
}

func checkGeo(maxRadius float64, near *model.PointRadius, bbox *model.BoundingBox) error {
	// No max radius set
	if maxRadius == 0 {
		return nil
	}
	// Check if radius is too large
	if near != nil && near.Radius > maxRadius {
		return badUserInput("radius too large")
	}
	// Check if bbox is too large
	if bbox != nil && !checkBbox(bbox, maxRadius*maxRadius) {
		return badUserInput("bbox too large")
	}
	return nil
}

func checkBbox(bbox *model.BoundingBox, maxAreaM2 float64) bool {
	approxDiag := tlxy.DistanceHaversine(tlxy.Point{Lon: bbox.MinLon, Lat: bbox.MinLat}, tlxy.Point{Lon: bbox.MaxLon, Lat: bbox.MaxLat})
	approxArea := 0.5 * (approxDiag * approxDiag)
	return approxArea < maxAreaM2
}

func ptr[T any, PT *T](v T) PT {
	a := v
	return &a
}

func checkFloat(v *float64, min float64, max float64) float64 {
	if v == nil || *v < min {
		return min
	} else if *v > max {
		return max
	}
	return *v
}

func containsField(ctx context.Context, fieldName string) bool {
	fields := graphql.CollectFieldsCtx(ctx, nil)
	for _, field := range fields {
		if field.Name == fieldName {
			return true
		}
	}
	return false
}

// wantsRTStopTimeUpdate reports whether the selection needs a realtime update
// attached to each stop time.
//
// These are the only fields that read StopTime.RTStopTimeUpdate, so when none
// is selected the lookup is unobservable rather than merely wasted.
func wantsRTStopTimeUpdate(ctx context.Context) bool {
	for _, field := range graphql.CollectFieldsCtx(ctx, nil) {
		switch field.Name {
		case "arrival", "departure", "schedule_relationship":
			return true
		}
	}
	return false
}

func convertScheduleRelationship(sr string) *model.ScheduleRelationship {
	var msr model.ScheduleRelationship
	switch sr {
	case "STATIC":
		msr = model.ScheduleRelationshipStatic
	case "SCHEDULED":
		msr = model.ScheduleRelationshipScheduled
	case "ADDED":
		msr = model.ScheduleRelationshipAdded
	case "CANCELED":
		msr = model.ScheduleRelationshipCanceled
	case "UNSCHEDULED":
		msr = model.ScheduleRelationshipUnscheduled
	case "REPLACEMENT":
		msr = model.ScheduleRelationshipReplacement
	case "DUPLICATED":
		msr = model.ScheduleRelationshipDuplicated
	case "DELETED":
		msr = model.ScheduleRelationshipDeleted
	case "SKIPPED":
		msr = model.ScheduleRelationshipSkipped
	case "NO_DATA":
		msr = model.ScheduleRelationshipNoData
	default:
		return nil
	}
	return &msr
}

// Resolver .
type Resolver struct{}

// Query .
func (r *Resolver) Query() gqlout.QueryResolver { return &queryResolver{r} }

// Mutation .
func (r *Resolver) Mutation() gqlout.MutationResolver { return &mutationResolver{r} }

// Agency .
func (r *Resolver) Agency() gqlout.AgencyResolver { return &agencyResolver{r} }

// Feed .
func (r *Resolver) Feed() gqlout.FeedResolver { return &feedResolver{r} }

// FeedState .
func (r *Resolver) FeedState() gqlout.FeedStateResolver { return &feedStateResolver{r} }

// FeedVersion .
func (r *Resolver) FeedVersion() gqlout.FeedVersionResolver { return &feedVersionResolver{r} }

// Route .
func (r *Resolver) Route() gqlout.RouteResolver { return &routeResolver{r} }

// RouteStop .
func (r *Resolver) RouteStop() gqlout.RouteStopResolver { return &routeStopResolver{r} }

// RouteHeadway .
func (r *Resolver) RouteHeadway() gqlout.RouteHeadwayResolver { return &routeHeadwayResolver{r} }

// RouteRepresentativeShape .
func (r *Resolver) RouteRepresentativeShape() gqlout.RouteRepresentativeShapeResolver {
	return &routeRepresentativeShapeResolver{r}
}

// RouteStopPattern .
func (r *Resolver) RouteStopPattern() gqlout.RouteStopPatternResolver {
	return &routePatternResolver{r}
}

// RouteStopPatternTimetable .
func (r *Resolver) RouteStopPatternTimetable() gqlout.RouteStopPatternTimetableResolver {
	return &routePatternTimetableResolver{r}
}

// RouteStopPatternTimetableGrid .
func (r *Resolver) RouteStopPatternTimetableGrid() gqlout.RouteStopPatternTimetableGridResolver {
	return &routePatternGridResolver{r}
}

// RouteStopPatternTimetableTimeGrid .
func (r *Resolver) RouteStopPatternTimetableTimeGrid() gqlout.RouteStopPatternTimetableTimeGridResolver {
	return &routePatternTimeGridResolver{r}
}

// Segment .
func (r *Resolver) Segment() gqlout.SegmentResolver { return &segmentResolver{r} }

func (r *Resolver) Shape() gqlout.ShapeResolver { return &shapeResolver{r} }

// SegmentPattern .
func (r *Resolver) SegmentPattern() gqlout.SegmentPatternResolver { return &segmentPatternResolver{r} }

// Stop .
func (r *Resolver) Stop() gqlout.StopResolver { return &stopResolver{r} }

// Trip .
func (r *Resolver) Trip() gqlout.TripResolver { return &tripResolver{r} }

// StopTime .
func (r *Resolver) StopTime() gqlout.StopTimeResolver { return &stopTimeResolver{r} }

// Frequency .
func (r *Resolver) Frequency() gqlout.FrequencyResolver { return &frequencyResolver{r} }

// VehiclePosition .
func (r *Resolver) VehiclePosition() gqlout.VehiclePositionResolver {
	return &vehiclePositionResolver{r}
}

// FlexStopTime .
func (r *Resolver) FlexStopTime() gqlout.FlexStopTimeResolver { return &flexStopTimeResolver{r} }

// Location .
func (r *Resolver) Location() gqlout.LocationResolver { return &locationResolver{r} }

// BookingRule .
func (r *Resolver) BookingRule() gqlout.BookingRuleResolver { return &bookingRuleResolver{r} }

// FareAttribute .
func (r *Resolver) FareAttribute() gqlout.FareAttributeResolver { return &fareAttributeResolver{r} }

// FareRule .
func (r *Resolver) FareRule() gqlout.FareRuleResolver { return &fareRuleResolver{r} }

// FareMedia .
func (r *Resolver) FareMedia() gqlout.FareMediaResolver { return &fareMediaResolver{r} }

// FareProduct .
func (r *Resolver) FareProduct() gqlout.FareProductResolver { return &fareProductResolver{r} }

// FareLegRule .
func (r *Resolver) FareLegRule() gqlout.FareLegRuleResolver { return &fareLegRuleResolver{r} }

// FareLegJoinRule .
func (r *Resolver) FareLegJoinRule() gqlout.FareLegJoinRuleResolver {
	return &fareLegJoinRuleResolver{r}
}

// FareTransferRule .
func (r *Resolver) FareTransferRule() gqlout.FareTransferRuleResolver {
	return &fareTransferRuleResolver{r}
}

// RiderCategory .
func (r *Resolver) RiderCategory() gqlout.RiderCategoryResolver { return &riderCategoryResolver{r} }

// Timeframe .
func (r *Resolver) Timeframe() gqlout.TimeframeResolver { return &timeframeResolver{r} }

// Area .
func (r *Resolver) Area() gqlout.AreaResolver { return &areaResolver{r} }

// Network .
func (r *Resolver) Network() gqlout.NetworkResolver { return &networkResolver{r} }

// RouteNetwork .
func (r *Resolver) RouteNetwork() gqlout.RouteNetworkResolver { return &routeNetworkResolver{r} }

// StopArea .
func (r *Resolver) StopArea() gqlout.StopAreaResolver { return &stopAreaResolver{r} }

// LocationGroup .
func (r *Resolver) LocationGroup() gqlout.LocationGroupResolver { return &locationGroupResolver{r} }

// LocationGroupStop .
func (r *Resolver) LocationGroupStop() gqlout.LocationGroupStopResolver {
	return &locationGroupStopResolver{r}
}

// Operator .
func (r *Resolver) Operator() gqlout.OperatorResolver { return &operatorResolver{r} }

// FeedVersionGtfsImport .
func (r *Resolver) FeedVersionGtfsImport() gqlout.FeedVersionGtfsImportResolver {
	return &feedVersionGtfsImportResolver{r}
}

func (r *Resolver) Level() gqlout.LevelResolver {
	return &levelResolver{r}
}

// Calendar .
func (r *Resolver) Calendar() gqlout.CalendarResolver {
	return &calendarResolver{r}
}

// Transfer .
func (r *Resolver) Transfer() gqlout.TransferResolver { return &transferResolver{r} }

// Translation .
func (r *Resolver) Translation() gqlout.TranslationResolver { return &translationResolver{r} }

// Attribution .
func (r *Resolver) Attribution() gqlout.AttributionResolver { return &attributionResolver{r} }

// CensusGeography .
func (r *Resolver) CensusGeography() gqlout.CensusGeographyResolver {
	return &censusGeographyResolver{r}
}

func (r *Resolver) CensusValue() gqlout.CensusValueResolver {
	return &censusValueResolver{r}
}

func (r *Resolver) CensusTable() gqlout.CensusTableResolver {
	return &censusTableResolver{r}
}

// Pathway .
func (r *Resolver) Pathway() gqlout.PathwayResolver {
	return &pathwayResolver{r}
}

// StopExternalReference .
func (r *Resolver) StopExternalReference() gqlout.StopExternalReferenceResolver {
	return &stopExternalReferenceResolver{r}
}

// Directions .
func (r *Resolver) Directions(ctx context.Context, where model.DirectionRequest) (*model.Directions, error) {
	dr := directionsResolver{r}
	return dr.Directions(ctx, where)
}

func (r *Resolver) Place() gqlout.PlaceResolver {
	return &placeResolver{r}
}

func (r *Resolver) ValidationReport() gqlout.ValidationReportResolver {
	return &validationReportResolver{r}
}

func (r *Resolver) ValidationReportErrorGroup() gqlout.ValidationReportErrorGroupResolver {
	return &validationReportErrorGroupResolver{r}
}

func (r *Resolver) CensusDataset() gqlout.CensusDatasetResolver {
	return &censusDatasetResolver{r}
}

func (r *Resolver) CensusSource() gqlout.CensusSourceResolver {
	return &censusSourceResolver{r}
}

func (r *Resolver) CensusLayer() gqlout.CensusLayerResolver {
	return &censusLayerResolver{r}
}
