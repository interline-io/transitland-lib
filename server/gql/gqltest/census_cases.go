package gqltest

import (
	"context"
	"maps"
	"math"
	"slices"
	"strconv"
	"testing"

	"github.com/interline-io/transitland-lib/server/gql/internal/gqlcase"
	"github.com/interline-io/transitland-lib/server/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/twpayne/go-geom/encoding/geojson"
)

func censusResolverTestcases(t testing.TB, cfg model.Config) []testcase {
	// Define checks and get IDs for tests
	countyArea := 2126920949.9718297 // Area of Alameda County in m^2
	tracts := findCensusGeographies(t, cfg, "tract")
	counties := findCensusGeographies(t, cfg, "county")
	geographyId := censusGeography(t, tracts, "1400000US06001403000").ID
	tigerDatasetId := findCensusDataset(t, cfg, "tiger2024").ID
	bartFtvlStopId := findActiveStopID(t, cfg, "BA", "FTVL")
	bartMcarStopId := findActiveStopID(t, cfg, "BA", "MCAR")
	alamedaCountyId := censusGeography(t, counties, "0500000US06001").ID
	kingCountyId := censusGeography(t, counties, "0500000US53033").ID
	ftvlTractId := censusGeography(t, tracts, "1400000US06001406100").ID // Contains the FTVL stop

	// Search areas with more vertices than the finder intersects whole, so
	// they are subdivided: a 600-vertex circle inside Alameda County, and the
	// 2,961-vertex outline of tract 450701.
	var circleRing [][]float64
	for i := 0; i <= 600; i++ {
		a := 2 * math.Pi * float64(i%600) / 600
		circleRing = append(circleRing, []float64{-122.25 + 0.03*math.Cos(a), 37.80 + 0.03*math.Sin(a)})
	}
	circle := hw{"type": "Polygon", "coordinates": [][][]float64{circleRing}}
	circleArea := 27638158.48917035 // Derived by direct SQL, without subdivision
	tractOutline := firstPolygon(t, censusGeography(t, tracts, "1400000US06001450701"))

	// Tract 4030's outline with one corner moved about 90 m west, into two of
	// its neighbors.
	movedOutline := firstPolygon(t, censusGeography(t, tracts, "1400000US06001403000"))
	movedRing := movedOutline["coordinates"].([]any)[0].([]any)
	for _, i := range []int{0, len(movedRing) - 1} {
		corner := movedRing[i].([]any)
		movedRing[i] = []any{corner[0].(float64) - 0.001, corner[1]}
	}

	// The stop buffer point cases share one query, and place points at stops.
	pointsQuery := `query($stop_buffer:StopBuffer) { census_datasets(where:{name:"tiger2024"}) { geographies(where:{layer:"tract", location:{stop_buffer:$stop_buffer}}) { geoid match_id match_label } } }`
	pointAt := func(stopID string, keys hw) hw {
		stop := findActiveStop(t, cfg, "BA", stopID)
		point := hw{"lon": stop.Geometry.X(), "lat": stop.Geometry.Y()}
		for k, v := range keys {
			point[k] = v
		}
		return point
	}
	// The tracts within 300 m of the 12TH, 19TH and MCAR stops. 19TH's are
	// among 12TH's, and MCAR's are apart from both.
	tracts12th := []string{"1400000US06001402801", "1400000US06001402802", "1400000US06001402900", "1400000US06001403000", "1400000US06001403100"}
	tracts19th := []string{"1400000US06001402801", "1400000US06001402900"}
	tractsMcar := []string{"1400000US06001401000", "1400000US06001401100"}
	// A bbox over Oakland, with tracts wholly inside the 1,600 m buffers of
	// 12TH and MCAR and tracts outside both.
	oaklandBbox := hw{"min_lon": -122.30, "min_lat": 37.79, "max_lon": -122.25, "max_lat": 37.84}

	// The stop buffer exclude error cases share one query and bbox.
	excludeQuery := `query($bbox:BoundingBox, $stop_buffer:StopBuffer) { census_datasets(where:{name:"tiger2024"}) { geographies(where:{layer:"tract", location:{bbox:$bbox, stop_buffer:$stop_buffer}}) { geoid } } }`
	excludeBbox := hw{"min_lon": -123.0, "min_lat": 37.0, "max_lon": -122.0, "max_lat": 38.0}

	// Define test cases
	vars := hw{}
	testcases := []testcase{
		// Datasets
		{
			Name:   "dataset basic fields",
			Query:  `query { census_datasets {name} }`,
			Vars:   vars,
			Expect: `{"census_datasets":[{"name":"acsdt5y2022"},{"name":"tiger2024"}]}`,
		},
		{
			Name:   "dataset filter by name",
			Query:  `query { census_datasets(where:{name:"acsdt5y2022"}) {name} }`,
			Vars:   vars,
			Expect: `{"census_datasets":[{"name":"acsdt5y2022"}]}`,
		},
		{
			Name:   "dataset filter by search",
			Query:  `query { census_datasets(where:{search:"tiger"}) {name } }`,
			Vars:   vars,
			Expect: `{"census_datasets":[{"name":"tiger2024"}]}`,
		},
		{
			Name:   "dataset filter by ids",
			Query:  `query($ids: [Int!]) { census_datasets(ids: $ids) {name} }`,
			Vars:   hw{"ids": []int{tigerDatasetId}},
			Expect: `{"census_datasets":[{"name":"tiger2024"}]}`,
		},
		// Dataset layers
		{
			Name:   "dataset layers",
			Query:  `query { census_datasets(where:{name:"tiger2024"}) {name layers { name description }} }`,
			Vars:   vars,
			Expect: `{"census_datasets":[{"layers":[{"description":"Layer: uac20","name":"uac20"},{"description":"Layer: cbsa","name":"cbsa"},{"description":"Layer: csa","name":"csa"},{"description":"Layer: state","name":"state"},{"description":"Layer: county","name":"county"},{"description":"Layer: place","name":"place"},{"description":"Layer: tract","name":"tract"}],"name":"tiger2024"}]}`,
		},
		{
			Name:   "dataset layer geographies",
			Query:  `query { census_datasets(where:{name:"tiger2024"}) {name layers { name geographies(where:{search:"ala"}) { name } }} }`,
			Vars:   vars,
			Expect: `{"census_datasets":[{"layers":[{"geographies":null,"name":"uac20"},{"geographies":null,"name":"cbsa"},{"geographies":null,"name":"csa"},{"geographies":null,"name":"state"},{"geographies":[{"name":"Alameda"}],"name":"county"},{"geographies":[{"name":"Acalanes Ridge"}],"name":"place"},{"geographies":null,"name":"tract"}],"name":"tiger2024"}]}`,
		},
		// Dataset Geographies
		{
			Name:              "dataset geographies",
			Query:             `query { census_datasets(where:{name:"tiger2024"}) {name geographies(limit:5) { geoid }} }`,
			Vars:              vars,
			Selector:          "census_datasets.0.geographies.#.geoid",
			SelectExpectCount: 5,
		},
		{
			Name:         "dataset geographies with layer",
			Query:        `query { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer:"county"}) { name geoid }} }`,
			Vars:         vars,
			Selector:     "census_datasets.0.geographies.#.name",
			SelectExpect: []string{"King", "Alameda"},
		},
		{
			Name:   "dataset geographies with layer and adm names",
			Query:  `query { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer:"county"}) { name geoid adm0_name adm1_name adm0_iso adm1_iso }} }`,
			Vars:   vars,
			Expect: `{"census_datasets":[{"name":"tiger2024","geographies":[{"adm0_iso":"US","adm0_name":"United States","adm1_iso":"US-WA","adm1_name":"Washington","geoid":"0500000US53033","name":"King"},{"adm0_iso":"US","adm0_name":"United States","adm1_iso":"US-CA","adm1_name":"California","geoid":"0500000US06001","name":"Alameda"}]}]}`,
		},
		{
			Name:         "dataset geographies are multipolygon",
			Query:        `query { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{search:"king"}) { name geoid geometry }} }`,
			Vars:         vars,
			Selector:     "census_datasets.0.geographies.#.geometry.type",
			SelectExpect: []string{"MultiPolygon"},
		},
		{
			Name:         "dataset geographies with search",
			Query:        `query { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{search:"king"}) { name geoid }} }`,
			Vars:         vars,
			Selector:     "census_datasets.0.geographies.#.geoid",
			SelectExpect: []string{"0500000US53033"},
		},
		{
			Name:         "dataset geographies with search and layer",
			Query:        `query { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", search:"288.02"}) { name geoid }} }`,
			Vars:         vars,
			Selector:     "census_datasets.0.geographies.#.geoid",
			SelectExpect: []string{"1400000US53033028802"},
		},
		{
			Name:         "dataset geographies near point 1",
			Query:        `query { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{near: {lon:-122.270, lat:37.805, radius:1000}}}) { name geoid }} }`,
			Vars:         vars,
			Selector:     "census_datasets.0.geographies.#.geoid",
			SelectExpect: []string{"1400000US06001403501", "1400000US06001403402", "1400000US06001403302", "1400000US06001402802", "1400000US06001403301", "1400000US06001403401", "1400000US06001402801", "1400000US06001401400", "1400000US06001403000", "1400000US06001402600", "1400000US06001403100", "1400000US06001401300", "1400000US06001402900", "1400000US06001401600", "1400000US06001402700", "1400000US06001983200", "1400000US06001403701"},
		},
		{
			Name:         "dataset geographies near point 2",
			Query:        `query { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{near: {lon:-122.270, lat:37.805, radius:100}}}) { name geoid }} }`,
			Vars:         vars,
			Selector:     "census_datasets.0.geographies.#.geoid",
			SelectExpect: []string{"1400000US06001402801", "1400000US06001402900"},
		},
		{
			Name:         "dataset geographies near point 3",
			Query:        `query { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{near: {lon:-122.270, lat:37.805, radius:10}}}) { name geoid }} }`,
			Vars:         vars,
			Selector:     "census_datasets.0.geographies.#.geoid",
			SelectExpect: []string{"1400000US06001402900"},
		},
		{
			Name:         "dataset geographies near point 4",
			Query:        `query { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "county", location:{near: {lon:-122.270, lat:37.805, radius:1000}}}) { name geoid }} }`,
			Vars:         vars,
			Selector:     "census_datasets.0.geographies.#.geoid",
			SelectExpect: []string{"0500000US06001"},
		},
		{
			Name:         "dataset geographies in bbox 1",
			Query:        `query($bbox:BoundingBox) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{bbox:$bbox}}) { name geoid }} }`,
			Vars:         hw{"bbox": hw{"min_lon": -122.27187746297761, "min_lat": 37.86760085920619, "max_lon": -122.26331772424285, "max_lat": 37.874244507564896}},
			Selector:     "census_datasets.0.geographies.#.geoid",
			SelectExpect: []string{"1400000US06001982100", "1400000US06001422902", "1400000US06001422901", "1400000US06001422400", "1400000US06001422800"},
		},
		{
			Name:         "dataset geographies in bbox 2",
			Query:        `query($bbox:BoundingBox) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{bbox:$bbox}}) { name geoid }} }`,
			Vars:         hw{"bbox": hw{"min_lon": -122.2698781543005, "min_lat": 37.80700393130445, "max_lon": -122.2677640139239, "max_lat": 37.8088734037938}},
			Selector:     "census_datasets.0.geographies.#.geoid",
			SelectExpect: []string{"1400000US06001402801", "1400000US06001402900"},
		},
		{
			Name:         "dataset geographies by id",
			Query:        `query($ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{ids:$ids}) { name geoid }} }`,
			Vars:         hw{"ids": []int{geographyId}},
			Selector:     "census_datasets.0.geographies.#.geoid",
			SelectExpect: []string{"1400000US06001403000"},
		},
		{
			Name:   "dataset geographies with focus",
			Query:  `query($focus: FocusPoint) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer:"county", location:{focus:$focus}}) { name geoid }} }`,
			Vars:   hw{"focus": hw{"lon": -122.270, "lat": 37.805}},
			Expect: `{"census_datasets":[{"name":"tiger2024","geographies":[{"geoid":"0500000US06001","name":"Alameda"},{"geoid":"0500000US53033","name":"King"}]}]}`,
		},
		{
			Name:   "dataset geographies with focus 2",
			Query:  `query($focus: FocusPoint) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer:"county", location:{focus:$focus}}) { name geoid }} }`,
			Vars:   hw{"focus": hw{"lon": -122.180, "lat": 48.390}},
			Expect: `{"census_datasets":[{"name":"tiger2024","geographies":[{"geoid":"0500000US53033","name":"King"},{"geoid":"0500000US06001","name":"Alameda"}]}]}`,
		},
		{
			Name:   "dataset geographies layer",
			Query:  `query($ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{ids:$ids}) { name geoid layer { name }}} }`,
			Vars:   hw{"ids": []int{geographyId}},
			Expect: `{"census_datasets":[{"geographies":[{"geoid":"1400000US06001403000","layer":{"name":"tract"},"name":"4030"}],"name":"tiger2024"}]}`,
		},
		{
			Name:   "dataset geographies source",
			Query:  `query($ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{ids:$ids}) { name geoid source { name }}} }`,
			Vars:   hw{"ids": []int{geographyId}},
			Expect: `{"census_datasets":[{"geographies":[{"geoid":"1400000US06001403000","name":"4030","source":{"name":"tl_2024_06_tract.zip"}}],"name":"tiger2024"}]}`,
		},
		// Sources
		{
			Name:   "sources",
			Query:  `query { census_datasets(where:{name:"acsdt5y2022"}) {name sources { name }} }`,
			Vars:   vars,
			Expect: ` {"census_datasets":[{"name":"acsdt5y2022","sources":[{"name":"acsdt5y2022-b01001.dat"},{"name":"acsdt5y2022-b01001a.dat"},{"name":"acsdt5y2022-b01001b.dat"},{"name":"acsdt5y2022-b01001c.dat"},{"name":"acsdt5y2022-b01001d.dat"},{"name":"acsdt5y2022-b01001e.dat"},{"name":"acsdt5y2022-b01001f.dat"},{"name":"acsdt5y2022-b01001g.dat"},{"name":"acsdt5y2022-b01001h.dat"},{"name":"acsdt5y2022-b01001i.dat"}]}]}`,
		},
		// Source layers
		{
			Name:   "source layers",
			Query:  `query { census_datasets(where:{name:"tiger2024"}) {name sources(where:{name:"tl_2024_06_tract.zip"}) {name layers { name description }} } }`,
			Vars:   vars,
			Expect: `{"census_datasets":[{"name":"tiger2024","sources":[{"layers":[{"description":"Layer: tract","name":"tract"}],"name":"tl_2024_06_tract.zip"}]}]}`,
		},
		// Source tables: an ACS source resolves to the table it loaded; a TIGER source
		// (geographies only) resolves to none -- the tables-vs-layers distinction.
		{
			Name:   "source tables",
			Query:  `query { census_datasets(where:{name:"acsdt5y2022"}) {name sources(where:{name:"acsdt5y2022-b01001.dat"}) {name tables { table_name }} } }`,
			Vars:   vars,
			Expect: `{"census_datasets":[{"name":"acsdt5y2022","sources":[{"name":"acsdt5y2022-b01001.dat","tables":[{"table_name":"b01001"}]}]}]}`,
		},
		{
			Name:   "source tables empty for tiger",
			Query:  `query { census_datasets(where:{name:"tiger2024"}) {name sources(where:{name:"tl_2024_06_tract.zip"}) {name tables { table_name }} } }`,
			Vars:   vars,
			Expect: `{"census_datasets":[{"name":"tiger2024","sources":[{"name":"tl_2024_06_tract.zip","tables":null}]}]}`,
		},
		{
			Name:   "source geographies",
			Query:  `query { census_datasets(where:{name:"tiger2024"}) {name sources(where:{name:"tl_2024_us_county.zip"}) {name geographies(where:{search:"ala"}) { name } } } }`,
			Vars:   vars,
			Expect: `{"census_datasets":[{"name":"tiger2024","sources":[{"geographies":[{"name":"Alameda"}],"name":"tl_2024_us_county.zip"}]}]}`,
		},
		// Intersection areas
		{
			Name:  "dataset intersection areas by stop buffer - tract",
			Query: `query($stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{stop_buffer:{stop_ids:$stop_ids, radius:100}}}) { name geoid geometry_area geometry intersection_geometry intersection_area }} }`,
			Vars:  hw{"stop_ids": []int{bartFtvlStopId}},
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "census_datasets.0.geographies").Array(),
					1,
					1918913.384123061,
					31235.844686623335,
				)
			},
		},
		{
			Name:  "dataset intersection areas by stop buffer - tract, 1km",
			Query: `query($stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(limit:1000, where:{layer: "tract", location:{stop_buffer:{stop_ids:$stop_ids, radius:1000}}}) { name geoid geometry_area intersection_geometry intersection_area }} }`,
			Vars:  hw{"stop_ids": []int{bartFtvlStopId}},
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "census_datasets.0.geographies").Array(),
					10,
					9496243.013759723,
					3123584.4581301054,
				)
			},
		},
		{
			// Radius at the clamp ceiling (1600m ~ 1 mile). Expected values
			// derived independently via direct SQL; under the previous 1000m
			// clamp this query would silently return the 1km results instead.
			Name:  "dataset intersection areas by stop buffer - tract, 1600m clamp ceiling",
			Query: `query($stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(limit:1000, where:{layer: "tract", location:{stop_buffer:{stop_ids:$stop_ids, radius:1600}}}) { name geoid geometry_area intersection_geometry intersection_area }} }`,
			Vars:  hw{"stop_ids": []int{bartFtvlStopId}},
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "census_datasets.0.geographies").Array(),
					16,
					17083972.98913558,
					7996376.297622201,
				)
			},
		},
		{
			Name:  "dataset intersection areas by stop buffer, 2 stops - tract",
			Query: `query($stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{stop_buffer:{stop_ids:$stop_ids, radius:100}}}) { name geoid geometry_area intersection_geometry intersection_area }} }`,
			Vars:  hw{"stop_ids": []int{bartFtvlStopId, bartMcarStopId}},
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "census_datasets.0.geographies").Array(),
					3,
					3941244.1183623667,
					62472.080173725684,
				)
			},
		},
		{
			Name:  "dataset intersection areas within feature - tract",
			Query: `query($feature:Polygon) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{within:$feature}}) { name geoid geometry_area intersection_geometry intersection_area }} }`,
			Vars: hw{"feature": hw{"type": "Polygon", "coordinates": [][][]float64{{
				{-122.27463277683867, 37.805635064682264},
				{-122.28006473340696, 37.80461858815316},
				{-122.27406099193678, 37.801456127261474},
				{-122.2754189810789, 37.79671218203016},
				{-122.27041586318674, 37.799648945955155},
				{-122.26398328303992, 37.79863238703946},
				{-122.26791430424078, 37.80247264731531},
				{-122.26441212171653, 37.80693387544258},
				{-122.269558185834, 37.806199767818995},
				{-122.27313184147101, 37.81066077079923},
				{-122.27463277683867, 37.805635064682264},
			}}}},
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "census_datasets.0.geographies").Array(),
					11,
					4755616.146625203,
					829386.4530724211,
				)
			},
		},
		{
			Name:  "dataset intersection areas within feature - county",
			Query: `query($feature:Polygon) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "county", location:{within:$feature}}) { name geoid geometry_area intersection_geometry intersection_area }} }`,
			Vars: hw{"feature": hw{"type": "Polygon", "coordinates": [][][]float64{{
				{-122.27463277683867, 37.805635064682264},
				{-122.28006473340696, 37.80461858815316},
				{-122.27406099193678, 37.801456127261474},
				{-122.2754189810789, 37.79671218203016},
				{-122.27041586318674, 37.799648945955155},
				{-122.26398328303992, 37.79863238703946},
				{-122.26791430424078, 37.80247264731531},
				{-122.26441212171653, 37.80693387544258},
				{-122.269558185834, 37.806199767818995},
				{-122.27313184147101, 37.81066077079923},
				{-122.27463277683867, 37.805635064682264},
			}}}},
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "census_datasets.0.geographies").Array(),
					1,
					countyArea,
					829386.6022729833,
				)
			},
		},
		{
			Name:  "dataset intersection areas within feature - county (big)",
			Query: `query($feature:Polygon) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "county", location:{within:$feature}}) { name geoid geometry_area intersection_geometry intersection_area }} }`,
			Vars: hw{"feature": hw{"type": "Polygon", "coordinates": [][][]float64{{
				{-123.77489413290716, 38.794161309061735},
				{-122.69431950796763, 35.52679604934255},
				{-119.9104881819854, 37.991860068760204},
				{-123.77489413290716, 38.794161309061735},
			}}}},
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "census_datasets.0.geographies").Array(),
					1,
					countyArea,
					countyArea,
				)
			},
		},
		{
			// Combined within + stop_buffer must honor BOTH filters. Here
			// `within` is a large polygon that fully contains the FTVL buffer,
			// so the search area reduces to the buffer and the result matches
			// the stop-buffer-only case (one tract, ~31235 m^2 of buffer area).
			// Before the combined branch, `within` won outright and the buffer
			// was ignored — this query would have returned every tract in the
			// polygon instead.
			Name:  "combined within and stop buffer - tract",
			Query: `query($feature:Polygon, $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{within:$feature, stop_buffer:{stop_ids:$stop_ids, radius:100}}}) { name geoid geometry_area intersection_geometry intersection_area }} }`,
			Vars: hw{
				"stop_ids": []int{bartFtvlStopId},
				"feature": hw{"type": "Polygon", "coordinates": [][][]float64{{
					{-123.77489413290716, 38.794161309061735},
					{-122.69431950796763, 35.52679604934255},
					{-119.9104881819854, 37.991860068760204},
					{-123.77489413290716, 38.794161309061735},
				}}},
			},
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "census_datasets.0.geographies").Array(),
					1,
					1918913.384123061,
					31235.844686623343,
				)
			},
		},
		{
			// Partial overlap: the polygon's eastern edge runs through the
			// FTVL stop, so the clip is the west half of the 100m buffer and
			// the intersection area is half the buffer-only case. This is the
			// case that pins ST_Intersection semantics from both sides: if
			// `within` were ignored the result would be the full 31235.84, and
			// if the buffer were ignored it would be every tract in the
			// rectangle.
			Name:  "combined within and stop buffer partial overlap - tract",
			Query: `query($feature:Polygon, $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{within:$feature, stop_buffer:{stop_ids:$stop_ids, radius:100}}}) { name geoid geometry_area intersection_geometry intersection_area }} }`,
			Vars: hw{
				"stop_ids": []int{bartFtvlStopId},
				"feature": hw{"type": "Polygon", "coordinates": [][][]float64{{
					{-122.5, 37.5},
					{-122.224175, 37.5},
					{-122.224175, 38.0},
					{-122.5, 38.0},
					{-122.5, 37.5},
				}}},
			},
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "census_datasets.0.geographies").Array(),
					1,
					1918913.384123061,
					15617.923991315816,
				)
			},
		},
		{
			// Disjoint polygon and buffer: the clip intersection is empty and
			// no geographies match, rather than erroring or falling back to
			// either filter alone.
			Name:  "combined within and stop buffer disjoint - tract",
			Query: `query($feature:Polygon, $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{within:$feature, stop_buffer:{stop_ids:$stop_ids, radius:100}}}) { name geoid intersection_area }} }`,
			Vars: hw{
				"stop_ids": []int{bartFtvlStopId},
				"feature": hw{"type": "Polygon", "coordinates": [][][]float64{{
					{-121.6, 38.4},
					{-121.4, 38.4},
					{-121.4, 38.7},
					{-121.6, 38.7},
					{-121.6, 38.4},
				}}},
			},
			F: func(t *testing.T, jj string) {
				assert.Empty(t, gjson.Get(jj, "census_datasets.0.geographies").Array(), "disjoint clip must match no geographies")
			},
		},
		{
			// Radius 0 combines as polygon-restricted point matching: the FTVL
			// stop point is inside the polygon, so its containing tract
			// matches.
			Name:  "combined within and stop buffer radius 0 - tract",
			Query: `query($feature:Polygon, $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{within:$feature, stop_buffer:{stop_ids:$stop_ids, radius:0}}}) { name geoid }} }`,
			Vars: hw{
				"stop_ids": []int{bartFtvlStopId},
				"feature": hw{"type": "Polygon", "coordinates": [][][]float64{{
					{-123.77489413290716, 38.794161309061735},
					{-122.69431950796763, 35.52679604934255},
					{-119.9104881819854, 37.991860068760204},
					{-123.77489413290716, 38.794161309061735},
				}}},
			},
			Expect: `{"census_datasets":[{"name":"tiger2024","geographies":[{"geoid":"1400000US06001406100","name":"4061"}]}]}`,
		},
		{
			// Radius 0 with the stop outside the polygon: the point is
			// filtered out, not silently matched.
			Name:  "combined within and stop buffer radius 0 outside polygon - tract",
			Query: `query($feature:Polygon, $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{within:$feature, stop_buffer:{stop_ids:$stop_ids, radius:0}}}) { name geoid }} }`,
			Vars: hw{
				"stop_ids": []int{bartFtvlStopId},
				"feature": hw{"type": "Polygon", "coordinates": [][][]float64{{
					{-121.6, 38.4},
					{-121.4, 38.4},
					{-121.4, 38.7},
					{-121.6, 38.7},
					{-121.6, 38.4},
				}}},
			},
			F: func(t *testing.T, jj string) {
				assert.Empty(t, gjson.Get(jj, "census_datasets.0.geographies").Array(), "stop outside the polygon must not match")
			},
		},
		{
			// A bbox containing the whole buffer reduces to the
			// stop-buffer-only result, the same as the `within` case above.
			// Before bbox composed, bbox won outright and the buffer was
			// ignored — this would have returned every tract in the box.
			Name:  "combined bbox and stop buffer - tract",
			Query: `query($bbox:BoundingBox, $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{bbox:$bbox, stop_buffer:{stop_ids:$stop_ids, radius:100}}}) { name geoid geometry_area intersection_area }} }`,
			Vars: hw{
				"stop_ids": []int{bartFtvlStopId},
				"bbox":     hw{"min_lon": -123.0, "min_lat": 37.0, "max_lon": -122.0, "max_lat": 38.0},
			},
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "census_datasets.0.geographies").Array(),
					1,
					1918913.384123061,
					31235.844686623343,
				)
			},
		},
		{
			// Same rectangle as the `within` partial-overlap case, expressed
			// as a bbox: its eastern edge runs through the FTVL stop, so the
			// clip is the west half of the buffer. ST_MakeEnvelope and the
			// equivalent polygon must therefore produce the identical area —
			// this pins bbox composition to the same semantics as `within`,
			// and fails in both directions if either filter is dropped.
			Name:  "combined bbox and stop buffer partial overlap - tract",
			Query: `query($bbox:BoundingBox, $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{bbox:$bbox, stop_buffer:{stop_ids:$stop_ids, radius:100}}}) { name geoid geometry_area intersection_area }} }`,
			Vars: hw{
				"stop_ids": []int{bartFtvlStopId},
				"bbox":     hw{"min_lon": -122.5, "min_lat": 37.5, "max_lon": -122.224175, "max_lat": 38.0},
			},
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "census_datasets.0.geographies").Array(),
					1,
					1918913.384123061,
					15617.923991315816,
				)
			},
		},
		{
			// Disjoint bbox and buffer: empty clip, no geographies, rather
			// than falling back to either filter alone. The bbox is inside the
			// fixture extent and covers 22 tracts, ~10km from the FTVL stop, so
			// dropping the buffer would return those 22 rather than nothing.
			Name:  "combined bbox and stop buffer disjoint - tract",
			Query: `query($bbox:BoundingBox, $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{bbox:$bbox, stop_buffer:{stop_ids:$stop_ids, radius:100}}}) { name geoid intersection_area }} }`,
			Vars: hw{
				"stop_ids": []int{bartFtvlStopId},
				"bbox":     hw{"min_lon": -122.30, "min_lat": 37.86, "max_lon": -122.26, "max_lat": 37.88},
			},
			F: func(t *testing.T, jj string) {
				assert.Empty(t, gjson.Get(jj, "census_datasets.0.geographies").Array(), "disjoint clip must match no geographies")
			},
		},
		{
			// Radius 0 with a bbox is bbox-restricted point matching, matching
			// the `within` behavior rather than dropping the stop filter.
			Name:  "combined bbox and stop buffer radius 0 - tract",
			Query: `query($bbox:BoundingBox, $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{bbox:$bbox, stop_buffer:{stop_ids:$stop_ids, radius:0}}}) { name geoid }} }`,
			Vars: hw{
				"stop_ids": []int{bartFtvlStopId},
				"bbox":     hw{"min_lon": -123.0, "min_lat": 37.0, "max_lon": -122.0, "max_lat": 38.0},
			},
			Expect: `{"census_datasets":[{"name":"tiger2024","geographies":[{"geoid":"1400000US06001406100","name":"4061"}]}]}`,
		},
		{
			// Radius 0 with the stop outside the bbox: filtered out, not
			// silently matched. Sole cover for the bbox arm of the
			// area-restricted point match.
			Name:  "combined bbox and stop buffer radius 0 outside bbox - tract",
			Query: `query($bbox:BoundingBox, $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{bbox:$bbox, stop_buffer:{stop_ids:$stop_ids, radius:0}}}) { name geoid }} }`,
			Vars: hw{
				"stop_ids": []int{bartFtvlStopId},
				"bbox":     hw{"min_lon": -122.30, "min_lat": 37.86, "max_lon": -122.26, "max_lat": 37.88},
			},
			F: func(t *testing.T, jj string) {
				assert.Empty(t, gjson.Get(jj, "census_datasets.0.geographies").Array(), "stop outside the bbox must not match")
			},
		},
		{
			// `near` yields to a stop_buffer rather than preempting it, so a
			// radius-0 buffer still reaches the area-restricted point match.
			// Without the guard on the `near` branch this returns the tracts
			// around the `near` point and drops both other filters.
			Name:  "bbox and stop buffer radius 0 with near - tract",
			Query: `query($bbox:BoundingBox, $near:PointRadius, $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{bbox:$bbox, near:$near, stop_buffer:{stop_ids:$stop_ids, radius:0}}}) { name geoid }} }`,
			Vars: hw{
				"stop_ids": []int{bartFtvlStopId},
				"bbox":     hw{"min_lon": -123.0, "min_lat": 37.0, "max_lon": -122.0, "max_lat": 38.0},
				"near":     hw{"lon": -122.270, "lat": 37.805, "radius": 1000.0},
			},
			Expect: `{"census_datasets":[{"name":"tiger2024","geographies":[{"geoid":"1400000US06001406100","name":"4061"}]}]}`,
		},
		{
			// `near` alongside a positive-radius stop_buffer: the buffer wins.
			// The FTVL 100m buffer touches one tract; the `near` circle covers
			// many, so this discriminates which filter took effect.
			Name:  "stop buffer with near - tract",
			Query: `query($near:PointRadius, $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{near:$near, stop_buffer:{stop_ids:$stop_ids, radius:100}}}) { name geoid }} }`,
			Vars: hw{
				"stop_ids": []int{bartFtvlStopId},
				"near":     hw{"lon": -122.270, "lat": 37.805, "radius": 1000.0},
			},
			Expect: `{"census_datasets":[{"name":"tiger2024","geographies":[{"geoid":"1400000US06001406100","name":"4061"}]}]}`,
		},
		{
			// Two separate tracts are both fully covered, and the neighbors
			// that only share a boundary get no area.
			Name:  "geography ids - tract",
			Query: `query($ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{geography_ids:$ids}}) { geoid geometry_area intersection_area }} }`,
			Vars:  hw{"ids": []int{ftvlTractId, geographyId}},
			F: func(t *testing.T, jj string) {
				covered := map[string]bool{}
				for _, v := range gjson.Get(jj, "census_datasets.0.geographies").Array() {
					geoid := v.Get("geoid").String()
					if geoid == "1400000US06001406100" || geoid == "1400000US06001403000" {
						covered[geoid] = true
						assert.InDelta(t, v.Get("geometry_area").Float(), v.Get("intersection_area").Float(), 0.01, "expected %s fully covered", geoid)
					} else {
						assert.Less(t, v.Get("intersection_area").Float(), 1.0, "expected no area for neighbor %s", geoid)
					}
				}
				assert.Len(t, covered, 2, "expected both tracts")
			},
		},
		{
			// Each search area shares borders with the tract's neighbors, and
			// `within` overlaps two of them too. The shared border is a line,
			// which isn't part of the overlap.
			Name:  "intersection geometry has only polygons",
			Query: `query($feature:Polygon, $ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) { within: geographies(where:{layer: "tract", location:{within:$feature}}) { geoid intersection_area intersection_geometry } ids: geographies(where:{layer: "tract", location:{geography_ids:$ids}}) { geoid intersection_area intersection_geometry } }}`,
			Vars:  hw{"feature": movedOutline, "ids": []int{geographyId}},
			F: func(t *testing.T, jj string) {
				for path, expectOverlap := range map[string][]string{
					"census_datasets.0.within": {"1400000US06001403000", "1400000US06001403100", "1400000US06001983200"},
					"census_datasets.0.ids":    {"1400000US06001403000"},
				} {
					rows := gjson.Get(jj, path).Array()
					assert.Greater(t, len(rows), len(expectOverlap), "expected neighbors that only share a border at %s", path)
					var overlap []string
					for _, v := range rows {
						geoid := v.Get("geoid").String()
						assert.Contains(t, []string{"Polygon", "MultiPolygon"}, v.Get("intersection_geometry.type").String(), "geometry type of %s at %s", geoid, path)
						if len(v.Get("intersection_geometry.coordinates").Array()) > 0 {
							overlap = append(overlap, geoid)
							assert.Positive(t, v.Get("intersection_area").Float(), "intersection area of %s at %s", geoid, path)
						}
					}
					assert.ElementsMatch(t, expectOverlap, overlap, "geographies with an outline at %s", path)
				}
			},
		},
		{
			// Overlapping geographies are merged: the county and a tract
			// inside it cover the county once.
			Name:  "geography ids overlapping - county",
			Query: `query($ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "county", location:{geography_ids:$ids}}) { geoid geometry_area intersection_area }} }`,
			Vars:  hw{"ids": []int{alamedaCountyId, ftvlTractId}},
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "census_datasets.0.geographies").Array(),
					1,
					countyArea,
					countyArea,
				)
			},
		},
		{
			// The county contains the whole FTVL buffer, so the result matches
			// the stop-buffer-only case.
			Name:  "combined geography ids and stop buffer - tract",
			Query: `query($ids:[Int!], $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{geography_ids:$ids, stop_buffer:{stop_ids:$stop_ids, radius:100}}}) { name geoid geometry_area intersection_area }} }`,
			Vars: hw{
				"ids":      []int{alamedaCountyId},
				"stop_ids": []int{bartFtvlStopId},
			},
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "census_datasets.0.geographies").Array(),
					1,
					1918913.384123061,
					31235.844686623343,
				)
			},
		},
		{
			// The tract holding the stop matches, and a tract away from the
			// buffer leaves nothing to search. Dropping either filter would
			// return a tract for both.
			Name:  "combined geography ids and stop buffer disjoint - tract",
			Query: `query($inside:[Int!], $outside:[Int!], $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) { inside: geographies(where:{layer: "tract", location:{geography_ids:$inside, stop_buffer:{stop_ids:$stop_ids, radius:100}}}) { geoid } outside: geographies(where:{layer: "tract", location:{geography_ids:$outside, stop_buffer:{stop_ids:$stop_ids, radius:100}}}) { geoid } } }`,
			Vars: hw{
				"inside":   []int{ftvlTractId},
				"outside":  []int{geographyId},
				"stop_ids": []int{bartFtvlStopId},
			},
			F: func(t *testing.T, jj string) {
				assert.Equal(t, []string{"1400000US06001406100"}, gqlcase.Strings(gjson.Get(jj, "census_datasets.0.inside.#.geoid").Array()))
				assert.Empty(t, gjson.Get(jj, "census_datasets.0.outside").Array(), "disjoint clip must match no geographies")
			},
		},
		{
			// Radius 0 matches the stop's tract only when the stop is inside
			// the named geographies.
			Name:  "combined geography ids and stop buffer radius 0 - tract",
			Query: `query($inside:[Int!], $outside:[Int!], $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) { inside: geographies(where:{layer: "tract", location:{geography_ids:$inside, stop_buffer:{stop_ids:$stop_ids, radius:0}}}) { geoid } outside: geographies(where:{layer: "tract", location:{geography_ids:$outside, stop_buffer:{stop_ids:$stop_ids, radius:0}}}) { geoid } } }`,
			Vars: hw{
				"inside":   []int{alamedaCountyId},
				"outside":  []int{geographyId},
				"stop_ids": []int{bartFtvlStopId},
			},
			F: func(t *testing.T, jj string) {
				assert.Equal(t, []string{"1400000US06001406100"}, gqlcase.Strings(gjson.Get(jj, "census_datasets.0.inside.#.geoid").Array()))
				assert.Empty(t, gjson.Get(jj, "census_datasets.0.outside").Array(), "stop outside the geographies must not match")
			},
		},
		{
			// Exclude subtracts the buffer from the query area. The FTVL buffer
			// lies inside the FTVL tract, so the tract keeps its area less the
			// buffer's, and the neighbors that only share a boundary get none.
			Name:  "combined geography ids and stop buffer exclude - tract",
			Query: `query($ids:[Int!], $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{geography_ids:$ids, stop_buffer:{stop_ids:$stop_ids, radius:100, exclude:true}}}) { geoid geometry_area intersection_area }} }`,
			Vars: hw{
				"ids":      []int{ftvlTractId},
				"stop_ids": []int{bartFtvlStopId},
			},
			F: func(t *testing.T, jj string) {
				found := false
				for _, v := range gjson.Get(jj, "census_datasets.0.geographies").Array() {
					if v.Get("geoid").String() == "1400000US06001406100" {
						found = true
						// The tract's area and the buffer's, from the cases above.
						assert.InDelta(t, 1918913.384123061-31235.844686623343, v.Get("intersection_area").Float(), 1.0, "expected the tract less the buffer")
					} else {
						assert.Less(t, v.Get("intersection_area").Float(), 1.0, "expected no area for neighbor %s", v.Get("geoid").String())
					}
				}
				assert.True(t, found, "expected the tract itself")
			},
		},
		{
			// A buffer away from the query area subtracts nothing, where the
			// intersection matches no geographies.
			Name:  "combined geography ids and stop buffer exclude disjoint - tract",
			Query: `query($ids:[Int!], $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{geography_ids:$ids, stop_buffer:{stop_ids:$stop_ids, radius:100, exclude:true}}}) { geoid geometry_area intersection_area }} }`,
			Vars: hw{
				"ids":      []int{geographyId},
				"stop_ids": []int{bartFtvlStopId},
			},
			F: func(t *testing.T, jj string) {
				found := false
				for _, v := range gjson.Get(jj, "census_datasets.0.geographies").Array() {
					if v.Get("geoid").String() == "1400000US06001403000" {
						found = true
						assert.InDelta(t, v.Get("geometry_area").Float(), v.Get("intersection_area").Float(), 0.01, "expected the tract fully covered")
					} else {
						assert.Less(t, v.Get("intersection_area").Float(), 1.0, "expected no area for neighbor %s", v.Get("geoid").String())
					}
				}
				assert.True(t, found, "expected the tract itself")
			},
		},
		{
			// Inside and outside the buffers split the query area, so each
			// tract's two parts add up to its overlap with the county.
			Name:  "combined geography ids and stop buffer exclude splits area - tract",
			Query: `query($ids:[Int!], $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) { area: geographies(limit:1000, where:{layer: "tract", location:{geography_ids:$ids}}) { geoid intersection_area } inside: geographies(limit:1000, where:{layer: "tract", location:{geography_ids:$ids, stop_buffer:{stop_ids:$stop_ids, radius:1000}}}) { geoid intersection_area } outside: geographies(limit:1000, where:{layer: "tract", location:{geography_ids:$ids, stop_buffer:{stop_ids:$stop_ids, radius:1000, exclude:true}}}) { geoid intersection_area } } }`,
			Vars: hw{
				"ids":      []int{alamedaCountyId},
				"stop_ids": []int{bartFtvlStopId, bartMcarStopId},
			},
			F: testStopBufferSplit,
		},
		{
			// The same split holds for a bbox query area.
			Name:  "combined bbox and stop buffer exclude splits area - tract",
			Query: `query($bbox:BoundingBox, $stop_ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) { area: geographies(limit:1000, where:{layer: "tract", location:{bbox:$bbox}}) { geoid intersection_area } inside: geographies(limit:1000, where:{layer: "tract", location:{bbox:$bbox, stop_buffer:{stop_ids:$stop_ids, radius:1000}}}) { geoid intersection_area } outside: geographies(limit:1000, where:{layer: "tract", location:{bbox:$bbox, stop_buffer:{stop_ids:$stop_ids, radius:1000, exclude:true}}}) { geoid intersection_area } } }`,
			Vars: hw{
				"bbox":     hw{"min_lon": -122.30, "min_lat": 37.75, "max_lon": -122.20, "max_lat": 37.85},
				"stop_ids": []int{bartFtvlStopId, bartMcarStopId},
			},
			F: testStopBufferSplit,
		},
		{
			// Exclude requires a query area and a positive radius.
			Name:                "stop buffer exclude without a query area",
			Query:               excludeQuery,
			Vars:                hw{"stop_buffer": hw{"stop_ids": []int{bartFtvlStopId}, "radius": 100.0, "exclude": true}},
			ExpectErrorContains: "stop_buffer.exclude requires",
		},
		{
			Name:                "stop buffer exclude with radius 0",
			Query:               excludeQuery,
			Vars:                hw{"bbox": excludeBbox, "stop_buffer": hw{"stop_ids": []int{bartFtvlStopId}, "radius": 0.0, "exclude": true}},
			ExpectErrorContains: "stop_buffer.exclude requires",
		},
		{
			Name:                "stop buffer exclude without a radius",
			Query:               excludeQuery,
			Vars:                hw{"bbox": excludeBbox, "stop_buffer": hw{"stop_ids": []int{bartFtvlStopId}, "exclude": true}},
			ExpectErrorContains: "stop_buffer.exclude requires",
		},
		{
			// An empty stop list gets the same check.
			Name:                "stop buffer exclude without stop ids or a query area",
			Query:               excludeQuery,
			Vars:                hw{"stop_buffer": hw{"stop_ids": []int{}, "radius": 100.0, "exclude": true}},
			ExpectErrorContains: "stop_buffer.exclude requires",
		},
		{
			Name:                "stop buffer exclude without stop ids, with radius 0",
			Query:               excludeQuery,
			Vars:                hw{"bbox": excludeBbox, "stop_buffer": hw{"stop_ids": []int{}, "radius": 0.0, "exclude": true}},
			ExpectErrorContains: "stop_buffer.exclude requires",
		},
		{
			// An id that names no geography matches nothing, and is ignored
			// beside one that does.
			Name:  "geography ids unknown - county",
			Query: `query($known:[Int!], $unknown:[Int!]) { census_datasets(where:{name:"tiger2024"}) { known: geographies(where:{layer: "county", location:{geography_ids:$known}}) { geoid } unknown: geographies(where:{layer: "county", location:{geography_ids:$unknown}}) { geoid } } }`,
			Vars: hw{
				"known":   []int{alamedaCountyId, -1},
				"unknown": []int{-1},
			},
			F: func(t *testing.T, jj string) {
				assert.Equal(t, []string{"0500000US06001"}, gqlcase.Strings(gjson.Get(jj, "census_datasets.0.known.#.geoid").Array()))
				assert.Empty(t, gjson.Get(jj, "census_datasets.0.unknown").Array(), "unknown id must match no geographies")
			},
		},
		{
			// `within` takes precedence: the triangle around Alameda County
			// wins over King County.
			Name:  "within and geography ids - county",
			Query: `query($feature:Polygon, $ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "county", location:{within:$feature, geography_ids:$ids}}) { geoid }} }`,
			Vars: hw{
				"ids": []int{kingCountyId},
				"feature": hw{"type": "Polygon", "coordinates": [][][]float64{{
					{-123.77489413290716, 38.794161309061735},
					{-122.69431950796763, 35.52679604934255},
					{-119.9104881819854, 37.991860068760204},
					{-123.77489413290716, 38.794161309061735},
				}}},
			},
			Selector:     "census_datasets.0.geographies.#.geoid",
			SelectExpect: []string{"0500000US06001"},
		},
		{
			Name:  "agency intersection areas - county",
			Query: `query { agencies(where:{agency_id:"BART"}) { agency_id census_geographies(where:{layer:"county", radius:1000.0}) { name geoid geometry_area intersection_geometry intersection_area } } }`,
			Vars:  vars,
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "agencies.0.census_geographies").Array(),
					1,
					countyArea,
					65341023.520996064,
				)
			},
		},
		{
			Name:  "agency intersection areas - tract",
			Query: `query { agencies(where:{agency_id:"BART"}) { agency_id census_geographies(where:{layer:"tract", radius:100.0}) { name geoid geometry_area intersection_geometry intersection_area } } }`,
			Vars:  vars,
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "agencies.0.census_geographies").Array(),
					37,
					73325244.76026103,
					687170.8023190418,
				)
			},
		},
		{
			// Same as above but with dataset pinned by name, which triggers the
			// composite (layer_id, geometry) index pushdown in the builder.
			// Results must be identical to the no-dataset case above.
			Name:  "agency intersection areas - tract, dataset pinned",
			Query: `query { agencies(where:{agency_id:"BART"}) { agency_id census_geographies(where:{dataset:"tiger2024", layer:"tract", radius:100.0}) { name geoid geometry_area intersection_geometry intersection_area } } }`,
			Vars:  vars,
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "agencies.0.census_geographies").Array(),
					37,
					73325244.76026103,
					687170.8023190418,
				)
			},
		},
		{
			// The circle is subdivided before intersecting; the tracts it
			// touches still add up to its whole area.
			Name:  "subdivided search area - tract",
			Query: `query($feature:Polygon) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{within:$feature}}) { name geoid geometry_area intersection_area }} }`,
			Vars:  hw{"feature": circle},
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "census_datasets.0.geographies").Array(),
					56,
					52213095.85575217,
					circleArea,
				)
			},
		},
		{
			// The county containing the circle reports the same area as the
			// sum of its tracts.
			Name:  "subdivided search area - county",
			Query: `query($feature:Polygon) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "county", location:{within:$feature}}) { name geoid geometry_area intersection_area }} }`,
			Vars:  hw{"feature": circle},
			F: func(t *testing.T, jj string) {
				testIntersectionArea(
					t,
					gjson.Get(jj, "census_datasets.0.geographies").Array(),
					1,
					countyArea,
					circleArea,
				)
			},
		},
		{
			// A tract searched within its own outline is fully covered, and
			// the neighbors that only share its boundary get no area.
			Name:  "subdivided search area - tract within its own outline",
			Query: `query($feature:Polygon) { census_datasets(where:{name:"tiger2024"}) {name geographies(where:{layer: "tract", location:{within:$feature}}) { geoid geometry_area intersection_area }} }`,
			Vars:  hw{"feature": tractOutline},
			F: func(t *testing.T, jj string) {
				found := false
				for _, v := range gjson.Get(jj, "census_datasets.0.geographies").Array() {
					if v.Get("geoid").String() == "1400000US06001450701" {
						found = true
						assert.InDelta(t, v.Get("geometry_area").Float(), v.Get("intersection_area").Float(), 0.01, "expected the tract fully covered")
					} else {
						assert.Less(t, v.Get("intersection_area").Float(), 1.0, "expected no area for neighbor %s", v.Get("geoid").String())
					}
				}
				assert.True(t, found, "expected the tract itself")
			},
		},
		{
			// With no radius, an agency matches the geographies containing its
			// stops, and lists each once however many stops it contains.
			Name:  "agency geographies without radius - county",
			Query: `query { agencies(where:{agency_id:"BART"}) { agency_id census_geographies(where:{layer:"county"}) { geoid } } }`,
			Vars:  vars,
			F: func(t *testing.T, jj string) {
				geoids := gjson.Get(jj, "agencies.0.census_geographies.#.geoid").Array()
				if assert.Len(t, geoids, 1) {
					assert.Equal(t, "0500000US06001", geoids[0].String())
				}
			},
		},
		{
			Name:  "agency geographies without radius - tract",
			Query: `query { agencies(where:{agency_id:"BART"}) { agency_id census_geographies(where:{layer:"tract"}) { geoid } } }`,
			Vars:  vars,
			F: func(t *testing.T, jj string) {
				geoids := gjson.Get(jj, "agencies.0.census_geographies.#.geoid").Array()
				assert.NotEmpty(t, geoids)
				seen := map[string]bool{}
				for _, g := range geoids {
					assert.False(t, seen[g.String()], "expected one row for %s", g.String())
					seen[g.String()] = true
				}
			},
		},
		{
			// Sibling fields share a loader batch, and each still gets the
			// columns it selects, whichever field opens the batch.
			Name:  "sibling fields with different selections - dataset, layer and source",
			Query: `query($ids:[Int!]) { census_datasets(where:{name:"tiger2024"}) { whole: geographies(where:{layer:"tract", location:{geography_ids:$ids}}) { geoid geometry_area } clipped: geographies(where:{layer:"tract", location:{bbox:{min_lon:-122.30, min_lat:37.75, max_lon:-122.20, max_lat:37.85}}}) { geoid intersection_area } layers { name whole: geographies(where:{location:{geography_ids:$ids}}) { geoid geometry_area } clipped: geographies(where:{location:{bbox:{min_lon:-122.30, min_lat:37.75, max_lon:-122.20, max_lat:37.85}}}) { geoid intersection_area } } sources(where:{name:"tl_2024_06_tract.zip"}) { whole: geographies(where:{location:{geography_ids:$ids}}) { geoid geometry_area } clipped: geographies(where:{location:{bbox:{min_lon:-122.30, min_lat:37.75, max_lon:-122.20, max_lat:37.85}}}) { geoid intersection_area } } } }`,
			Vars:  hw{"ids": []int{ftvlTractId}},
			F: func(t *testing.T, jj string) {
				testSelectedFields(t, jj, map[string]string{
					"census_datasets.0.whole":                           "geometry_area",
					"census_datasets.0.clipped":                         "intersection_area",
					`census_datasets.0.layers.#(name=="tract").whole`:   "geometry_area",
					`census_datasets.0.layers.#(name=="tract").clipped`: "intersection_area",
					"census_datasets.0.sources.0.whole":                 "geometry_area",
					"census_datasets.0.sources.0.clipped":               "intersection_area",
				})
			},
		},
		{
			Name:  "sibling fields with different selections - stop",
			Query: `query { stops(where:{feed_onestop_id:"BA", stop_id:"FTVL"}) { tract: census_geographies(where:{layer:"tract", radius:100.0}) { geoid geometry_area } county: census_geographies(where:{layer:"county", radius:100.0}) { geoid intersection_area } } }`,
			Vars:  vars,
			F: func(t *testing.T, jj string) {
				testSelectedFields(t, jj, map[string]string{
					"stops.0.tract":  "geometry_area",
					"stops.0.county": "intersection_area",
				})
			},
		},
		// Stop buffer points, at BART stops whose own buffers the stop cases
		// search.
		{
			Name:     "stop_buffer points without keys",
			Query:    pointsQuery,
			Vars:     hw{"stop_buffer": hw{"points": []hw{pointAt("FTVL", nil)}, "radius": 100.0}},
			Selector: "census_datasets.0.geographies.#.geoid",
			// The FTVL stop's own tract, from its census_geographies.
			SelectExpect: []string{"1400000US06001406100"},
		},
		{
			Name:  "stop_buffer points keyed by id",
			Query: pointsQuery,
			Vars:  hw{"stop_buffer": hw{"points": []hw{pointAt("12TH", hw{"id": 12}), pointAt("19TH", hw{"id": 19})}, "radius": 300.0}},
			Sel: []testcaseSelector{
				{Selector: "census_datasets.0.geographies.#(match_id==12)#.geoid", Expect: tracts12th},
				{Selector: "census_datasets.0.geographies.#(match_id==19)#.geoid", Expect: tracts19th},
			},
		},
		{
			Name:  "stop_buffer points keyed by label",
			Query: pointsQuery,
			Vars:  hw{"stop_buffer": hw{"points": []hw{pointAt("12TH", hw{"label": "12th"}), pointAt("19TH", hw{"label": "19th"})}, "radius": 300.0}},
			Sel: []testcaseSelector{
				{Selector: `census_datasets.0.geographies.#(match_label=="12th")#.geoid`, Expect: tracts12th},
				{Selector: `census_datasets.0.geographies.#(match_label=="19th")#.geoid`, Expect: tracts19th},
			},
		},
		{
			// Points with the same key share one buffer, which reaches the
			// tracts of both stops.
			Name:  "stop_buffer points sharing a key",
			Query: pointsQuery,
			Vars:  hw{"stop_buffer": hw{"points": []hw{pointAt("12TH", hw{"id": 7}), pointAt("MCAR", hw{"id": 7})}, "radius": 300.0}},
			Sel: []testcaseSelector{
				{Selector: "census_datasets.0.geographies.#.geoid", Expect: slices.Concat(tracts12th, tractsMcar)},
				{Selector: "census_datasets.0.geographies.#.match_id", Expect: []string{"7", "7", "7", "7", "7", "7", "7"}},
			},
		},
		{
			// Stops share a buffer with the points that carry no key.
			Name:         "stop_buffer stops and points without keys",
			Query:        pointsQuery,
			Vars:         hw{"stop_buffer": hw{"stop_ids": []int{findActiveStopID(t, cfg, "BA", "12TH")}, "points": []hw{pointAt("MCAR", nil)}, "radius": 300.0}},
			Selector:     "census_datasets.0.geographies.#.geoid",
			SelectExpect: slices.Concat(tracts12th, tractsMcar),
		},
		{
			// One geography's rows for different keys come back in key order,
			// so a limited result is a prefix of the full one.
			Name:  "stop_buffer keyed results in a stable order",
			Query: `query($points:[BufferPoint!]) { census_datasets(where:{name:"tiger2024"}) { all: geographies(where:{layer:"tract", location:{stop_buffer:{points:$points, radius:300}}}) { geoid match_id } first: geographies(limit:6, where:{layer:"tract", location:{stop_buffer:{points:$points, radius:300}}}) { geoid match_id } } }`,
			Vars:  hw{"points": []hw{pointAt("19TH", hw{"id": 19}), pointAt("12TH", hw{"id": 12})}},
			F: func(t *testing.T, jj string) {
				rows := func(path string) []string {
					var ret []string
					for _, v := range gjson.Get(jj, path).Array() {
						ret = append(ret, v.Get("geoid").String()+" "+v.Get("match_id").String())
					}
					return ret
				}
				all := rows("census_datasets.0.all")
				require.Len(t, all, len(tracts12th)+len(tracts19th))
				assert.Equal(t, all[:6], rows("census_datasets.0.first"))
				// The tracts both stops reach come back for 12 before 19.
				for _, geoid := range tracts19th {
					assert.Less(t, slices.Index(all, geoid+" 12"), slices.Index(all, geoid+" 19"), "expected key 12 first for %s", geoid)
				}
			},
		},
		{
			// A buffer without points is empty, so it matches nothing, even
			// beside a bbox that matches tracts on its own. So does one whose
			// stops the caller can't see.
			Name:  "stop_buffer without stops or points",
			Query: `query($bbox:BoundingBox) { census_datasets(where:{name:"tiger2024"}) { area: geographies(where:{layer:"tract", location:{bbox:$bbox}}) { geoid } points: geographies(where:{layer:"tract", location:{bbox:$bbox, stop_buffer:{points:[], radius:100}}}) { geoid } stops: geographies(where:{layer:"tract", location:{bbox:$bbox, stop_buffer:{stop_ids:[], radius:100}}}) { geoid } unknown: geographies(where:{layer:"tract", location:{bbox:$bbox, stop_buffer:{stop_ids:[-1], radius:100}}}) { geoid } zero: geographies(where:{layer:"tract", location:{bbox:$bbox, stop_buffer:{points:[], radius:0}}}) { geoid } alone: geographies(where:{layer:"tract", location:{stop_buffer:{points:[], radius:100}}}) { geoid } } }`,
			Vars:  hw{"bbox": oaklandBbox},
			F: func(t *testing.T, jj string) {
				assert.NotEmpty(t, gjson.Get(jj, "census_datasets.0.area").Array(), "expected tracts in the bbox alone")
				for _, alias := range []string{"points", "stops", "unknown", "zero", "alone"} {
					assert.Empty(t, gjson.Get(jj, "census_datasets.0."+alias).Array(), "expected no tracts for the empty buffer %q", alias)
				}
			},
		},
		{
			// With exclude, an empty buffer subtracts nothing.
			Name:  "stop_buffer exclude without stops or points",
			Query: `query($bbox:BoundingBox) { census_datasets(where:{name:"tiger2024"}) { area: geographies(limit:1000, where:{layer:"tract", location:{bbox:$bbox}}) { geoid intersection_area } points: geographies(limit:1000, where:{layer:"tract", location:{bbox:$bbox, stop_buffer:{points:[], radius:100, exclude:true}}}) { geoid intersection_area } unknown: geographies(limit:1000, where:{layer:"tract", location:{bbox:$bbox, stop_buffer:{stop_ids:[-1], radius:100, exclude:true}}}) { geoid intersection_area } } }`,
			Vars:  hw{"bbox": oaklandBbox},
			F: func(t *testing.T, jj string) {
				area := intersectionAreas(jj, "census_datasets.0.area")
				require.NotEmpty(t, area, "expected tracts in the bbox alone")
				for _, alias := range []string{"points", "unknown"} {
					got := intersectionAreas(jj, "census_datasets.0."+alias)
					assert.ElementsMatch(t, slices.Collect(maps.Keys(area)), slices.Collect(maps.Keys(got)), "expected the whole bbox for %q", alias)
					for geoid, a := range area {
						assert.InDelta(t, a, got[geoid], 1.0, "expected the whole overlap of %s for %q", geoid, alias)
					}
				}
			},
		},
		{
			// Exclude subtracts every buffer, whatever its points' keys: keyed
			// points exclude what the same points without keys do, and the part
			// outside them belongs to no key.
			Name:  "stop_buffer exclude with keyed points",
			Query: `query($bbox:BoundingBox, $keyed:[BufferPoint!], $plain:[BufferPoint!]) { census_datasets(where:{name:"tiger2024"}) { area: geographies(limit:1000, where:{layer:"tract", location:{bbox:$bbox}}) { geoid } keyed: geographies(limit:1000, where:{layer:"tract", location:{bbox:$bbox, stop_buffer:{points:$keyed, radius:1600, exclude:true}}}) { geoid intersection_area match_id match_label } plain: geographies(limit:1000, where:{layer:"tract", location:{bbox:$bbox, stop_buffer:{points:$plain, radius:1600, exclude:true}}}) { geoid intersection_area } } }`,
			Vars: hw{
				"bbox":  oaklandBbox,
				"keyed": []hw{pointAt("12TH", hw{"id": 1, "label": "12th"}), pointAt("MCAR", hw{"id": 2, "label": "mcar"})},
				"plain": []hw{pointAt("12TH", nil), pointAt("MCAR", nil)},
			},
			F: func(t *testing.T, jj string) {
				plain := intersectionAreas(jj, "census_datasets.0.plain")
				require.NotEmpty(t, plain, "expected tracts outside the buffers")
				// Tracts wholly inside the buffers are left out.
				assert.Less(t, len(plain), len(gjson.Get(jj, "census_datasets.0.area").Array()), "expected some tracts wholly inside the buffers")
				keyed := gjson.Get(jj, "census_datasets.0.keyed").Array()
				assert.Len(t, keyed, len(plain), "expected each tract once")
				for _, v := range keyed {
					geoid := v.Get("geoid").String()
					a, ok := plain[geoid]
					assert.True(t, ok, "expected %s outside the buffers", geoid)
					assert.InDelta(t, a, v.Get("intersection_area").Float(), 1.0, "expected the same area outside the buffers for %s", geoid)
					assert.Equal(t, gjson.Null, v.Get("match_id").Type, "expected no match_id for %s", geoid)
					assert.Equal(t, gjson.Null, v.Get("match_label").Type, "expected no match_label for %s", geoid)
				}
			},
		},
		{
			Name:                "stop_buffer point latitude out of range",
			Query:               pointsQuery,
			Vars:                hw{"stop_buffer": hw{"points": []hw{{"lon": 0.0, "lat": 100.0}}, "radius": 100.0}},
			ExpectErrorContains: "latitude",
		},
		{
			Name:                "stop_buffer point buffer across 180",
			Query:               pointsQuery,
			Vars:                hw{"stop_buffer": hw{"points": []hw{{"lon": 179.999, "lat": 51.9}}, "radius": 1000.0}},
			ExpectErrorContains: "antimeridian",
		},
		// Entities, and entities without stops
		{
			// A route with no stops has no buffer, so it matches no
			// geographies rather than every geography in the layer, while a
			// route with stops matches the tracts around them.
			Name:  "route geographies for a route without stops",
			Query: `query { bart: routes(where:{feed_onestop_id:"BA", route_id:"01"}) { route_id census_geographies(where:{layer:"tract", radius:100.0}) { geoid } } flex: routes(where:{feed_onestop_id:"ctran-flex", route_id:"0553af3e-53b8-4f98-ba47-0fc03d2404de"}) { route_id census_geographies(where:{layer:"tract", radius:100.0}) { geoid } } }`,
			Vars:  vars,
			F: func(t *testing.T, jj string) {
				assert.NotEmpty(t, gjson.Get(jj, "bart.0.census_geographies").Array(), "expected tracts around a route's stops")
				assert.Equal(t, []string{"0553af3e-53b8-4f98-ba47-0fc03d2404de"}, gqlcase.Strings(gjson.Get(jj, "flex.#.route_id").Array()))
				assert.Empty(t, gjson.Get(jj, "flex.0.census_geographies").Array(), "expected no tracts for a route without stops")
			},
		},
		{
			// An agency repeated in a loader batch, once under each of its
			// routes, gets each geography once.
			Name:  "agency geographies under each of its routes",
			Query: `query { routes(where:{feed_onestop_id:"BA"}) { route_id agency { census_geographies(where:{layer:"county", radius:100.0}) { geoid } } } }`,
			Vars:  vars,
			F: func(t *testing.T, jj string) {
				routes := gjson.Get(jj, "routes").Array()
				require.Greater(t, len(routes), 1, "expected several routes of one agency")
				for _, route := range routes {
					geoids := gqlcase.Strings(route.Get("agency.census_geographies.#.geoid").Array())
					assert.Contains(t, geoids, "0500000US06001", "expected Alameda County under route %s", route.Get("route_id").String())
					assert.Len(t, geoids, len(slices.Compact(slices.Sorted(slices.Values(geoids)))), "expected each county once under route %s", route.Get("route_id").String())
				}
			},
		},
		{
			Name:  "agency geographies for an agency without stops",
			Query: `query { agencies(where:{feed_onestop_id:"ctran-flex", agency_id:"a8b6ef46-7d4d-45f8-8200-cf4f5ce9d5a6"}) { agency_id census_geographies(where:{layer:"tract", radius:100.0}) { geoid } } }`,
			Vars:  vars,
			Sel: []testcaseSelector{
				{Selector: "agencies.#.agency_id", Expect: []string{"a8b6ef46-7d4d-45f8-8200-cf4f5ce9d5a6"}},
				{Selector: "agencies.0.census_geographies.#.geoid", Expect: []string{}},
			},
		},
	}
	return testcases
}

