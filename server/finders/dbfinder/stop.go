package dbfinder

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/interline-io/log"
	"github.com/interline-io/transitland-lib/schema/ne"
	"github.com/interline-io/transitland-lib/server/dbutil"
	"github.com/interline-io/transitland-lib/server/model"
	"github.com/interline-io/transitland-lib/tlxy"
	"github.com/interline-io/transitland-lib/tt"
	sq "github.com/irees/squirrel"
	"github.com/twpayne/go-geom"
	"github.com/twpayne/go-geom/encoding/geojson"
)

func (f *Finder) FindStops(ctx context.Context, limit *int, after *model.Cursor, ids []int, where *model.StopFilter) ([]*model.Stop, error) {
	var ents []*model.Stop
	useActive := &UseActive{
		active:       true,
		materialized: model.ForContext(ctx).UseMaterialized,
	}
	if len(ids) > 0 || (where != nil && where.FeedVersionSha1 != nil) {
		useActive.active = false
	}
	// Onestop IDs that may be previous ones resolve to active stops first, and the
	// query filters by their ids.
	if where != nil && useActive.Active() && where.AllowPreviousOnestopIds != nil && *where.AllowPreviousOnestopIds {
		if osids := allOnestopIDs(where.OnestopID, where.OnestopIds); len(osids) > 0 {
			// Temporary instrumentation; see probeAllowPrev.
			if allowPrevProbeEnabled {
				f.probeAllowPrev(ctx, osids)
			}
			byID := *where
			byID.OnestopID = nil
			byID.OnestopIds = nil
			byID.AllowPreviousOnestopIds = nil
			// The stops the query would return that have the IDs now.
			currentWhere := byID
			currentWhere.OnestopIds = osids
			var current []*model.Stop
			if err := dbutil.Select(ctx, f.db, stopSelect(nil, nil, nil, useActive, f.PermFilter(ctx), &currentWhere), &current); err != nil {
				return nil, queryErr(ctx, err)
			}
			var err error
			ids, err = activeIDsByOnestopID(ctx, f.db, osids, current, func(ent *model.Stop) (int, *string) { return ent.ID, ent.OnestopID }, previousStopIDsSelect)
			if err != nil {
				return nil, queryErr(ctx, err)
			}
			if len(ids) == 0 {
				return nil, nil
			}
			where = &byID
		}
	}
	q := stopSelect(limit, after, ids, useActive, f.PermFilter(ctx), where)
	if err := dbutil.Select(ctx, f.db, q, &ents); err != nil {
		return nil, queryErr(ctx, err)
	}
	return ents, nil
}

// StopOnestopIDHistory returns the feed and stop_id of each stop that had one of
// osids in any version of its feed, ordered by feed and stop_id.
// It reads every feed, whatever the request's permissions.
func (f *Finder) StopOnestopIDHistory(ctx context.Context, osids []string) ([]model.FeedEntityID, error) {
	var ents []model.FeedEntityID
	q := stopOnestopIDHistorySelect(osids).OrderBy("feed_versions.feed_id", "feed_version_stop_onestop_ids.entity_id")
	if err := dbutil.Select(ctx, f.db, q, &ents); err != nil {
		return nil, queryErr(ctx, err)
	}
	return ents, nil
}

// stopOnestopIDHistorySelect selects the feed and stop_id of each stop that had
// one of the onestop IDs in any version of its feed.
func stopOnestopIDHistorySelect(osids []string) sq.SelectBuilder {
	return sq.StatementBuilder.
		Select("feed_version_stop_onestop_ids.entity_id", "feed_versions.feed_id").
		Distinct().
		From("feed_version_stop_onestop_ids").
		Join("feed_versions on feed_versions.id = feed_version_stop_onestop_ids.feed_version_id").
		Where(In("feed_version_stop_onestop_ids.onestop_id", osids))
}

// previousStopIDsSelect finds the active stops with the feed and stop_id of a stop
// that ever had one of the onestop IDs.
func previousStopIDsSelect(osids []string) sq.SelectBuilder {
	return sq.StatementBuilder.
		Select("gtfs_stops.id").
		FromSelect(stopOnestopIDHistorySelect(osids), "hist").
		Join("feed_states on feed_states.feed_id = hist.feed_id").
		Join("gtfs_stops on gtfs_stops.feed_version_id = feed_states.materialized_feed_version_id and gtfs_stops.stop_id = hist.entity_id")
}

