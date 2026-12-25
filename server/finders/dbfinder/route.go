package dbfinder

import (
	"context"

	"github.com/interline-io/transitland-lib/server/dbutil"
	"github.com/interline-io/transitland-lib/server/model"
	"github.com/interline-io/transitland-lib/tt"
	sq "github.com/irees/squirrel"
)

func (f *Finder) FindRoutes(ctx context.Context, limit *int, after *model.Cursor, ids []int, where *model.RouteFilter) ([]*model.Route, error) {
	var ents []*model.Route
	useActive := &UseActive{
		active:       true,
		materialized: model.ForContext(ctx).UseMaterialized,
	}
	if len(ids) > 0 || (where != nil && where.FeedVersionSha1 != nil) {
		useActive.active = false
	}
	// Onestop IDs that may be previous ones resolve to active routes first, and the
	// query filters by their ids.
	if where != nil && useActive.Active() && where.AllowPreviousOnestopIds != nil && *where.AllowPreviousOnestopIds {
		if osids := allOnestopIDs(where.OnestopID, where.OnestopIds); len(osids) > 0 {
			byID := *where
			byID.OnestopID = nil
			byID.OnestopIds = nil
			byID.AllowPreviousOnestopIds = nil
			// The routes the query would return that have the IDs now.
			currentWhere := byID
			currentWhere.OnestopIds = osids
			var current []*model.Route
			if err := dbutil.Select(ctx, f.db, routeSelect(nil, nil, nil, useActive, f.PermFilter(ctx), &currentWhere), &current); err != nil {
				return nil, queryErr(ctx, err)
			}
			var err error
			ids, err = activeIDsByOnestopID(ctx, f.db, osids, current, func(ent *model.Route) (int, *string) { return ent.ID, ent.OnestopID }, previousRouteIDsSelect)
			if err != nil {
				return nil, queryErr(ctx, err)
			}
			if len(ids) == 0 {
				return nil, nil
			}
			where = &byID
		}
	}
	q := routeSelect(limit, after, ids, useActive, f.PermFilter(ctx), where)
	if err := dbutil.Select(ctx, f.db, q, &ents); err != nil {
		return nil, queryErr(ctx, err)
	}
	return ents, nil
}

// RouteOnestopIDHistory returns the feed and route_id of each route that had one
// of osids in any version of its feed, ordered by feed and route_id.
// It reads every feed, whatever the request's permissions.
func (f *Finder) RouteOnestopIDHistory(ctx context.Context, osids []string) ([]model.FeedEntityID, error) {
	var ents []model.FeedEntityID
	q := routeOnestopIDHistorySelect(osids).OrderBy("feed_versions.feed_id", "feed_version_route_onestop_ids.entity_id")
	if err := dbutil.Select(ctx, f.db, q, &ents); err != nil {
		return nil, queryErr(ctx, err)
	}
	return ents, nil
}

// routeOnestopIDHistorySelect selects the feed and route_id of each route that
// had one of the onestop IDs in any version of its feed.
func routeOnestopIDHistorySelect(osids []string) sq.SelectBuilder {
	return sq.StatementBuilder.
		Select("feed_version_route_onestop_ids.entity_id", "feed_versions.feed_id").
		Distinct().
		From("feed_version_route_onestop_ids").
		Join("feed_versions on feed_versions.id = feed_version_route_onestop_ids.feed_version_id").
		Where(In("feed_version_route_onestop_ids.onestop_id", osids))
}

// previousRouteIDsSelect finds the active routes with the feed and route_id of a
// route that ever had one of the onestop IDs.
func previousRouteIDsSelect(osids []string) sq.SelectBuilder {
	return sq.StatementBuilder.
		Select("gtfs_routes.id").
		FromSelect(routeOnestopIDHistorySelect(osids), "hist").
		Join("feed_states on feed_states.feed_id = hist.feed_id").
		Join("gtfs_routes on gtfs_routes.feed_version_id = feed_states.materialized_feed_version_id and gtfs_routes.route_id = hist.entity_id")
}

// RouteStopBuffer buffers a route's stops, given as points.
func (f *Finder) RouteStopBuffer(ctx context.Context, radius *float64, points []*model.BufferPoint) (*model.RouteStopBuffer, error) {
	var ent model.RouteStopBuffer
	if err := dbutil.Get(ctx, f.db, routeStopBufferSelect(radius, points), &ent); err != nil {
		return nil, queryErr(ctx, err)
	}
	return &ent, nil
}