func censusResolverDatasetValuesRelayTestcases(t testing.TB, cfg model.Config) []testcase {
	vars := hw{}
	testcases := []testcase{
		// Census dataset values tests
		{
			Name:              "census_datasets values_relay basic query",
			Query:             `query { census_datasets(where:{name:"acsdt5y2022"}) { values_relay(first:10) { edges { node { geoid dataset_name source_name values } } pageInfo { hasNextPage endCursor } } } }`,
			Vars:              vars,
			SelectExpectCount: 10,
			Selector:          "census_datasets.0.values_relay.edges.#.node.geoid",
		},
		{
			Name:              "census_datasets values_relay filter by table",
			Query:             `query { census_datasets(where:{name:"acsdt5y2022"}) { values_relay(first:50, where:{table:"b01001"}) { edges { node { geoid dataset_name values table { table_name } } } pageInfo { hasNextPage } } } }`,
			Vars:              vars,
			Selector:          "census_datasets.0.values_relay.edges.#.node.table.table_name",
			SelectExpectCount: 50,
			F: func(t *testing.T, jj string) {
				tables := gjson.Get(jj, "census_datasets.0.values_relay.edges.#.node.table.table_name").Array()
				for _, tbl := range tables {
					assert.Equal(t, "b01001", tbl.String(), "all results should be from b01001 table")
				}
			},
		},
		{
			Name:   "census_datasets values_relay filter by exact geoid - county",
			Query:  `query { census_datasets(where:{name:"acsdt5y2022"}) { values_relay(where:{table:"b01001", geoid:"0500000US06001"}) { edges { node { geoid dataset_name source_name values } } pageInfo { hasNextPage } } } }`,
			Vars:   vars,
			Expect: `{"census_datasets":[{"values_relay":{"edges":[{"node":{"dataset_name":"acsdt5y2022","geoid":"0500000US06001","source_name":"acsdt5y2022-b01001.dat","values":{"b01001_001":1663823,"b01001_002":826561,"b01001_003":45925,"b01001_004":47576,"b01001_005":48382,"b01001_006":28544,"b01001_007":20330,"b01001_008":10059,"b01001_009":9868,"b01001_010":28353,"b01001_011":62380,"b01001_012":72338,"b01001_013":69473,"b01001_014":62112,"b01001_015":57592,"b01001_016":55360,"b01001_017":52792,"b01001_018":20592,"b01001_019":27469,"b01001_020":16861,"b01001_021":19794,"b01001_022":30165,"b01001_023":17775,"b01001_024":12014,"b01001_025":10807,"b01001_026":837262,"b01001_027":44062,"b01001_028":44832,"b01001_029":46225,"b01001_030":27281,"b01001_031":20424,"b01001_032":9802,"b01001_033":10241,"b01001_034":28031,"b01001_035":61402,"b01001_036":70642,"b01001_037":67277,"b01001_038":59739,"b01001_039":55980,"b01001_040":53250,"b01001_041":53257,"b01001_042":21514,"b01001_043":27480,"b01001_044":17165,"b01001_045":23991,"b01001_046":35310,"b01001_047":23707,"b01001_048":15582,"b01001_049":20068}}}],"pageInfo":{"hasNextPage":false}}}]}`,
		},
		{
			Name:   "census_datasets values_relay filter by exact geoid - tract",
			Query:  `query { census_datasets(where:{name:"acsdt5y2022"}) { values_relay(where:{table:"b01001", geoid:"1400000US06001403000"}) { edges { node { geoid dataset_name source_name values } } pageInfo { hasNextPage } } } }`,
			Vars:   vars,
			Expect: `{"census_datasets":[{"values_relay":{"edges":[{"node":{"dataset_name":"acsdt5y2022","geoid":"1400000US06001403000","source_name":"acsdt5y2022-b01001.dat","values":{"b01001_001":2897,"b01001_002":1241,"b01001_003":8,"b01001_004":0,"b01001_005":17,"b01001_006":22,"b01001_007":3,"b01001_008":0,"b01001_009":17,"b01001_010":25,"b01001_011":108,"b01001_012":142,"b01001_013":89,"b01001_014":154,"b01001_015":87,"b01001_016":39,"b01001_017":53,"b01001_018":14,"b01001_019":77,"b01001_020":22,"b01001_021":30,"b01001_022":89,"b01001_023":81,"b01001_024":37,"b01001_025":127,"b01001_026":1656,"b01001_027":45,"b01001_028":65,"b01001_029":22,"b01001_030":13,"b01001_031":32,"b01001_032":0,"b01001_033":4,"b01001_034":13,"b01001_035":146,"b01001_036":208,"b01001_037":57,"b01001_038":66,"b01001_039":37,"b01001_040":130,"b01001_041":67,"b01001_042":34,"b01001_043":10,"b01001_044":110,"b01001_045":44,"b01001_046":68,"b01001_047":159,"b01001_048":164,"b01001_049":162}}}],"pageInfo":{"hasNextPage":false}}}]}`,
		},
		{
			Name:         "census_datasets values_relay filter by geoid_prefix - tract prefix",
			Query:        `query { census_datasets(where:{name:"acsdt5y2022"}) { values_relay(first:20, where:{table:"b01001", geoid_prefix:"1400000US0600140"}) { edges { node { geoid dataset_name values } } pageInfo { hasNextPage endCursor } } } }`,
			Vars:         vars,
			Selector:     "census_datasets.0.values_relay.edges.#.node.geoid",
			SelectExpect: []string{"1400000US06001400100", "1400000US06001400200", "1400000US06001400300", "1400000US06001400400", "1400000US06001400500", "1400000US06001400600", "1400000US06001400700", "1400000US06001400800", "1400000US06001400900", "1400000US06001401000", "1400000US06001401100", "1400000US06001401200", "1400000US06001401300", "1400000US06001401400", "1400000US06001401500", "1400000US06001401600", "1400000US06001401700", "1400000US06001401800", "1400000US06001402200", "1400000US06001402400"},
		},
		{
			Name:              "census_datasets values_relay filter by geoid_prefix - county prefix",
			Query:             `query { census_datasets(where:{name:"acsdt5y2022"}) { values_relay(first:10, where:{table:"b01001", geoid_prefix:"0500000US"}) { edges { node { geoid dataset_name values } } pageInfo { hasNextPage } } } }`,
			Vars:              vars,
			Selector:          "census_datasets.0.values_relay.edges.#.node.geoid",
			SelectExpectCount: 2,
			SelectExpect:      []string{"0500000US06001", "0500000US53033"},
		},
		{
			Name:   "census_datasets values_relay combined filters - table",
			Query:  `query { census_datasets(where:{name:"acsdt5y2022"}) { values_relay(first:5, where:{table:"b01001"}) { edges { node { geoid dataset_name values table { table_name } } } pageInfo { hasNextPage endCursor } } } }`,
			Vars:   vars,
			Expect: `{"census_datasets":[{"values_relay":{"edges":[{"node":{"dataset_name":"acsdt5y2022","geoid":"0500000US06001","table":{"table_name":"b01001"},"values":{"b01001_001":1663823,"b01001_002":826561,"b01001_003":45925,"b01001_004":47576,"b01001_005":48382,"b01001_006":28544,"b01001_007":20330,"b01001_008":10059,"b01001_009":9868,"b01001_010":28353,"b01001_011":62380,"b01001_012":72338,"b01001_013":69473,"b01001_014":62112,"b01001_015":57592,"b01001_016":55360,"b01001_017":52792,"b01001_018":20592,"b01001_019":27469,"b01001_020":16861,"b01001_021":19794,"b01001_022":30165,"b01001_023":17775,"b01001_024":12014,"b01001_025":10807,"b01001_026":837262,"b01001_027":44062,"b01001_028":44832,"b01001_029":46225,"b01001_030":27281,"b01001_031":20424,"b01001_032":9802,"b01001_033":10241,"b01001_034":28031,"b01001_035":61402,"b01001_036":70642,"b01001_037":67277,"b01001_038":59739,"b01001_039":55980,"b01001_040":53250,"b01001_041":53257,"b01001_042":21514,"b01001_043":27480,"b01001_044":17165,"b01001_045":23991,"b01001_046":35310,"b01001_047":23707,"b01001_048":15582,"b01001_049":20068}}},{"node":{"dataset_name":"acsdt5y2022","geoid":"0500000US53033","table":{"table_name":"b01001"},"values":{"b01001_001":2254371,"b01001_002":1143593,"b01001_003":62532,"b01001_004":64195,"b01001_005":63784,"b01001_006":37244,"b01001_007":25041,"b01001_008":12383,"b01001_009":11862,"b01001_010":45530,"b01001_011":104190,"b01001_012":111644,"b01001_013":98996,"b01001_014":84701,"b01001_015":77536,"b01001_016":74586,"b01001_017":68869,"b01001_018":26439,"b01001_019":36908,"b01001_020":21287,"b01001_021":29257,"b01001_022":36389,"b01001_023":22150,"b01001_024":13430,"b01001_025":14640,"b01001_026":1110778,"b01001_027":59182,"b01001_028":59675,"b01001_029":62983,"b01001_030":35726,"b01001_031":25271,"b01001_032":11745,"b01001_033":11781,"b01001_034":42801,"b01001_035":94191,"b01001_036":99489,"b01001_037":88009,"b01001_038":79800,"b01001_039":72650,"b01001_040":69551,"b01001_041":66704,"b01001_042":24989,"b01001_043":37329,"b01001_044":21832,"b01001_045":30582,"b01001_046":44213,"b01001_047":27777,"b01001_048":18830,"b01001_049":25668}}},{"node":{"dataset_name":"acsdt5y2022","geoid":"1400000US06001400100","table":{"table_name":"b01001"},"values":{"b01001_001":3269,"b01001_002":1621,"b01001_003":72,"b01001_004":105,"b01001_005":167,"b01001_006":28,"b01001_007":0,"b01001_008":0,"b01001_009":0,"b01001_010":31,"b01001_011":40,"b01001_012":116,"b01001_013":30,"b01001_014":70,"b01001_015":85,"b01001_016":201,"b01001_017":185,"b01001_018":91,"b01001_019":37,"b01001_020":19,"b01001_021":76,"b01001_022":114,"b01001_023":56,"b01001_024":28,"b01001_025":70,"b01001_026":1648,"b01001_027":61,"b01001_028":135,"b01001_029":59,"b01001_030":34,"b01001_031":10,"b01001_032":0,"b01001_033":24,"b01001_034":21,"b01001_035":43,"b01001_036":69,"b01001_037":146,"b01001_038":83,"b01001_039":88,"b01001_040":184,"b01001_041":118,"b01001_042":0,"b01001_043":52,"b01001_044":56,"b01001_045":98,"b01001_046":88,"b01001_047":74,"b01001_048":92,"b01001_049":113}}},{"node":{"dataset_name":"acsdt5y2022","geoid":"1400000US06001400200","table":{"table_name":"b01001"},"values":{"b01001_001":2147,"b01001_002":1075,"b01001_003":83,"b01001_004":35,"b01001_005":21,"b01001_006":20,"b01001_007":10,"b01001_008":4,"b01001_009":0,"b01001_010":12,"b01001_011":111,"b01001_012":108,"b01001_013":120,"b01001_014":54,"b01001_015":69,"b01001_016":70,"b01001_017":54,"b01001_018":10,"b01001_019":51,"b01001_020":19,"b01001_021":35,"b01001_022":95,"b01001_023":50,"b01001_024":21,"b01001_025":23,"b01001_026":1072,"b01001_027":86,"b01001_028":7,"b01001_029":59,"b01001_030":39,"b01001_031":11,"b01001_032":0,"b01001_033":0,"b01001_034":20,"b01001_035":108,"b01001_036":64,"b01001_037":118,"b01001_038":27,"b01001_039":87,"b01001_040":41,"b01001_041":42,"b01001_042":13,"b01001_043":40,"b01001_044":16,"b01001_045":35,"b01001_046":85,"b01001_047":116,"b01001_048":47,"b01001_049":11}}},{"node":{"dataset_name":"acsdt5y2022","geoid":"1400000US06001400300","table":{"table_name":"b01001"},"values":{"b01001_001":5619,"b01001_002":2801,"b01001_003":34,"b01001_004":206,"b01001_005":161,"b01001_006":149,"b01001_007":69,"b01001_008":0,"b01001_009":6,"b01001_010":27,"b01001_011":386,"b01001_012":348,"b01001_013":253,"b01001_014":154,"b01001_015":231,"b01001_016":171,"b01001_017":180,"b01001_018":46,"b01001_019":67,"b01001_020":0,"b01001_021":31,"b01001_022":120,"b01001_023":103,"b01001_024":28,"b01001_025":31,"b01001_026":2818,"b01001_027":93,"b01001_028":194,"b01001_029":75,"b01001_030":30,"b01001_031":30,"b01001_032":8,"b01001_033":23,"b01001_034":0,"b01001_035":400,"b01001_036":288,"b01001_037":192,"b01001_038":162,"b01001_039":248,"b01001_040":322,"b01001_041":46,"b01001_042":16,"b01001_043":88,"b01001_044":73,"b01001_045":65,"b01001_046":186,"b01001_047":107,"b01001_048":18,"b01001_049":154}}}],"pageInfo":{"endCursor":"MTQwMDAwMFVTMDYwMDE0MDAzMDAsOQ","hasNextPage":true}}}]}`,
		},
		{
			Name:   "census_datasets values_relay combined filters - geoid",
			Query:  `query { census_datasets(where:{name:"acsdt5y2022"}) { values_relay(where:{table:"b01001", geoid:"0500000US06001"}) { edges { node { geoid dataset_name source_name values } } pageInfo { hasNextPage } } } }`,
			Vars:   vars,
			Expect: `{"census_datasets":[{"values_relay":{"edges":[{"node":{"dataset_name":"acsdt5y2022","geoid":"0500000US06001","source_name":"acsdt5y2022-b01001.dat","values":{"b01001_001":1663823,"b01001_002":826561,"b01001_003":45925,"b01001_004":47576,"b01001_005":48382,"b01001_006":28544,"b01001_007":20330,"b01001_008":10059,"b01001_009":9868,"b01001_010":28353,"b01001_011":62380,"b01001_012":72338,"b01001_013":69473,"b01001_014":62112,"b01001_015":57592,"b01001_016":55360,"b01001_017":52792,"b01001_018":20592,"b01001_019":27469,"b01001_020":16861,"b01001_021":19794,"b01001_022":30165,"b01001_023":17775,"b01001_024":12014,"b01001_025":10807,"b01001_026":837262,"b01001_027":44062,"b01001_028":44832,"b01001_029":46225,"b01001_030":27281,"b01001_031":20424,"b01001_032":9802,"b01001_033":10241,"b01001_034":28031,"b01001_035":61402,"b01001_036":70642,"b01001_037":67277,"b01001_038":59739,"b01001_039":55980,"b01001_040":53250,"b01001_041":53257,"b01001_042":21514,"b01001_043":27480,"b01001_044":17165,"b01001_045":23991,"b01001_046":35310,"b01001_047":23707,"b01001_048":15582,"b01001_049":20068}}}],"pageInfo":{"hasNextPage":false}}}]}`,
		},
		{
			Name:              "census_datasets values_relay combined filters - table and geoid_prefix",
			Query:             `query { census_datasets(where:{name:"acsdt5y2022"}) { values_relay(first:10, where:{table:"b01001", geoid_prefix:"1400000US0600140"}) { edges { node { geoid dataset_name values table { table_name } } } pageInfo { hasNextPage endCursor } } } }`,
			Vars:              vars,
			Selector:          "census_datasets.0.values_relay.edges.#.node.geoid",
			SelectExpectCount: 10,
			F: func(t *testing.T, jj string) {
				tables := gjson.Get(jj, "census_datasets.0.values_relay.edges.#.node.table.table_name").Array()
				geoids := gjson.Get(jj, "census_datasets.0.values_relay.edges.#.node.geoid").Array()
				for _, tbl := range tables {
					assert.Equal(t, "b01001", tbl.String(), "all results should be from b01001 table")
				}
				for _, geoid := range geoids {
					assert.Contains(t, geoid.String(), "1400000US0600140", "all geoids should start with the prefix")
				}
			},
		},
		{
			Name:   "census_datasets values_relay combined filters - all filters",
			Query:  `query { census_datasets(where:{name:"acsdt5y2022"}) { values_relay(where:{table:"b01001", geoid:"1400000US06001403000"}) { edges { node { geoid dataset_name source_name values table { table_name } } } pageInfo { hasNextPage } } } }`,
			Vars:   vars,
			Expect: `{"census_datasets":[{"values_relay":{"edges":[{"node":{"dataset_name":"acsdt5y2022","geoid":"1400000US06001403000","source_name":"acsdt5y2022-b01001.dat","table":{"table_name":"b01001"},"values":{"b01001_001":2897,"b01001_002":1241,"b01001_003":8,"b01001_004":0,"b01001_005":17,"b01001_006":22,"b01001_007":3,"b01001_008":0,"b01001_009":17,"b01001_010":25,"b01001_011":108,"b01001_012":142,"b01001_013":89,"b01001_014":154,"b01001_015":87,"b01001_016":39,"b01001_017":53,"b01001_018":14,"b01001_019":77,"b01001_020":22,"b01001_021":30,"b01001_022":89,"b01001_023":81,"b01001_024":37,"b01001_025":127,"b01001_026":1656,"b01001_027":45,"b01001_028":65,"b01001_029":22,"b01001_030":13,"b01001_031":32,"b01001_032":0,"b01001_033":4,"b01001_034":13,"b01001_035":146,"b01001_036":208,"b01001_037":57,"b01001_038":66,"b01001_039":37,"b01001_040":130,"b01001_041":67,"b01001_042":34,"b01001_043":10,"b01001_044":110,"b01001_045":44,"b01001_046":68,"b01001_047":159,"b01001_048":164,"b01001_049":162}}}],"pageInfo":{"hasNextPage":false}}}]}`,
		},
		{
			Name:   "census_datasets values_relay no results with non-existent geoid",
			Query:  `query { census_datasets(where:{name:"acsdt5y2022"}) { values_relay(where:{geoid:"9999999999999"}) { edges { node { geoid dataset_name values } } pageInfo { hasNextPage } } } }`,
			Vars:   vars,
			Expect: `{"census_datasets":[{"values_relay":{"edges":[],"pageInfo":{"hasNextPage":false}}}]}`,
		},
		{
			Name:   "census_datasets values_relay no results with non-existent table",
			Query:  `query { census_datasets(where:{name:"acsdt5y2022"}) { values_relay(where:{table:"nonexistent"}) { edges { node { geoid dataset_name values } } pageInfo { hasNextPage } } } }`,
			Vars:   vars,
			Expect: `{"census_datasets":[{"values_relay":{"edges":[],"pageInfo":{"hasNextPage":false}}}]}`,
		},
		{
			Name:  "census_datasets values_relay pagination test",
			Query: `query { census_datasets(where:{name:"acsdt5y2022"}) { values_relay(first:5, where:{geoid_prefix:"1400000US0600140"}) { edges { node { geoid } cursor } pageInfo { hasNextPage endCursor } } } }`,
			Vars:  vars,
			F: func(t *testing.T, jj string) {
				hasNextPage := gjson.Get(jj, "census_datasets.0.values_relay.pageInfo.hasNextPage").Bool()
				endCursor := gjson.Get(jj, "census_datasets.0.values_relay.pageInfo.endCursor").String()
				assert.True(t, hasNextPage, "should have next page")
				assert.NotEmpty(t, endCursor, "should have end cursor")
				edges := gjson.Get(jj, "census_datasets.0.values_relay.edges").Array()
				assert.Equal(t, 5, len(edges), "should return 5 results")
			},
		},
	}
	return testcases
}