func (f *Finder) StopExternalReferencesByStopIDs(ctx context.Context, ids []int) ([]*model.StopExternalReference, []error) {
	var ents []*model.StopExternalReference
	q := sq.StatementBuilder.Select("*").From("tl_stop_external_references").Where(In("stop_id", ids))
	if err := dbutil.Select(ctx, f.db, q, &ents); err != nil {
		return nil, queryErrs(ctx, len(ids), err)
	}
	return arrangeBy(ids, ents, func(ent *model.StopExternalReference) int { return ent.StopID.Int() }), nil
}

func (f *Finder) StopObservationsByStopIDs(ctx context.Context, limit *int, where *model.StopObservationFilter, keys []int) ([][]*model.StopObservation, error) {
	// A request can name any feed version, so each observation passes the permission
	// check for its own.
	//
	// Not JoinImported: an import doesn't write observations, so an unimport leaves them in
	// place, and their feed version may be a container that is never imported at all.
	q := sq.StatementBuilder.Select("gtfs_stops.id as stop_id", "obs.*").
		From("ext_performance_stop_observations obs").
		Join("feed_versions ON feed_versions.id = obs.feed_version_id").
		Join("current_feeds ON current_feeds.id = feed_versions.feed_id").
		Join("gtfs_stops on gtfs_stops.stop_id = obs.to_stop_id").
		Where(In("gtfs_stops.id", keys)).
		Limit(finderCheckLimit(limit))
	if where != nil {
		q = q.Where("obs.feed_version_id = ?", where.FeedVersionID)
		q = q.Where("obs.trip_start_date = ?", where.TripStartDate)
		q = q.Where("obs.source = ?", where.Source)
		// q = q.Where("start_time >= ?", where.StartTime)
		// q = q.Where("end_time <= ?", where.EndTime)
	}
	q = pfJoinCheckFv(q, f.PermFilter(ctx))
	var ents []*model.StopObservation
	err := dbutil.Select(ctx, f.db, q, &ents)
	return arrangeGroup(keys, ents, func(ent *model.StopObservation) int { return ent.StopID }), queryErr(ctx, err)
}

// StopsByIDs returns the stops with these ids, in the order of the ids.
func (f *Finder) StopsByIDs(ctx context.Context, ids []int) ([]*model.Stop, []error) {
	// A query reads at most FINDER_MAXLIMIT stops, so a longer list of ids is
	// read in parts.
	var ents []*model.Stop
	for part := range slices.Chunk(ids, FINDER_MAXLIMIT) {
		limit := len(part)
		found, err := f.FindStops(ctx, &limit, nil, part, nil)
		if err != nil {
			return nil, queryErrs(ctx, len(ids), err)
		}
		ents = append(ents, found...)
	}
	return arrangeBy(ids, ents, func(ent *model.Stop) int { return ent.ID }), nil
}

func (f *Finder) StopsByRouteIDs(ctx context.Context, limit *int, where *model.StopFilter, keys []int) ([][]*model.Stop, error) {
	var ents []*model.Stop
	qso := stopSelect(limit, nil, nil, nil, f.PermFilter(ctx), where)
	qso = qso.Join("tl_route_stops on tl_route_stops.stop_id = gtfs_stops.id").Where(In("route_id", keys)).Column("route_id as with_route_id")
	err := dbutil.Select(ctx,
		f.db,
		qso,
		&ents,
	)
	return arrangeGroup(keys, ents, func(ent *model.Stop) int { return ent.WithRouteID.Int() }), queryErr(ctx, err)
}