func (f *Finder) RouteAttributesByRouteIDs(ctx context.Context, ids []int) ([]*model.RouteAttribute, []error) {
	var ents []*model.RouteAttribute
	q := sq.StatementBuilder.Select("*").From("ext_plus_route_attributes").Where(In("route_id", ids))
	if err := dbutil.Select(ctx, f.db, q, &ents); err != nil {
		return nil, queryErrs(ctx, len(ids), err)
	}
	return arrangeBy(ids, ents, func(ent *model.RouteAttribute) int { return ent.RouteID }), nil
}

// agencyRouteType is one distinct route type operated by an agency.
type agencyRouteType struct {
	AgencyID  int `db:"agency_id"`
	RouteType int `db:"route_type"`
}

// RouteTypesByAgencyIDs returns the distinct route types of each agency's routes.
//
// The count of types is small and bounded, so this answers what paging an agency's
// routes to collect their types cannot: an agency with thousands of routes still
// costs one indexed pass.
func (f *Finder) RouteTypesByAgencyIDs(ctx context.Context, ids []int) ([][]int, []error) {
	var ents []agencyRouteType
	q := sq.StatementBuilder.
		Select("gtfs_routes.agency_id", "gtfs_routes.route_type").
		Distinct().
		From("gtfs_routes").
		Join("feed_versions ON feed_versions.id = gtfs_routes.feed_version_id").
		Join("current_feeds ON current_feeds.id = feed_versions.feed_id").
		Where(In("gtfs_routes.agency_id", ids)).
		OrderBy("gtfs_routes.agency_id", "gtfs_routes.route_type")
	q = pfJoinCheckFv(q, f.PermFilter(ctx))
	if err := dbutil.Select(ctx, f.db, q, &ents); err != nil {
		return nil, queryErrs(ctx, len(ids), err)
	}
	grouped := arrangeGroup(ids, ents, func(ent agencyRouteType) int { return ent.AgencyID })
	ret := make([][]int, len(grouped))
	for i, ents := range grouped {
		routeTypes := make([]int, 0, len(ents))
		for _, ent := range ents {
			routeTypes = append(routeTypes, ent.RouteType)
		}
		ret[i] = routeTypes
	}
	return ret, nil
}

func (f *Finder) RoutesByIDs(ctx context.Context, ids []int) ([]*model.Route, []error) {
	ents, err := f.FindRoutes(ctx, nil, nil, ids, nil)
	if err != nil {
		return nil, queryErrs(ctx, len(ids), err)
	}
	return arrangeBy(ids, ents, func(ent *model.Route) int { return ent.ID }), nil
}

func (f *Finder) RouteStopsByStopIDs(ctx context.Context, limit *int, keys []int) ([][]*model.RouteStop, error) {
	var ents []*model.RouteStop
	err := dbutil.Select(ctx,
		f.db,
		lateralWrap(
			quickSelectOrder("tl_route_stops", limit, nil, nil, "stop_id"),
			"gtfs_stops",
			"id",
			"tl_route_stops",
			"stop_id",
			keys,
		),
		&ents,
	)
	return arrangeGroup(keys, ents, func(ent *model.RouteStop) int { return ent.StopID }), queryErr(ctx, err)
}

func (f *Finder) RouteHeadwaysByRouteIDs(ctx context.Context, limit *int, keys []int) ([][]*model.RouteHeadway, error) {
	var ents []*model.RouteHeadway
	err := dbutil.Select(ctx,
		f.db,
		lateralWrap(
			quickSelectOrder("tl_route_headways", limit, nil, nil, "route_id"),
			"gtfs_routes",
			"id",
			"tl_route_headways",
			"route_id",
			keys,
		),
		&ents,
	)
	return arrangeGroup(keys, ents, func(ent *model.RouteHeadway) int { return ent.RouteID }), queryErr(ctx, err)
}