func censusResolverAntimeridianTestcases(t testing.TB, cfg model.Config) []testcase {
	q := `query($bbox:BoundingBox, $within:Polygon, $near:PointRadius) { census_datasets(where:{name:"tiger2024"}) { geographies(where:{layer:"tract", location:{bbox:$bbox, within:$within, near:$near}}) { geoid intersection_area } } }`
	testcases := []testcase{
		{Name: "bbox past 180", Query: q, Vars: hw{"bbox": hw{"min_lon": 178.0, "min_lat": 51.0, "max_lon": 182.0, "max_lat": 53.0}}, ExpectErrorContains: "antimeridian"},
		{Name: "bbox with min_lon east of max_lon", Query: q, Vars: hw{"bbox": hw{"min_lon": 170.0, "min_lat": 51.0, "max_lon": -170.0, "max_lat": 53.0}}, ExpectErrorContains: "antimeridian"},
		{Name: "within drawn across 180", Query: q, Vars: hw{"within": hw{"type": "Polygon", "coordinates": [][][]float64{{{179, 51}, {-179, 51}, {-179, 53}, {179, 53}, {179, 51}}}}}, ExpectErrorContains: "antimeridian"},
		{Name: "near circle across 180", Query: q, Vars: hw{"near": hw{"lon": 179.99, "lat": 51.9, "radius": 5000.0}}, ExpectErrorContains: "antimeridian"},
	}
	return testcases
}