// StopsByAgencyIDs returns the stops each agency's routes serve: the served
// platforms by default, or with location_type 1 the stations they belong to.
func (f *Finder) StopsByAgencyIDs(ctx context.Context, limit *int, after *model.Cursor, where *model.AgencyStopFilter, keys []int) ([][]*model.Stop, error) {
	// tl_route_stops holds only the platforms named in stop_times, so stations
	// are reached by walking up from a served platform; location_type selects
	// which end of that walk to return, and only that end is built.
	//
	// Served-by filters narrow the served platforms, so they select the
	// matching stations as well. The remaining options describe the returned
	// stop and are applied by stopSelect.
	locationType := 0
	if where != nil && where.LocationType != nil {
		locationType = *where.LocationType
	}
	agencyStops := agencyRouteStopSelect(where)
	if locationType == 1 {
		// A served boarding area's parent is a platform that no route stops at,
		// so the parent is taken only from a platform.
		agencyStops = agencyStops.
			Join("gtfs_stops served on served.id = tlrs.stop_id").
			Where("served.location_type = 0").
			Where("served.parent_station = gtfs_stops.id")
	} else {
		agencyStops = agencyStops.Where("tlrs.stop_id = gtfs_stops.id")
	}
	stopWhere := &model.StopFilter{LocationType: &locationType}
	if where != nil {
		stopWhere.StopID = where.StopID
		stopWhere.StopCode = where.StopCode
		stopWhere.Search = where.Search
		stopWhere.Location = where.Location
	}
	qso := stopSelect(limit, after, nil, nil, f.PermFilter(ctx), stopWhere).
		Where(sq.Expr("EXISTS (?)", agencyStops)).
		// Always true, but gives the lateral scan the (feed_version_id, id)
		// access path that the EXISTS membership test alone cannot.
		Where("gtfs_stops.feed_version_id = out.feed_version_id")
	q := sq.StatementBuilder.
		Select("t.*", "out.id as with_agency_id").
		From("gtfs_agencies out").
		JoinClause(qso.Prefix("JOIN LATERAL (").Suffix(") t on true")).
		Where(In("out.id", keys))
	var ents []*model.Stop
	err := dbutil.Select(ctx, f.db, q, &ents)
	return arrangeGroup(keys, ents, func(ent *model.Stop) int { return ent.WithAgencyID.Int() }), queryErr(ctx, err)
}

// agencyRouteStopSelect selects from the tl_route_stops rows of the agency
// `out.id`, narrowed by the served-by filter options, for use as an EXISTS
// membership test.
func agencyRouteStopSelect(where *model.AgencyStopFilter) sq.SelectBuilder {
	q := sq.StatementBuilder.
		Select("1").
		From("tl_route_stops tlrs").
		Where("tlrs.agency_id = out.id")
	if where == nil {
		return q
	}
	// Both narrowings read the agency's own routes.
	if len(where.ServedByRouteTypes) > 0 || len(where.ServedByRouteOnestopIds) > 0 {
		q = q.Join("gtfs_routes tlrs_routes on tlrs_routes.id = tlrs.route_id")
	}
	if len(where.ServedByRouteTypes) > 0 {
		q = q.Where(In("tlrs_routes.route_type", where.ServedByRouteTypes))
	}
	if len(where.ServedByRouteOnestopIds) > 0 {
		// feed_version_route_onestop_ids is keyed by the route's GTFS id, which
		// only the gtfs_routes row carries.
		q = q.
			Join("feed_version_route_onestop_ids tlrs_osid on tlrs_osid.entity_id = tlrs_routes.route_id and tlrs_osid.feed_version_id = tlrs.feed_version_id").
			Where(In("tlrs_osid.onestop_id", where.ServedByRouteOnestopIds))
	}
	return q
}

func (f *Finder) StopsByParentStopIDs(ctx context.Context, limit *int, where *model.StopFilter, keys []int) ([][]*model.Stop, error) {
	var ents []*model.Stop
	err := dbutil.Select(ctx,
		f.db,
		lateralWrap(
			// Always in the parent's feed version; see lateralWrap.
			stopSelect(limit, nil, nil, nil, f.PermFilter(ctx), where).
				Where("gtfs_stops.feed_version_id = out.feed_version_id"),
			"gtfs_stops",
			"id",
			"gtfs_stops",
			"parent_station",
			keys,
		),
		&ents,
	)
	return arrangeGroup(keys, ents, func(ent *model.Stop) int { return ent.ParentStation.Int() }), queryErr(ctx, err)
}