// RouteStopPatternsByRouteIDs aggregates each route's trips into its distinct stop
// patterns, optionally restricted to the trips running on a service date.
func (f *Finder) RouteStopPatternsByRouteIDs(ctx context.Context, limit *int, where *model.RouteStopPatternFilter, keys []model.FVPair) ([][]*model.RouteStopPattern, error) {
	// Grouped by feed version so each resolves the requested date against its own
	// service window. A batch spanning several is rare, and the window is cached.
	groups := map[int][]int{}
	for _, key := range keys {
		groups[key.FeedVersionID] = append(groups[key.FeedVersionID], key.EntityID)
	}
	var ents []*model.RouteStopPattern
	for fvid, routeIds := range groups {
		q := sq.StatementBuilder.
			Select(
				"gtfs_trips.feed_version_id",
				"gtfs_trips.route_id",
				"gtfs_trips.direction_id",
				"gtfs_trips.stop_pattern_id",
				"count(*) as count",
				"min(gtfs_trips.id) as representative_trip_id",
			).
			From("gtfs_trips").
			Where(In("gtfs_trips.route_id", routeIds)).
			GroupBy("gtfs_trips.feed_version_id,gtfs_trips.route_id,gtfs_trips.direction_id,gtfs_trips.stop_pattern_id").
			OrderBy("gtfs_trips.route_id,count desc").
			Limit(finderCheckLimit(limit))
		// The service date whose trips are counted, and the requested date it
		// reports.
		var serviceDate, askedDate *tt.Date
		if where != nil {
			// A feed version whose window has not been computed resolves the date as
			// given rather than failing: the lookup errors outright when the row is
			// missing, and one such feed version would otherwise take down every route
			// in the batch, including those from healthy feed versions.
			fvsw, _ := f.FindFeedVersionServiceWindow(ctx, fvid)
			var err error
			serviceDate, askedDate, err = model.ResolveServiceDate(where.ServiceDate, where.RelativeDate, nilOr(where.UseServiceWindow, false), fvsw)
			if err != nil {
				return nil, err
			}
			// Trip IDs only for a date: without one, a pattern's trips span every
			// calendar.
			if serviceDate != nil {
				q = serviceDateLateral(q, *serviceDate).Column("json_agg(gtfs_trips.id ORDER BY gtfs_trips.id) AS trip_ids")
			}
		}
		var groupEnts []*model.RouteStopPattern
		if err := dbutil.Select(ctx, f.db, q, &groupEnts); err != nil {
			return nil, queryErr(ctx, err)
		}
		for _, ent := range groupEnts {
			ent.ServiceDate = askedDate
		}
		ents = append(ents, groupEnts...)
	}
	return arrangeGroup(keys, ents, func(ent *model.RouteStopPattern) model.FVPair {
		return model.FVPair{FeedVersionID: ent.FeedVersionID, EntityID: ent.RouteID}
	}), nil
}

// RouteRepresentativeShapesByRouteIDs returns the shapes in tl_route_representative_shapes
// for each route, in rank order.
func (f *Finder) RouteRepresentativeShapesByRouteIDs(ctx context.Context, limit *int, keys []int) ([][]*model.RouteRepresentativeShape, error) {
	var ents []*model.RouteRepresentativeShape
	q := sq.StatementBuilder.
		Select(
			"tl_route_representative_shapes.route_id",
			"tl_route_representative_shapes.shape_id",
			"tl_route_representative_shapes.direction_id",
			"tl_route_representative_shapes.rank",
			"tl_route_representative_shapes.generated",
			"tl_route_representative_shapes.length",
			"tl_route_representative_shapes.max_segment_length",
			"tl_route_representative_shapes.first_point_max_distance",
		).
		From("tl_route_representative_shapes").
		Where(In("tl_route_representative_shapes.route_id", keys)).
		OrderBy("tl_route_representative_shapes.route_id", "tl_route_representative_shapes.rank")
	err := dbutil.Select(ctx, f.db, q, &ents)
	groups := arrangeGroup(keys, ents, func(ent *model.RouteRepresentativeShape) int { return ent.RouteID })
	// A route has a handful of representative shapes, so each route's are read whole
	// and cut to the limit here rather than by a lateral join per route.
	n := int(finderCheckLimit(limit))
	for i, g := range groups {
		if len(g) > n {
			groups[i] = g[:n]
		}
	}
	return groups, queryErr(ctx, err)
}