func stopResolverCensusTestcases(t testing.TB, cfg model.Config) []testcase {
	geographyId := censusGeography(t, findCensusGeographies(t, cfg, "tract"), "1400000US06001402900").ID
	return []testcase{
		// census_geographies (per-stop buffer attribution)
		{
			Name:         "census_geographies tract by stop buffer",
			Query:        `query{stops(where:{feed_onestop_id:"BA", stop_id:"FTVL"}) { stop_id census_geographies(where:{layer:"tract", radius:100.0}) { geoid } } }`,
			Selector:     "stops.0.census_geographies.#.geoid",
			SelectExpect: []string{"1400000US06001406100"},
		},
		{
			Name:         "census_geographies county by stop buffer",
			Query:        `query{stops(where:{feed_onestop_id:"BA", stop_id:"MCAR"}) { stop_id census_geographies(where:{layer:"county", radius:1000.0}) { geoid } } }`,
			Selector:     "stops.0.census_geographies.#.geoid",
			SelectExpect: []string{"0500000US06001"},
		},
		{
			// Two stops in one loader batch each get their own geographies,
			// including the tracts both buffers share.
			Name: "census_geographies per-stop attribution across batch",
			Query: `query{
				s12: stops(where:{feed_onestop_id:"BA", stop_id:"12TH"}) { stop_id census_geographies(where:{layer:"tract", radius:300.0}) { geoid } }
				s19: stops(where:{feed_onestop_id:"BA", stop_id:"19TH"}) { stop_id census_geographies(where:{layer:"tract", radius:300.0}) { geoid } }
			}`,
			Sel: []testcaseSelector{
				{
					Selector: "s12.0.census_geographies.#.geoid",
					Expect:   []string{"1400000US06001402801", "1400000US06001402802", "1400000US06001402900", "1400000US06001403000", "1400000US06001403100"},
				},
				{
					Selector: "s19.0.census_geographies.#.geoid",
					Expect:   []string{"1400000US06001402801", "1400000US06001402900"},
				},
			},
		},
		{
			// One search serves every stop in a loader batch, and each stop
			// still gets every tract within the radius, up to the field's
			// limit. The counts are each stop's tracts within 1,600 m.
			Name:  "census_geographies for every stop in a batch",
			Query: `query{stops(where:{feed_onestop_id:"BA", location_type:0}) { stop_id census_geographies(where:{layer:"tract", radius:1600.0}) { geoid } } }`,
			F: func(t *testing.T, jj string) {
				counts := map[string]int{}
				for _, stop := range gjson.Get(jj, "stops").Array() {
					counts[stop.Get("stop_id").String()] = len(stop.Get("census_geographies").Array())
				}
				require.Greater(t, len(counts), 40, "expected BART's stations in one batch")
				assert.Equal(t, 16, counts["FTVL"])
				assert.Equal(t, 20, counts["MCAR"])
				assert.Equal(t, 30, counts["12TH"])
			},
		},
		{
			Name:         "census_geographies match_id is the stop's id",
			Query:        `query{stops(where:{feed_onestop_id:"BA", stop_id:"FTVL"}) { stop_id census_geographies(where:{layer:"tract", radius:100.0}) { geoid match_id } } }`,
			Selector:     "stops.0.census_geographies.#.match_id",
			SelectExpect: []string{strconv.Itoa(findActiveStopID(t, cfg, "BA", "FTVL"))},
		},
		// within geography ids
		{
			Name:         "where within geography ids 1",
			Query:        `query($geographyIds:[Int!]){stops(where:{location:{geography_ids:$geographyIds}}){id stop_id}}`,
			Selector:     "stops.#.stop_id",
			Vars:         hw{"geographyIds": []int{geographyId}},
			SelectExpect: []string{"19TH", "19TH_N"},
		},
	}
}