func (f *Finder) TargetStopsByStopIDs(ctx context.Context, ids []int) ([]*model.Stop, []error) {
	if len(ids) == 0 {
		return nil, nil
	}
	// TODO: this is moderately cursed
	type qlookup struct {
		SourceID int
		*model.Stop
	}
	var qents []*qlookup
	q := sq.
		Select("t.*", "tlse.stop_id as source_id").
		FromSelect(stopSelect(nil, nil, nil, &UseActive{active: true}, f.PermFilter(ctx), nil), "t").
		Join("tl_stop_external_references tlse on tlse.target_feed_onestop_id = t.feed_onestop_id and tlse.target_stop_id = t.stop_id").
		Where(In("tlse.stop_id", ids))
	if err := dbutil.Select(ctx,
		f.db,
		q,
		&qents,
	); err != nil {
		return nil, queryErrs(ctx, len(ids), err)
	}
	group := map[int]*model.Stop{}
	for _, ent := range qents {
		group[ent.SourceID] = ent.Stop
	}
	var ents []*model.Stop
	for _, id := range ids {
		ents = append(ents, group[id])
	}
	return ents, nil
}

// StopsByFeedVersionStopIDs looks up stops by GTFS stop_id within a feed version.
func (f *Finder) StopsByFeedVersionStopIDs(ctx context.Context, keys []model.FVEntityID) ([]*model.Stop, []error) {
	var ents []*model.Stop
	for fvid, stopIds := range groupFVEntityIDs(keys) {
		q := stopSelect(nil, nil, nil, nil, f.PermFilter(ctx), nil).
			Where(sq.Eq{"gtfs_stops.feed_version_id": fvid}).
			Where(In("gtfs_stops.stop_id", stopIds))
		var group []*model.Stop
		if err := dbutil.Select(ctx, f.db, q, &group); err != nil {
			return nil, queryErrs(ctx, len(keys), err)
		}
		ents = append(ents, group...)
	}
	return arrangeBy(keys, ents, func(ent *model.Stop) model.FVEntityID {
		return model.FVEntityID{FeedVersionID: ent.FeedVersionID, EntityID: ent.StopID.Val}
	}), nil
}

func (f *Finder) StopsByFeedVersionIDs(ctx context.Context, limit *int, where *model.StopFilter, keys []int) ([][]*model.Stop, error) {
	var ents []*model.Stop
	err := dbutil.Select(ctx,
		f.db,
		lateralWrap(
			stopSelect(limit, nil, nil, nil, f.PermFilter(ctx), where),
			"feed_versions",
			"id",
			"gtfs_stops",
			"feed_version_id",
			keys,
		),
		&ents,
	)
	return arrangeGroup(keys, ents, func(ent *model.Stop) int { return ent.FeedVersionID }), queryErr(ctx, err)
}

func (f *Finder) StopsByLevelIDs(ctx context.Context, limit *int, where *model.StopFilter, keys []int) ([][]*model.Stop, error) {
	var ents []*model.Stop
	err := dbutil.Select(ctx,
		f.db,
		lateralWrap(
			// Always in the level's feed version; see lateralWrap.
			stopSelect(limit, nil, nil, nil, f.PermFilter(ctx), where).
				Where("gtfs_stops.feed_version_id = out.feed_version_id"),
			"gtfs_levels",
			"id",
			"gtfs_stops",
			"level_id",
			keys,
		),
		&ents,
	)
	return arrangeGroup(keys, ents, func(ent *model.Stop) int { return ent.LevelID.Int() }), queryErr(ctx, err)
}

func (f *Finder) StopsByLocationGroupIDs(ctx context.Context, limit *int, keys []int) ([][]*model.Stop, error) {
	var ents []*model.Stop
	q := stopSelect(limit, nil, nil, nil, f.PermFilter(ctx), nil).
		Join("gtfs_location_group_stops ON gtfs_location_group_stops.stop_id = gtfs_stops.id").
		Column("gtfs_location_group_stops.location_group_id AS with_location_group_id")
	err := dbutil.Select(ctx, f.db, lateralWrap(q, "gtfs_location_groups", "id", "gtfs_location_group_stops", "location_group_id", keys), &ents)
	return arrangeGroup(keys, ents, func(ent *model.Stop) int { return ent.WithLocationGroupID.Int() }), queryErr(ctx, err)
}