func (f *Finder) RoutesByAgencyIDs(ctx context.Context, limit *int, where *model.RouteFilter, keys []int) ([][]*model.Route, error) {
	var ents []*model.Route
	err := dbutil.Select(ctx,
		f.db,
		lateralWrap(
			// Always in the agency's feed version; see lateralWrap.
			routeSelect(limit, nil, nil, nil, f.PermFilter(ctx), where).
				Where("gtfs_routes.feed_version_id = out.feed_version_id"),
			"gtfs_agencies",
			"id",
			"gtfs_routes",
			"agency_id",
			keys,
		),
		&ents,
	)
	return arrangeGroup(keys, ents, func(ent *model.Route) int { return ent.AgencyID.Int() }), queryErr(ctx, err)
}

// RoutesByFeedVersionRouteIDs looks up routes by GTFS route_id within a feed version.
func (f *Finder) RoutesByFeedVersionRouteIDs(ctx context.Context, keys []model.FVEntityID) ([]*model.Route, []error) {
	var ents []*model.Route
	for fvid, routeIds := range groupFVEntityIDs(keys) {
		q := routeSelect(nil, nil, nil, nil, f.PermFilter(ctx), nil).
			Where(sq.Eq{"gtfs_routes.feed_version_id": fvid}).
			Where(In("gtfs_routes.route_id", routeIds))
		var group []*model.Route
		if err := dbutil.Select(ctx, f.db, q, &group); err != nil {
			return nil, queryErrs(ctx, len(keys), err)
		}
		ents = append(ents, group...)
	}
	return arrangeBy(keys, ents, func(ent *model.Route) model.FVEntityID {
		return model.FVEntityID{FeedVersionID: ent.FeedVersionID, EntityID: ent.RouteID.Val}
	}), nil
}

func (f *Finder) RoutesByFeedVersionIDs(ctx context.Context, limit *int, where *model.RouteFilter, keys []int) ([][]*model.Route, error) {
	var ents []*model.Route
	err := dbutil.Select(ctx,
		f.db,
		lateralWrap(
			routeSelect(limit, nil, nil, nil, f.PermFilter(ctx), where),
			"feed_versions",
			"id",
			"gtfs_routes",
			"feed_version_id",
			keys,
		),
		&ents,
	)
	return arrangeGroup(keys, ents, func(ent *model.Route) int { return ent.FeedVersionID }), queryErr(ctx, err)
}

func (f *Finder) RouteStopsByRouteIDs(ctx context.Context, limit *int, keys []int) ([][]*model.RouteStop, error) {
	var ents []*model.RouteStop
	err := dbutil.Select(ctx,
		f.db,
		lateralWrap(
			quickSelectOrder("tl_route_stops", limit, nil, nil, "stop_id"),
			"gtfs_routes",
			"id",
			"tl_route_stops",
			"route_id",
			keys,
		),
		&ents,
	)
	return arrangeGroup(keys, ents, func(ent *model.RouteStop) int { return ent.RouteID }), queryErr(ctx, err)
}

func (f *Finder) ShapesByIDs(ctx context.Context, ids []int) ([]*model.Shape, []error) {
	var ents []*model.Shape
	err := dbutil.Select(ctx,
		f.db,
		quickSelect("gtfs_shapes", nil, nil, ids),
		&ents,
	)
	if err != nil {
		return nil, queryErrs(ctx, len(ids), err)
	}
	return arrangeBy(ids, ents, func(ent *model.Shape) int { return ent.ID }), nil
}