func routeResolverStopBufferTestcases(t testing.TB, cfg model.Config) []testcase {
	vars := hw{"route_id": "03"}
	return []testcase{
		{
			Name:         "route_stop_buffer stop_points 10m",
			Query:        `query($route_id: String!) { routes(where:{route_id:$route_id}) {route_stop_buffer(radius: 100.0) {stop_points	stop_buffer	stop_convexhull}}}`,
			Vars:         vars,
			Selector:     "routes.0.route_stop_buffer.stop_points.type",
			SelectExpect: []string{"MultiPoint"},
		},
		{
			Name:         "route_stop_buffer stop_buffer 10m",
			Query:        `query($route_id: String!) { routes(where:{route_id:$route_id}) {route_stop_buffer(radius: 100.0) {stop_points	stop_buffer	stop_convexhull}}}`,
			Vars:         vars,
			Selector:     "routes.0.route_stop_buffer.stop_buffer.type",
			SelectExpect: []string{"MultiPolygon"},
		},
		{
			Name:         "route_stop_buffer stop_convexhull 10m",
			Query:        `query($route_id: String!) { routes(where:{route_id:$route_id}) {route_stop_buffer(radius: 100.0) {stop_points	stop_buffer	stop_convexhull}}}`,
			Vars:         vars,
			Selector:     "routes.0.route_stop_buffer.stop_convexhull.type",
			SelectExpect: []string{"Polygon"},
		},
		{
			// Two stops have a buffer but no polygon hull.
			Name:  "route_stop_buffer for a route with two stops",
			Query: `query { routes(where:{feed_onestop_id:"BA", route_id:"19"}) { route_stop_buffer(radius: 400.0) { stop_points stop_buffer stop_convexhull } } }`,
			F: func(t *testing.T, jj string) {
				assert.Equal(t, "MultiPoint", gjson.Get(jj, "routes.0.route_stop_buffer.stop_points.type").String())
				assert.Len(t, gjson.Get(jj, "routes.0.route_stop_buffer.stop_points.coordinates").Array(), 2, "expected the route's two stops")
				assert.Equal(t, "MultiPolygon", gjson.Get(jj, "routes.0.route_stop_buffer.stop_buffer.type").String())
				assert.Equal(t, gjson.Null, gjson.Get(jj, "routes.0.route_stop_buffer.stop_convexhull").Type, "expected no hull")
			},
		},
	}
}