// StopPlacesByStopID finds each stop's admin area in the embedded Natural Earth
// data.
func (f *Finder) StopPlacesByStopID(ctx context.Context, params []model.StopPlaceParam) ([]*model.StopPlace, []error) {
	places, err := ne.Places()
	if err != nil {
		return nil, queryErrs(ctx, len(params), err)
	}

	// Read the geometry of each stop passed without a point.
	var geomLookup []int
	for _, param := range params {
		if param.Point.Lon == 0 && param.Point.Lat == 0 {
			geomLookup = append(geomLookup, param.ID)
		}
	}
	if len(geomLookup) > 0 {
		var ents []struct {
			ID       int
			Geometry tt.Point
		}
		q := sq.Select("gtfs_stops.id", "gtfs_stops.geometry").From("gtfs_stops").Where(sq.Eq{"id": geomLookup})
		if err := dbutil.Select(ctx, f.db, q, &ents); err != nil {
			return nil, queryErrs(ctx, len(params), err)
		}
		lk := map[int]tlxy.Point{}
		for _, ent := range ents {
			lk[ent.ID] = tlxy.Point{Lon: ent.Geometry.X(), Lat: ent.Geometry.Y()}
		}
		for i := 0; i < len(params); i++ {
			if pt, ok := lk[params[i].ID]; ok {
				params[i].Point = pt
			}
		}
	}

	// Answer by position, not by id: a validation's stops all have id 0.
	ret := make([]*model.StopPlace, len(params))
	for i, param := range params {
		if area, ok := places.NearestAdmin(param.Point); ok {
			ret[i] = &model.StopPlace{
				Adm0Name: &area.Admin,
				Adm1Name: &area.Name,
				Adm0Iso:  &area.IsoA2,
				Adm1Iso:  &area.Iso31662,
			}
		}
	}
	return ret, nil
}

