package gql

import (
	"context"
	"slices"

	"github.com/interline-io/transitland-lib/server/model"
	"github.com/interline-io/transitland-lib/tt"
)

// query root

type queryResolver struct{ *Resolver }

func (r *queryResolver) Me(ctx context.Context) (*model.Me, error) {
	cfg := model.ForContext(ctx)
	me := model.Me{}
	me.ExternalData = tt.NewMap(map[string]any{})
	cm, err := cfg.Checker.Me(ctx)
	if err != nil {
		return nil, err
	}
	me.ID = cm.ID
	me.Email = &cm.Email
	me.Name = &cm.Name
	me.Roles = cm.Roles
	for k, v := range cm.ExternalData {
		me.ExternalData.Val[k] = v
	}
	return &me, nil
}

func (r *queryResolver) Agencies(ctx context.Context, limit *int, after *int, ids []int, where *model.AgencyFilter) ([]*model.Agency, error) {
	cfg := model.ForContext(ctx)
	if where != nil {
		if err := checkGeo(cfg.MaxRadius, where.Near, where.Bbox); err != nil {
			return nil, err
		}
	}
	lim, err := resolverCheckLimitIDs(limit, ids, RESOLVER_MAXLIMIT)
	if err != nil {
		return nil, err
	}
	return cfg.Finder.FindAgencies(ctx, lim, checkCursor(after), ids, where)
}

func (r *queryResolver) Routes(ctx context.Context, limit *int, after *int, ids []int, where *model.RouteFilter) ([]*model.Route, error) {
	cfg := model.ForContext(ctx)
	if where != nil {
		if err := checkGeo(cfg.MaxRadius, where.Near, where.Bbox); err != nil {
			return nil, err
		}
	}
	lim, err := resolverCheckLimitIDs(limit, ids, RESOLVER_MAXLIMIT)
	if err != nil {
		return nil, err
	}
	return cfg.Finder.FindRoutes(ctx, lim, checkCursor(after), ids, where)
}

func (r *queryResolver) Stops(ctx context.Context, limit *int, after *int, ids []int, where *model.StopFilter) ([]*model.Stop, error) {
	cfg := model.ForContext(ctx)
	if where != nil {
		if err := checkGeo(cfg.MaxRadius, where.Near, where.Bbox); err != nil {
			return nil, err
		}
	}
	lim, err := resolverCheckLimitIDs(limit, ids, RESOLVER_MAXLIMIT)
	if err != nil {
		return nil, err
	}
	return cfg.Finder.FindStops(ctx, lim, checkCursor(after), ids, where)
}

func (r *queryResolver) Trips(ctx context.Context, limit *int, after *int, ids []int, where *model.TripFilter) ([]*model.Trip, error) {
	cfg := model.ForContext(ctx)
	lim, err := resolverCheckLimitIDs(limit, ids, RESOLVER_MAXLIMIT)
	if err != nil {
		return nil, err
	}
	return cfg.Finder.FindTrips(ctx, lim, checkCursor(after), ids, where)
}

func (r *queryResolver) FeedVersions(ctx context.Context, limit *int, after *int, ids []int, where *model.FeedVersionFilter) ([]*model.FeedVersion, error) {
	cfg := model.ForContext(ctx)
	named := ids
	if where != nil {
		if err := checkGeo(cfg.MaxRadius, where.Near, where.Bbox); err != nil {
			return nil, err
		}
		// ids and where.ids both name feed versions, so count each one once.
		named = slices.Concat(ids, where.Ids)
		slices.Sort(named)
		named = slices.Compact(named)
	}
	lim, err := resolverCheckLimitIDs(limit, named, RESOLVER_MAXLIMIT)
	if err != nil {
		return nil, err
	}
	return cfg.Finder.FindFeedVersions(ctx, lim, checkCursor(after), ids, where)
}

func (r *queryResolver) Feeds(ctx context.Context, limit *int, after *int, ids []int, where *model.FeedFilter) ([]*model.Feed, error) {
	cfg := model.ForContext(ctx)
	if where != nil {
		if err := checkGeo(cfg.MaxRadius, where.Near, where.Bbox); err != nil {
			return nil, err
		}
	}
	lim, err := resolverCheckLimitIDs(limit, ids, RESOLVER_FEED_MAXLIMIT)
	if err != nil {
		return nil, err
	}
	return cfg.Finder.FindFeeds(ctx, lim, checkCursor(after), ids, where)
}

func (r *queryResolver) Operators(ctx context.Context, limit *int, after *int, ids []int, where *model.OperatorFilter) ([]*model.Operator, error) {
	cfg := model.ForContext(ctx)
	if where != nil {
		if err := checkGeo(cfg.MaxRadius, where.Near, where.Bbox); err != nil {
			return nil, err
		}
	}
	lim, err := resolverCheckLimitIDs(limit, ids, RESOLVER_MAXLIMIT)
	if err != nil {
		return nil, err
	}
	return cfg.Finder.FindOperators(ctx, lim, checkCursor(after), ids, where)
}

func (r *queryResolver) Places(ctx context.Context, limit *int, after *int, level *model.PlaceAggregationLevel, where *model.PlaceFilter) ([]*model.Place, error) {
	cfg := model.ForContext(ctx)
	geom := model.PlaceGeometrySelect{Bbox: containsField(ctx, "bbox")}
	return cfg.Finder.FindPlaces(ctx, resolverCheckLimit(limit), checkCursor(after), nil, level, where, geom)
}

func (r *queryResolver) CensusDatasets(ctx context.Context, limit *int, after *int, ids []int, where *model.CensusDatasetFilter) ([]*model.CensusDataset, error) {
	cfg := model.ForContext(ctx)
	lim, err := resolverCheckLimitIDs(limit, ids, RESOLVER_MAXLIMIT)
	if err != nil {
		return nil, err
	}
	return cfg.Finder.FindCensusDatasets(ctx, lim, checkCursor(after), ids, where)
}