// intersectionAreas returns the intersection_area of each geography at path in
// a response, by geoid.
func intersectionAreas(jj string, path string) map[string]float64 {
	ret := map[string]float64{}
	for _, v := range gjson.Get(jj, path).Array() {
		ret[v.Get("geoid").String()] = v.Get("intersection_area").Float()
	}
	return ret
}

// testStopBufferSplit checks that a response's `inside` and `outside`
// stop-buffer searches split its `area` search between them.
func testStopBufferSplit(t *testing.T, jj string) {
	area := intersectionAreas(jj, "census_datasets.0.area")
	inside := intersectionAreas(jj, "census_datasets.0.inside")
	outside := intersectionAreas(jj, "census_datasets.0.outside")
	split := 0
	for geoid, a := range area {
		assert.InDelta(t, a, inside[geoid]+outside[geoid], 1.0, "expected inside and outside to add up for %s", geoid)
		if inside[geoid] >= 1 && outside[geoid] >= 1 {
			split++
		}
	}
	// Tracts cut by a buffer edge have area on both sides, so the sum checks
	// the difference rather than either pass alone.
	assert.Positive(t, split, "expected tracts split by a buffer edge")
	for _, part := range []map[string]float64{inside, outside} {
		for geoid := range part {
			_, ok := area[geoid]
			assert.True(t, ok, "expected %s in the query area", geoid)
		}
	}
}