func routeSelect(limit *int, after *model.Cursor, ids []int, useActive *UseActive, permFilter *model.PermFilter, where *model.RouteFilter) sq.SelectBuilder {
	q := sq.StatementBuilder.Select(
		"gtfs_routes.id",
		"gtfs_routes.feed_version_id",
		"gtfs_routes.agency_id",
		"gtfs_routes.route_id",
		"gtfs_routes.route_short_name",
		"gtfs_routes.route_long_name",
		"gtfs_routes.route_color",
		"gtfs_routes.route_desc",
		"gtfs_routes.route_type",
		"gtfs_routes.route_url",
		"gtfs_routes.route_text_color",
		"gtfs_routes.route_sort_order",
		"gtfs_routes.network_id",
		"gtfs_routes.as_route",
		"gtfs_routes.continuous_pickup",
		"gtfs_routes.continuous_drop_off",
		"gtfs_routes.cemv_support",
		"current_feeds.id AS feed_id",
		"current_feeds.onestop_id AS feed_onestop_id",
		"feed_versions.sha1 AS feed_version_sha1",
		useActive.UseTable(
			"coalesce(feed_version_route_onestop_ids.onestop_id, '') as onestop_id",
			"coalesce(gtfs_routes.onestop_id, '') as onestop_id",
		),
	).
		From(useActive.UseTable("gtfs_routes", "tl_materialized_active_routes as gtfs_routes")).
		Join("feed_versions ON feed_versions.id = gtfs_routes.feed_version_id").
		Join("current_feeds ON current_feeds.id = feed_versions.feed_id").
		Limit(finderCheckLimit(limit))

	// Handle previous OnestopIds
	if where != nil {
		if where.OnestopID != nil {
			where.OnestopIds = append(where.OnestopIds, *where.OnestopID)
		}
		if len(where.OnestopIds) > 0 && where.AllowPreviousOnestopIds != nil && *where.AllowPreviousOnestopIds {
			// Lookups of active routes resolve these IDs first, in FindRoutes.
			sub := sq.StatementBuilder.
				Select(
					"feed_version_route_onestop_ids.onestop_id",
					"feed_version_route_onestop_ids.entity_id",
					"feed_versions.feed_id",
				).
				Distinct().Options("on (feed_version_route_onestop_ids.onestop_id, feed_version_route_onestop_ids.entity_id, feed_versions.feed_id)").
				From("feed_version_route_onestop_ids").
				Join("feed_versions on feed_versions.id = feed_version_route_onestop_ids.feed_version_id").
				Where(In("feed_version_route_onestop_ids.onestop_id", where.OnestopIds)).
				OrderBy("feed_version_route_onestop_ids.onestop_id, feed_version_route_onestop_ids.entity_id, feed_versions.feed_id, feed_versions.id DESC")
			routeLookupCte := sq.CTE{
				Materialized: true,
				Alias:        "feed_version_route_onestop_ids",
				Expression:   sub,
			}
			q = q.
				WithCTE(routeLookupCte).
				Join("feed_version_route_onestop_ids on feed_version_route_onestop_ids.entity_id = gtfs_routes.route_id and feed_version_route_onestop_ids.feed_id = feed_versions.feed_id")
		} else if useActive.Materialized() {
			// The materialized table carries each active route's onestop_id under its own
			// index, as it does for stops; see stopSelect.
			if len(where.OnestopIds) > 0 {
				q = q.Where(In("gtfs_routes.onestop_id", where.OnestopIds))
			}
		} else {
			q = q.JoinClause(`LEFT JOIN feed_version_route_onestop_ids ON feed_version_route_onestop_ids.entity_id = gtfs_routes.route_id and feed_version_route_onestop_ids.feed_version_id = gtfs_routes.feed_version_id`)
			if len(where.OnestopIds) > 0 {
				q = q.Where(In("feed_version_route_onestop_ids.onestop_id", where.OnestopIds))
			}
		}
	} else if !useActive.Materialized() {
		// For the onestop_id column, which the materialized table carries itself.
		q = q.JoinClause(`LEFT JOIN feed_version_route_onestop_ids ON feed_version_route_onestop_ids.entity_id = gtfs_routes.route_id and feed_version_route_onestop_ids.feed_version_id = gtfs_routes.feed_version_id`)
	}

	if where != nil {
		if len(where.AgencyIds) > 0 {
			q = q.Where(In("gtfs_routes.agency_id", where.AgencyIds))
		}
		if where.RouteID != nil {
			q = q.Where(sq.Eq{"gtfs_routes.route_id": *where.RouteID})
		}
		if where.RouteType != nil {
			where.RouteTypes = append(where.RouteTypes, *where.RouteType)
		}
		if len(where.RouteTypes) > 0 {
			q = q.Where(sq.Eq{"gtfs_routes.route_type": where.RouteTypes})
		}
		if where.FeedVersionSha1 != nil {
			q = q.Where("feed_versions.id = (select id from feed_versions where sha1 = ? limit 1)", *where.FeedVersionSha1)
		}
		if where.FeedOnestopID != nil {
			q = q.Where(sq.Eq{"current_feeds.onestop_id": *where.FeedOnestopID})
		}
		if where.Serviced != nil {
			q = q.JoinClause(`left join lateral (select tlrs.route_id from tl_route_stops tlrs where tlrs.route_id = gtfs_routes.id limit 1) scount on true`)
			if *where.Serviced {
				q = q.Where(sq.NotEq{"scount.route_id": nil})
			} else {
				q = q.Where(sq.Eq{"scount.route_id": nil})
			}
		}
		if where.OperatorOnestopID != nil {
			q = q.
				Join("gtfs_agencies ON gtfs_agencies.id = gtfs_routes.agency_id").
				JoinClause("LEFT JOIN current_operators_in_feed coif ON coif.feed_id = feed_versions.feed_id AND coif.resolved_gtfs_agency_id = gtfs_agencies.agency_id").
				Where(sq.Eq{"coif.resolved_onestop_id": *where.OperatorOnestopID})
		}
		if where.ServesStopOnestopID != nil {
			q = q.JoinClause(`JOIN (
				SELECT DISTINCT ON (tlrs.route_id) tlrs.route_id
				FROM feed_version_stop_onestop_ids fvsoid
				JOIN gtfs_stops gs ON gs.stop_id = fvsoid.entity_id AND gs.feed_version_id = fvsoid.feed_version_id
				JOIN tl_route_stops tlrs ON tlrs.stop_id = gs.id
				WHERE fvsoid.onestop_id = ?
			) tlrs_stop ON tlrs_stop.route_id = gtfs_routes.id`, *where.ServesStopOnestopID)
		}
		// Handle license filtering
		q = licenseFilter(where.License, q)

		// Text search
		if where.Search != nil && len(*where.Search) > 1 {
			rank, wc := tsTableQuery("gtfs_routes", *where.Search)
			q = q.Column(rank).Where(wc)
		}
	}

	// Handle geom search
	if where != nil {
		loc := where.Location
		if loc == nil {
			loc = &model.RouteLocationFilter{
				Bbox:    where.Bbox,
				Near:    where.Near,
				Polygon: where.Within,
			}
		}
		if loc.Bbox != nil {
			q = q.JoinClause(`JOIN (
				SELECT DISTINCT ON (tlrs.route_id) tlrs.route_id FROM gtfs_stops
				JOIN tl_route_stops tlrs ON gtfs_stops.id = tlrs.stop_id
				WHERE ST_Intersects(gtfs_stops.geometry, ST_MakeEnvelope(?,?,?,?,4326))
			) tlrs_bbox on tlrs_bbox.route_id = gtfs_routes.id`, loc.Bbox.MinLon, loc.Bbox.MinLat, loc.Bbox.MaxLon, loc.Bbox.MaxLat)
		}
		if loc.Polygon != nil && loc.Polygon.Valid {
			q = q.JoinClause(`JOIN (
				SELECT DISTINCT ON (tlrs.route_id) tlrs.route_id FROM gtfs_stops
				JOIN tl_route_stops tlrs ON gtfs_stops.id = tlrs.stop_id
				WHERE ST_Intersects(gtfs_stops.geometry, ?)
			) tlrs_within on tlrs_within.route_id = gtfs_routes.id`, loc.Polygon)
		}
		if loc.Near != nil {
			radius := checkFloat(&loc.Near.Radius, 0, 1_000_000)
			q = q.JoinClause(`JOIN (
				SELECT DISTINCT ON (tlrs.route_id) tlrs.route_id FROM gtfs_stops
				JOIN tl_route_stops tlrs ON gtfs_stops.id = tlrs.stop_id
				WHERE ST_DWithin(gtfs_stops.geometry, ST_MakePoint(?,?), ?)
			) tlrs_near on tlrs_near.route_id = gtfs_routes.id`, loc.Near.Lon, loc.Near.Lat, radius)
		}
		if loc.Focus != nil {
			// Materialized routes carry geometry_simplified; otherwise sort against the
			// route's primary (rank 0) representative shape.
			orderExpr := sq.Expr(
				useActive.UseTable(
					"rep_shape.geometry <-> ST_MakePoint(?,?), gtfs_routes.id",
					"gtfs_routes.geometry_simplified <-> ST_MakePoint(?,?), gtfs_routes.id",
				),
				loc.Focus.Lon,
				loc.Focus.Lat)
			q = q.
				Join("tl_route_representative_shapes rep0 ON rep0.route_id = gtfs_routes.id AND rep0.rank = 0").
				Join("gtfs_shapes rep_shape ON rep_shape.id = rep0.shape_id").
				OrderByClause(orderExpr)
		}
	}

	if useActive.Active() {
		q = q.Join("feed_states on feed_states.materialized_feed_version_id = gtfs_routes.feed_version_id")
	}
	if len(ids) > 0 {
		q = q.Where(In("gtfs_routes.id", ids))
	}

	// Default ordering
	q = q.OrderBy("gtfs_routes.feed_version_id,gtfs_routes.id")

	// Handle cursor. A request can name any row, so the cursor's row goes through gatedRows.
	if after != nil && after.Valid && after.ID > 0 {
		if where != nil && where.Location != nil && where.Location.Focus != nil {
			// The cursor compares the page's sort key, measuring distance with <-> as the
			// ORDER BY does: ST_Distance measures on the spheroid, <-> on a sphere.
			focus := where.Location.Focus
			if useActive.Materialized() {
				// When materialized, we have tl_materialized_active_routes set as 'gtfs_routes', which has a 'geometry_simplified' column
				cursorRow := gatedRows("tl_materialized_active_routes", permFilter).
					Column("tl_materialized_active_routes.geometry_simplified <-> ST_MakePoint(?,?)", focus.Lon, focus.Lat).
					Column("tl_materialized_active_routes.id").
					Where(sq.Eq{"tl_materialized_active_routes.id": after.ID})
				q = q.Where(sq.Expr("(gtfs_routes.geometry_simplified <-> ST_MakePoint(?,?), gtfs_routes.id) > (?)", focus.Lon, focus.Lat, cursorRow))
			} else {
				cursorRow := gatedRows("tl_route_representative_shapes", permFilter).
					Column("gtfs_shapes.geometry <-> ST_MakePoint(?,?)", focus.Lon, focus.Lat).
					Column("tl_route_representative_shapes.route_id").
					Join("gtfs_shapes ON gtfs_shapes.id = tl_route_representative_shapes.shape_id").
					Where(sq.Eq{"tl_route_representative_shapes.route_id": after.ID, "tl_route_representative_shapes.rank": 0})
				q = q.Where(sq.Expr("(rep_shape.geometry <-> ST_MakePoint(?,?), gtfs_routes.id) > (?)", focus.Lon, focus.Lat, cursorRow))
			}
		} else if after.FeedVersionID == 0 {
			cursorRow := gatedRows("gtfs_routes", permFilter).Where(sq.Eq{"gtfs_routes.id": after.ID})
			q = q.
				Where(sq.Expr("gtfs_routes.feed_version_id >= (?)", cursorRow.Columns("gtfs_routes.feed_version_id"))).
				Where(sq.Expr("(gtfs_routes.feed_version_id, gtfs_routes.id) > (?)", cursorRow.Columns("gtfs_routes.feed_version_id", "gtfs_routes.id")))
		} else {
			q = q.
				Where(sq.Expr("gtfs_routes.feed_version_id >= ?", after.FeedVersionID)).
				Where(sq.Expr("(gtfs_routes.feed_version_id, gtfs_routes.id) > (?,?)", after.FeedVersionID, after.ID))
		}
	}

	// Handle permissions
	q = JoinImported(q)
	q = pfJoinCheckFv(q, permFilter)
	return q
}

// routeStopBufferSelect buffers points.
func routeStopBufferSelect(radius *float64, points bufferPoints) sq.SelectBuilder {
	r := checkFloat(radius, 0, 2000.0)
	q := sq.StatementBuilder.
		Select(
			"ST_Collect(buffer_points.geometry::geometry)::geography AS stop_points",
			// The hull of one or two stops, or of stops in a line, is a point or
			// a line rather than a polygon, so it is left out.
			"CASE WHEN ST_Dimension(ST_ConvexHull(ST_Collect(buffer_points.geometry::geometry))) = 2 THEN ST_ConvexHull(ST_Collect(buffer_points.geometry::geometry))::geography END AS stop_convexhull",
		).
		Column(sq.Expr("ST_Buffer(ST_Collect(buffer_points.geometry::geometry)::geography, ?, 4)::geography AS stop_buffer", r)). // column expr
		From("buffer_points").
		WithCTE(sq.CTE{Alias: "buffer_points", Expression: points})
	return q
}