func stopSelect(limit *int, after *model.Cursor, ids []int, useActive *UseActive, permFilter *model.PermFilter, where *model.StopFilter) sq.SelectBuilder {
	q := sq.StatementBuilder.Select(
		"gtfs_stops.id",
		"gtfs_stops.feed_version_id",
		"gtfs_stops.stop_id",
		"gtfs_stops.stop_code",
		"gtfs_stops.stop_desc",
		"gtfs_stops.stop_name",
		"gtfs_stops.stop_timezone",
		"gtfs_stops.stop_url",
		"gtfs_stops.location_type",
		"gtfs_stops.wheelchair_boarding",
		"gtfs_stops.zone_id",
		"gtfs_stops.platform_code",
		"gtfs_stops.tts_stop_name",
		"gtfs_stops.stop_access",
		"gtfs_stops.geometry",
		"gtfs_stops.level_id",
		"gtfs_stops.parent_station",
		"gtfs_stops.area_id",
		"gtfs_stops.created_at",
		"gtfs_stops.updated_at",
		"current_feeds.id AS feed_id",
		"current_feeds.onestop_id AS feed_onestop_id",
		"feed_versions.sha1 AS feed_version_sha1",
		useActive.UseTable(
			"coalesce(feed_version_stop_onestop_ids.onestop_id, '') as onestop_id",
			"gtfs_stops.onestop_id as onestop_id",
		),
	).
		From(useActive.UseTable("gtfs_stops", "tl_materialized_active_stops as gtfs_stops")).
		Join("feed_versions ON feed_versions.id = gtfs_stops.feed_version_id").
		Join("current_feeds ON current_feeds.id = feed_versions.feed_id").
		Limit(finderCheckLimit(limit))
	distinct := false

	// Handle previous OnestopIds
	if where != nil {
		// Allow either a single onestop id or multiple
		if where.OnestopID != nil {
			where.OnestopIds = append(where.OnestopIds, *where.OnestopID)
		}
		if len(where.OnestopIds) > 0 && where.AllowPreviousOnestopIds != nil && *where.AllowPreviousOnestopIds {
			// Lookups of active stops resolve these IDs first, in FindStops.
			// Use CTE for stop lookup optimization
			sub := sq.StatementBuilder.
				Select(
					"feed_version_stop_onestop_ids.onestop_id",
					"feed_version_stop_onestop_ids.entity_id",
					"feed_versions.feed_id",
				).
				Distinct().Options("on (feed_version_stop_onestop_ids.onestop_id, feed_version_stop_onestop_ids.entity_id, feed_versions.feed_id)").
				From("feed_version_stop_onestop_ids").
				Join("feed_versions on feed_versions.id = feed_version_stop_onestop_ids.feed_version_id").
				Where(In("feed_version_stop_onestop_ids.onestop_id", where.OnestopIds)).
				OrderBy("feed_version_stop_onestop_ids.onestop_id, feed_version_stop_onestop_ids.entity_id, feed_versions.feed_id, feed_versions.id DESC")
			stopLookupCte := sq.CTE{
				Materialized: true,
				Alias:        "feed_version_stop_onestop_ids",
				Expression:   sub,
			}
			q = q.
				WithCTE(stopLookupCte).
				Join("feed_version_stop_onestop_ids on feed_version_stop_onestop_ids.entity_id = gtfs_stops.stop_id and feed_version_stop_onestop_ids.feed_id = feed_versions.feed_id")
		} else if useActive.Materialized() {
			// The materialized table carries each active stop's onestop_id under its own
			// index. Matching through the history table instead reads a row for every
			// feed version the stop was ever in.
			if len(where.OnestopIds) > 0 {
				q = q.Where(In("gtfs_stops.onestop_id", where.OnestopIds))
			}
		} else {
			q = q.JoinClause(`LEFT JOIN feed_version_stop_onestop_ids ON feed_version_stop_onestop_ids.entity_id = gtfs_stops.stop_id and feed_version_stop_onestop_ids.feed_version_id = gtfs_stops.feed_version_id`)
			if len(where.OnestopIds) > 0 {
				q = q.Where(In("feed_version_stop_onestop_ids.onestop_id", where.OnestopIds))
			}
		}
	} else if !useActive.Materialized() {
		// For the onestop_id column, which the materialized table carries itself.
		q = q.JoinClause(`LEFT JOIN feed_version_stop_onestop_ids ON feed_version_stop_onestop_ids.entity_id = gtfs_stops.stop_id and feed_version_stop_onestop_ids.feed_version_id = gtfs_stops.feed_version_id`)
	}

	// Handle geom search
	if where != nil {
		loc := where.Location
		if loc == nil {
			loc = &model.StopLocationFilter{
				Bbox:    where.Bbox,
				Near:    where.Near,
				Polygon: where.Within,
			}
		}
		if len(loc.Features) > 0 {
			// Set bounding box from features
			var fc []*geojson.Feature
			fcBbox := geom.Bounds{}
			for _, f := range loc.Features {
				fc = append(fc, &geojson.Feature{
					ID:       nilOr(f.ID, ""),
					Geometry: f.Geometry.Val,
				})
				fcBbox.Extend(f.Geometry.Val)
			}
			fcBbox2 := &model.BoundingBox{
				MinLon: fcBbox.Min(0),
				MinLat: fcBbox.Min(1),
				MaxLon: fcBbox.Max(0),
				MaxLat: fcBbox.Max(1),
			}

			// Search based on GeoJSON features, and include the matching features in response
			fjArray, err := json.Marshal(fc)
			if err != nil {
				log.Error().Msgf("failed to encode features as json: %s", err)
			}
			featureData := sq.StatementBuilder.
				Select(
					"feature->>'id' as feature_id",
					"ST_GeomFromGeoJSON(feature->'geometry') geometry",
				).
				FromSelect(sq.StatementBuilder.Select().Column(sq.Expr("json_array_elements(?::json) feature", string(fjArray))), "t")

			// Must be json_agg to work with tt.Strings
			featureQuery := sq.StatementBuilder.
				Select(
					"gtfs_stops.id",
					"json_agg(features.feature_id) feature_ids",
				).
				From("gtfs_stops").
				JoinClause(featureData.Prefix("JOIN (").Suffix(") features ON ST_Intersects(gtfs_stops.geometry, features.geometry)")).
				GroupBy("gtfs_stops.id")
			q = q.
				Column("features.feature_ids as within_features").
				JoinClause(featureQuery.Prefix("JOIN (").Suffix(") features on features.id = gtfs_stops.id")).
				Where("ST_Intersects(gtfs_stops.geometry, ST_MakeEnvelope(?,?,?,?,4326))", fcBbox2.MinLon, fcBbox2.MinLat, fcBbox2.MaxLon, fcBbox2.MaxLat)
		}
		if len(loc.GeographyIds) > 0 {
			featureData := sq.StatementBuilder.
				Select(
					"tlcg.id::text as feature_id",
					"tlcg.geometry",
				).
				From("tl_census_geographies tlcg").
				Where(sq.Eq{"tlcg.id": loc.GeographyIds})
			featureQuery := sq.StatementBuilder.
				Select(
					"gtfs_stops.id",
					"json_agg(features.feature_id) feature_ids",
				).
				From("gtfs_stops").
				JoinClause(featureData.Prefix("JOIN (").Suffix(") features ON ST_Intersects(gtfs_stops.geometry, features.geometry)")).
				GroupBy("gtfs_stops.id")
			q = q.
				Column("features.feature_ids as within_features").
				JoinClause(featureQuery.Prefix("JOIN (").Suffix(") features on features.id = gtfs_stops.id"))
		}
		if loc.Bbox != nil {
			q = q.Where("ST_Intersects(gtfs_stops.geometry, ST_MakeEnvelope(?,?,?,?,4326))", loc.Bbox.MinLon, loc.Bbox.MinLat, loc.Bbox.MaxLon, loc.Bbox.MaxLat)
		}
		if loc.Polygon != nil && loc.Polygon.Valid {
			q = q.Where("ST_Intersects(gtfs_stops.geometry, ?)", loc.Polygon)
		}
		if loc.Near != nil {
			radius := checkFloat(&loc.Near.Radius, 0, 1_000_000)
			q = q.Where("ST_DWithin(gtfs_stops.geometry, ST_MakePoint(?,?), ?)", loc.Near.Lon, loc.Near.Lat, radius)
		}
		if loc.Focus != nil {
			q = q.OrderByClause(sq.Expr("gtfs_stops.geometry <-> ST_MakePoint(?,?)", loc.Focus.Lon, loc.Focus.Lat))
		}
	}

	// Handle other clauses
	if where != nil {
		if where.StopCode != nil {
			q = q.Where(sq.Eq{"gtfs_stops.stop_code": where.StopCode})
		}
		if where.LocationType != nil {
			q = q.Where(sq.Eq{"gtfs_stops.location_type": where.LocationType})
		}
		if where.FeedOnestopID != nil {
			q = q.Where(sq.Eq{"current_feeds.onestop_id": *where.FeedOnestopID})
		}
		if where.FeedVersionSha1 != nil {
			q = q.Where("feed_versions.id = (select id from feed_versions where sha1 = ? limit 1)", *where.FeedVersionSha1)
		}
		if where.StopID != nil {
			q = q.Where(sq.Eq{"gtfs_stops.stop_id": *where.StopID})
		}
		if where.Serviced != nil {
			q = q.JoinClause(`left join lateral (select tlrs_serviced.stop_id from tl_route_stops tlrs_serviced where tlrs_serviced.stop_id = gtfs_stops.id limit 1) scount on true`)
			if *where.Serviced {
				q = q.Where(sq.NotEq{"scount.stop_id": nil})
			} else {
				q = q.Where(sq.Eq{"scount.stop_id": nil})
			}
		}

		// Served by agency ID
		if len(where.AgencyIds) > 0 {
			distinct = true
			q = q.Join("tl_route_stops tlrs_agencies on tlrs_agencies.stop_id = gtfs_stops.id").Where(In("tlrs_agencies.agency_id", where.AgencyIds))
		}

		// Served by route type
		if where.ServedByRouteType != nil {
			where.ServedByRouteTypes = append(where.ServedByRouteTypes, *where.ServedByRouteType)
		}
		if len(where.ServedByRouteTypes) > 0 {
			q = q.JoinClause(
				`join lateral (select tlrs_rt.stop_id from tl_route_stops tlrs_rt join gtfs_routes on gtfs_routes.id = tlrs_rt.route_id where tlrs_rt.stop_id = gtfs_stops.id and gtfs_routes.route_type = ANY(?) limit 1) rt on true`,
				where.ServedByRouteTypes,
			)
		}

		// Accepts both route and operator Onestop IDs
		if len(where.ServedByOnestopIds) > 0 {
			distinct = true
			agencies := []string{}
			routes := []string{}
			for _, osid := range where.ServedByOnestopIds {
				if len(osid) == 0 {
				} else if osid[0] == 'o' {
					agencies = append(agencies, osid)
				} else if osid[0] == 'r' {
					routes = append(routes, osid)
				}
			}
			q = q.
				Join("tl_route_stops tlrs_routes on tlrs_routes.stop_id = gtfs_stops.id").
				Join("gtfs_routes on gtfs_routes.id = tlrs_routes.route_id")
			if len(routes) > 0 {
				q = q.Join("feed_version_route_onestop_ids on gtfs_routes.route_id = feed_version_route_onestop_ids.entity_id and gtfs_stops.feed_version_id = feed_version_route_onestop_ids.feed_version_id")
			}
			if len(agencies) > 0 {
				q = q.
					Join("gtfs_agencies on gtfs_agencies.id = tlrs_routes.agency_id").
					Join("current_operators_in_feed coif ON coif.resolved_gtfs_agency_id = gtfs_agencies.agency_id AND coif.feed_id = current_feeds.id")
			}
			if len(routes) > 0 && len(agencies) > 0 {
				q = q.Where(sq.Or{
					In("feed_version_route_onestop_ids.onestop_id", routes),
					In("coif.resolved_onestop_id", agencies),
				})
			} else if len(routes) > 0 {
				q = q.Where(In("feed_version_route_onestop_ids.onestop_id", routes))
			} else if len(agencies) > 0 {
				q = q.Where(In("coif.resolved_onestop_id", agencies))
			}
		}

		// Handle license filtering
		q = licenseFilter(where.License, q)

		// Text search
		if where.Search != nil && len(*where.Search) > 1 {
			rank, wc := tsTableQuery("gtfs_stops", *where.Search)
			q = q.Column(rank).Where(wc)
		}
	}

	if distinct {
		q = q.Distinct().Options("on (gtfs_stops.feed_version_id,gtfs_stops.id)")
	}
	if useActive.Active() {
		q = q.Join("feed_states on feed_states.materialized_feed_version_id = gtfs_stops.feed_version_id")
	}
	if len(ids) > 0 {
		q = q.Where(In("gtfs_stops.id", ids))
	}

	// Default ordering
	q = q.OrderBy("gtfs_stops.feed_version_id,gtfs_stops.id")

	// Handle cursor. A request can name any row, so the cursor's row goes through gatedRows.
	if after != nil && after.Valid && after.ID > 0 {
		cursorRow := gatedRows("gtfs_stops", permFilter).Where(sq.Eq{"gtfs_stops.id": after.ID})
		if where != nil && where.Location != nil && where.Location.Focus != nil {
			// The cursor compares the page's sort key: distance from the focus point, then
			// feed version and id, which keep stops at the same distance in order.
			//
			// Distance is measured with <-> as in the ORDER BY. ST_Distance measures on the
			// spheroid, <-> on a sphere, and the two can order nearby stops differently.
			focus := where.Location.Focus
			q = q.Where(sq.Expr(
				"(gtfs_stops.geometry <-> ST_MakePoint(?,?), gtfs_stops.feed_version_id, gtfs_stops.id) > (?)",
				focus.Lon,
				focus.Lat,
				cursorRow.
					Column("gtfs_stops.geometry <-> ST_MakePoint(?,?)", focus.Lon, focus.Lat).
					Columns("gtfs_stops.feed_version_id", "gtfs_stops.id")))
		} else if after.FeedVersionID == 0 {
			q = q.
				Where(sq.Expr("gtfs_stops.feed_version_id >= (?)", cursorRow.Columns("gtfs_stops.feed_version_id"))).
				Where(sq.Expr("(gtfs_stops.feed_version_id, gtfs_stops.id) > (?)", cursorRow.Columns("gtfs_stops.feed_version_id", "gtfs_stops.id")))
		} else {
			q = q.
				Where(sq.Expr("gtfs_stops.feed_version_id >= ?", after.FeedVersionID)).
				Where(sq.Expr("(gtfs_stops.feed_version_id, gtfs_stops.id) > (?,?)", after.FeedVersionID, after.ID))
		}
	}

	// Handle permissions
	q = JoinImported(q)
	q = pfJoinCheckFv(q, permFilter)
	return q
}