func testIntersectionArea(t *testing.T, a []gjson.Result, expectCount int, expectGeometryArea float64, expectIntersectionArea float64) {
	geometryAreas := map[string]float64{}
	intersectionArea := 0.0
	for _, v := range a {
		intersectionArea += v.Get("intersection_area").Float()
		geometryAreas[v.Get("geoid").String()] = v.Get("geometry_area").Float()
	}
	geometryArea := 0.0
	for _, v := range geometryAreas {
		geometryArea += v
	}
	assert.InDelta(t, expectIntersectionArea, intersectionArea, 1.0, "expected intersection area")
	assert.InDelta(t, expectGeometryArea, geometryArea, 1.0, "expected geometry area")
	assert.Equal(t, expectCount, len(a), "expected geographies returned")
	assert.Equal(t, len(geometryAreas), len(a), "expected one row per geography")
}

// testSelectedFields checks that every row at each path has a value for the
// field selected there.
func testSelectedFields(t *testing.T, jj string, fields map[string]string) {
	for path, field := range fields {
		rows := gjson.Get(jj, path).Array()
		assert.NotEmpty(t, rows, "expected rows at %s", path)
		nulls := 0
		for _, v := range rows {
			if v.Get(field).Type == gjson.Null {
				nulls++
			}
		}
		assert.Zero(t, nulls, "expected %s on every row at %s", field, path)
	}
}

// findCensusDataset returns the census dataset with this name.
func findCensusDataset(t testing.TB, cfg model.Config, name string) *model.CensusDataset {
	t.Helper()
	ctx := model.WithConfig(context.Background(), cfg)
	datasets, err := cfg.Finder.FindCensusDatasets(ctx, nil, nil, nil, &model.CensusDatasetFilter{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	needAtLeast(t, 1, "census datasets named "+name, datasets)
	return datasets[0]
}

// findCensusGeographies returns the tiger2024 geographies in a layer by geoid,
// with their geometries.
func findCensusGeographies(t testing.TB, cfg model.Config, layer string) map[string]*model.CensusGeography {
	t.Helper()
	ctx := model.WithConfig(context.Background(), cfg)
	dataset := findCensusDataset(t, cfg, "tiger2024")
	groups, err := cfg.Finder.CensusGeographiesByDatasetIDs(ctx, nil, &model.CensusDatasetGeographyFilter{Layer: &layer}, model.CensusGeographySelect{Geometry: true}, []int{dataset.ID})
	if err != nil {
		t.Fatal(err)
	}
	needAtLeast(t, 1, "groups of "+layer+" geographies", groups)
	ret := map[string]*model.CensusGeography{}
	for _, g := range groups[0] {
		if g.Geoid != nil {
			ret[*g.Geoid] = g
		}
	}
	return ret
}

// censusGeography returns the geography with a geoid.
func censusGeography(t testing.TB, geographies map[string]*model.CensusGeography, geoid string) *model.CensusGeography {
	t.Helper()
	g, ok := geographies[geoid]
	if !ok {
		t.Fatalf("no census geography %s", geoid)
	}
	return g
}

// firstPolygon returns the first polygon of a geography, as a Polygon query
// variable.
func firstPolygon(t testing.TB, g *model.CensusGeography) hw {
	t.Helper()
	if g.Geometry == nil || !g.Geometry.Valid || g.Geometry.Val.NumPolygons() == 0 {
		t.Fatalf("census geography %d has no polygon", g.ID)
	}
	data, err := geojson.Marshal(g.Geometry.Val.Polygon(0))
	if err != nil {
		t.Fatal(err)
	}
	return decodeGeojson(t, string(data))
}
