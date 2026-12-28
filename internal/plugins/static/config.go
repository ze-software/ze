// Design: docs/architecture/static-routes.md -- config parsing
// Related: instance.go -- parseInstanceStaticRoutes, the routes of a network instance

package static

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/routingtable"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var errRouteMissingPrefix = errors.New("route missing prefix")

// maxNetlinkInt is the largest value this build can carry in one of the
// netlink library int-typed route fields (netlink.Route.Table, .Priority).
// The encoder emits RTA_TABLE only when Table > 0 and RTA_PRIORITY only when
// Priority > 0 (vendor/github.com/vishvananda/netlink/route_linux.go:1058,1069),
// so on a 32-bit build a uint32 above MaxInt32 turns negative and the attribute
// is dropped without an error: the route lands in RT_TABLE_MAIN (the RtMsg
// default, nl/route_linux.go:16) at the kernel's default metric instead of
// where the operator put it. On the 64-bit targets Ze ships this bound is above
// every uint32 and never bites.
const maxNetlinkInt = uint64(math.MaxInt)

// validateRouteMetric rejects a metric this build cannot program without
// truncation. maxEncodable is a parameter, not the constant, so the 32-bit
// rejection stays testable on a 64-bit host where it can never be hit.
func validateRouteMetric(metric uint32, maxEncodable uint64) error {
	if uint64(metric) > maxEncodable {
		return fmt.Errorf("metric: value %d exceeds %d, the largest this build can program through netlink", metric, maxEncodable)
	}
	return nil
}

// routeScope is the place in the config of one route list, and with it the table its
// routes go to. The zero scope is the main table.
type routeScope struct {
	table           uint32
	tableName       string
	networkInstance string
}

// admitsLocal reports whether the place accepts the action `local`, which only a
// named routing table does.
func (s routeScope) admitsLocal() bool {
	if s.table == 0 {
		return false
	}
	return s.networkInstance == ""
}

// admitsNextTable reports whether the place accepts the action `next-table`, which
// is valid in the default table and in network instances, and refused in named
// routing tables.
func (s routeScope) admitsNextTable() bool {
	if s.table == 0 {
		return true
	}
	return s.networkInstance != ""
}

// parseStaticConfig parses the top-level `static` config JSON (map format from
// Tree.ToPluginMap). The tree shape is:
//
//	{"static": {"table": {"default": {"route": {"<prefix>": {...}}}}}}
//
// Only the built-in "default" table (table 0) is accepted under top-level
// static; named-table static routes live inside `routing { table <name> { static { ... } } }`
// and are parsed by parseRoutingTableStaticRoutes.
func parseStaticConfig(jsonData string) ([]staticRoute, error) {
	var data map[string]any
	if err := json.Unmarshal([]byte(jsonData), &data); err != nil {
		return nil, fmt.Errorf("unmarshal static config: %w", err)
	}

	staticTree, ok := data[pluginName].(map[string]any)
	if !ok {
		return nil, nil
	}

	tableMap, ok := staticTree["table"].(map[string]any)
	if !ok {
		return nil, nil
	}

	var routes []staticRoute
	for _, tableName := range slices.Sorted(maps.Keys(tableMap)) {
		if tableName != "" {
			if tableName != routingtable.MainTableName {
				return nil, nonDefaultStaticTableError(tableName)
			}
		}

		tableTree, ok := tableMap[tableName].(map[string]any)
		if !ok {
			continue
		}

		routeMap, ok := tableTree["route"].(map[string]any)
		if !ok {
			continue
		}

		parsed, err := parseRouteMap(routeMap, routeScope{})
		if err != nil {
			return nil, err
		}
		routes = append(routes, parsed...)
	}

	return routes, nil
}

// parseRoutingTableStaticRoutes parses static routes nested inside
// `routing { table <name> { static { route ... } } }` entries from the
// delivered `routing` config section. The tree shape is:
//
//	{"routing": {"table": {"<name>": {"id": <number>, "static": {"route": {"<prefix>": {...}}}}}}}
//
// Table names are resolved against reg (built from the same candidate routing
// section). Routing tables without a nested `static` container and sibling keys
// such as `rule` are skipped cleanly.
func parseRoutingTableStaticRoutes(jsonData string, reg *routingtable.Registry) ([]staticRoute, error) {
	var data map[string]any
	if err := json.Unmarshal([]byte(jsonData), &data); err != nil {
		return nil, fmt.Errorf("unmarshal routing static routes: %w", err)
	}

	raw, exists := data[routingtable.ConfigRoot]
	// refuse-by-default: guards verifyStaticSections -- an empty {} section is how a deleted routing root arrives, holding zero routes.
	if !exists {
		return nil, nil
	}
	routingTree, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("routing section has unexpected type %T, want object", raw)
	}

	rawTables, hasTables := routingTree[routingtable.TableListKey]
	// refuse-by-default: guards verifyStaticSections -- a routing section without a table list (for example rule-only or empty) holds zero static routes.
	if !hasTables {
		return nil, nil
	}
	tableTree, ok := rawTables.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("routing table section has unexpected type %T, want object", rawTables)
	}

	var routes []staticRoute
	for _, entry := range configvalue.ListEntries(tableTree) {
		staticMap, hasStatic := entry.Fields[pluginName].(map[string]any)
		if !hasStatic {
			continue
		}

		routeMap, hasRoutes := staticMap["route"].(map[string]any)
		if !hasRoutes {
			continue
		}

		tableID, err := reg.Resolve(entry.Key)
		if err != nil {
			return nil, fmt.Errorf("routing table %q static routes: %w", entry.Key, err)
		}

		tableName := ""
		if tableID != 0 {
			tableName = entry.Key
		}

		parsed, err := parseRouteMap(routeMap, routeScope{table: tableID, tableName: tableName})
		if err != nil {
			return nil, err
		}
		routes = append(routes, parsed...)
	}

	return routes, nil
}

func parseRouteMap(routeMap map[string]any, scope routeScope) ([]staticRoute, error) {
	routes := make([]staticRoute, 0, len(routeMap))
	for _, prefixStr := range slices.Sorted(maps.Keys(routeMap)) {
		routeTree, ok := routeMap[prefixStr].(map[string]any)
		if !ok {
			continue
		}

		r, err := parseRoute(prefixStr, routeTree, scope)
		if err != nil {
			return nil, err
		}
		r.Table = scope.table
		r.TableName = scope.tableName
		r.NetworkInstance = scope.networkInstance
		routes = append(routes, r)
	}
	return routes, nil
}

func parseRoute(prefixStr string, entry map[string]any, scope routeScope) (staticRoute, error) {
	var r staticRoute

	if prefixStr == "" {
		return r, errRouteMissingPrefix
	}
	pfx, err := netip.ParsePrefix(prefixStr)
	if err != nil {
		return r, fmt.Errorf("invalid prefix %q: %w", prefixStr, err)
	}
	r.Prefix = pfx.Masked()

	r.Description, _ = entry["description"].(string)

	metric, err := mapUint32(entry, "metric")
	if err != nil {
		return r, fmt.Errorf("route %s: %w", prefixStr, err)
	}
	if err := validateRouteMetric(metric, maxNetlinkInt); err != nil {
		return r, fmt.Errorf("route %s: %w", prefixStr, err)
	}
	r.Metric = metric

	tag, err := mapUint32(entry, "tag")
	if err != nil {
		return r, fmt.Errorf("route %s: %w", prefixStr, err)
	}
	r.Tag = tag
	if value, named := entry["tag"]; named {
		// mapUint32 answers 0 for a value it cannot read; a tag that is not a
		// number must not reach a Loc-RIB filter as tag 0.
		if _, parsed := cfgFloat(value); !parsed {
			return r, fmt.Errorf("route %s: tag %v is not a number from 0 to 4294967295", prefixStr, value)
		}
		r.HasTag = true
	}

	if err := parseRouteDistance(entry, &r); err != nil {
		return r, fmt.Errorf("route %s: %w", prefixStr, err)
	}

	if _, ok := entry["blackhole"]; ok {
		r.Action = actionBlackhole
		return r, nil
	}
	if _, ok := entry["reject"]; ok {
		r.Action = actionReject
		return r, nil
	}
	if localVal, ok := entry["local"]; ok {
		if !scope.admitsLocal() {
			return r, localOutsideRoutingTableError(prefixStr, scope)
		}
		localMap, ok := localVal.(map[string]any)
		if !ok {
			return r, fmt.Errorf("route %s: local must be a container with interface", prefixStr)
		}
		ifName, _ := localMap["interface"].(string)
		ifName = strings.TrimSpace(ifName)
		if ifName == "" {
			return r, fmt.Errorf("route %s: local action requires non-empty interface", prefixStr)
		}
		r.Action = actionLocal
		r.LocalInterface = ifName
		return r, nil
	}
	if rawNextTable, ok := entry["next-table"]; ok {
		if !scope.admitsNextTable() {
			return r, nextTableInRoutingTableError(prefixStr, scope)
		}
		target, valid := rawNextTable.(string)
		if !valid {
			return r, fmt.Errorf("route %s: next-table must be a network instance name, got %T", prefixStr, rawNextTable)
		}
		target = strings.TrimSpace(target)
		if target == "" {
			return r, fmt.Errorf("route %s: next-table requires a non-empty network instance name", prefixStr)
		}
		r.Action = actionNextTable
		r.NextTable = target
		return r, nil
	}

	nextMap, _ := entry["next"].(map[string]any)
	if len(nextMap) == 0 {
		if !scope.admitsLocal() {
			return r, fmt.Errorf("route %s: must have next, next-table, blackhole, or reject", prefixStr)
		}
		return r, fmt.Errorf("route %s: must have next, blackhole, reject, or local", prefixStr)
	}

	r.Action = actionForward

	hopMap, _ := nextMap["hop"].(map[string]any)
	for addr, nhValue := range hopMap {
		nhTree, ok := nhValue.(map[string]any)
		if !ok {
			nhTree = map[string]any{}
		}
		nh, err := parseNextHop(addr, nhTree)
		if err != nil {
			return r, fmt.Errorf("route %s: %w", prefixStr, err)
		}
		r.NextHops = append(r.NextHops, nh)
	}

	ifMap, _ := nextMap["interface"].(map[string]any)
	for ifName, ifValue := range ifMap {
		ifTree, ok := ifValue.(map[string]any)
		if !ok {
			ifTree = map[string]any{}
		}
		nh, err := parseInterfaceNextHop(ifName, ifTree)
		if err != nil {
			return r, fmt.Errorf("route %s: %w", prefixStr, err)
		}
		r.NextHops = append(r.NextHops, nh)
	}

	if len(r.NextHops) == 0 {
		return r, fmt.Errorf("route %s: no valid next-hops", prefixStr)
	}
	// The two loops above walk YANG lists delivered as maps, so their iteration
	// order differs between applies. Sorting makes the parsed set stable, which
	// the Loc-RIB Path depends on: its first next-hop is the route's own and the
	// rest are its equal-cost group, so an unsorted set would rewrite the Path
	// and re-program the kernel on every apply that changed nothing.
	r.NextHops = sortedNextHops(r.NextHops)

	return r, nil
}

func parseNextHop(addrStr string, entry map[string]any) (nextHop, error) {
	var nh nextHop

	if addrStr == "" {
		return nh, errors.New("next-hop missing address")
	}
	addr, err := netip.ParseAddr(addrStr)
	if err != nil {
		return nh, fmt.Errorf("invalid next-hop address %q: %w", addrStr, err)
	}
	nh.Address = addr

	nh.Interface, _ = entry["interface"].(string)
	bfdEnabled, bfdProfile, err := parseNextHopBFD(entry["bfd"], addrStr)
	if err != nil {
		return nh, err
	}
	nh.BFDEnabled = bfdEnabled
	nh.BFDProfile = bfdProfile

	w, err := mapUint32(entry, "weight")
	if err != nil {
		return nh, err
	}
	switch {
	case w == 0:
		nh.Weight = 1
	case w > 65535:
		return nh, fmt.Errorf("weight %d exceeds maximum 65535", w)
	default:
		nh.Weight = uint16(w)
	}

	return nh, nil
}

// parseNextHopBFD reads the `bfd` presence container on a static gateway next
// hop. Presence enables BFD (`enabled` defaults to true; explicit `enabled false`
// suspends it); an optional `profile` leaf names a top-level BFD profile, and
// omitting it selects the BFD plugin defaults.
func parseNextHopBFD(v any, hopAddress string) (enabled bool, profile string, err error) {
	if v == nil {
		return false, "", nil
	}
	if flag, ok := configvalue.Bool(v); ok {
		return flag, "", nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return false, "", fmt.Errorf("next-hop %s: bfd must be an object, got %T", hopAddress, v)
	}
	enabled = true
	if raw, exists := m["enabled"]; exists {
		val, valid := configvalue.Bool(raw)
		if !valid {
			return false, "", fmt.Errorf("next-hop %s: bfd enabled must be a boolean, got %v", hopAddress, raw)
		}
		enabled = val
	}
	if raw, exists := m["profile"]; exists {
		s, valid := raw.(string)
		if !valid {
			return false, "", fmt.Errorf("next-hop %s: bfd profile must be a string, got %T", hopAddress, raw)
		}
		profile = s
	}
	return enabled, profile, nil
}

func parseInterfaceNextHop(ifName string, entry map[string]any) (nextHop, error) {
	var nh nextHop

	if ifName == "" {
		return nh, errors.New("next interface missing name")
	}
	nh.Interface = ifName

	if _, hasBFD := entry["bfd"]; hasBFD {
		return nh, fmt.Errorf("next interface %q: BFD not allowed (BFD requires a peer address)", nh.Interface)
	}

	w, err := mapUint32(entry, "weight")
	if err != nil {
		return nh, err
	}
	switch {
	case w == 0:
		nh.Weight = 1
	case w > 65535:
		return nh, fmt.Errorf("weight %d exceeds maximum 65535", w)
	default:
		nh.Weight = uint16(w)
	}

	return nh, nil
}

// parseRouteDistance reads the route's own `distance` leaf into r. An absent
// leaf leaves HasDistance unset, so the route ranks at the distance declared for
// static; a present one, 0 included, overrides it.
func parseRouteDistance(entry map[string]any, r *staticRoute) error {
	v, ok := entry["distance"]
	if !ok {
		return nil
	}
	n, ok := cfgFloat(v)
	if !ok {
		return fmt.Errorf("distance: value %v is not a number", v)
	}
	if n < 0 || n > math.MaxUint8 {
		return fmt.Errorf("distance: value %v out of the 0-255 range", n)
	}
	r.Distance = uint8(n)
	r.HasDistance = true
	return nil
}

func mapUint32(m map[string]any, key string) (uint32, error) {
	v, ok := m[key]
	// refuse-by-default: guards parseRoute -- an omitted optional uint32 leaf (metric, tag, weight) carries zero until set.
	if !ok {
		return 0, nil
	}
	n, ok := cfgFloat(v)
	if !ok {
		return 0, fmt.Errorf("%s: value %v is not a number", key, v)
	}
	if n < 0 {
		return 0, fmt.Errorf("%s: value %v out of uint32 range", key, n)
	}
	if n > math.MaxUint32 {
		return 0, fmt.Errorf("%s: value %v out of uint32 range", key, n)
	}
	return uint32(n), nil
}

// cfgFloat coerces a config value to float64. The plugin config framework
// delivers YANG leaf values as JSON strings (e.g. "200"), so the string form is
// accepted alongside the native JSON number. Without it string-valued metric,
// tag, and weight leaves would silently fall back to zero.
func cfgFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		if err != nil {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

// nonDefaultStaticTableError is the operator error for a named routing table
// placed under top-level `static { table <name> }` instead of inside
// `routing { table <name> { static { ... } } }`.
func nonDefaultStaticTableError(tableName string) error {
	var what textbuf.Buffer
	what.Str("static table ").Quoted(tableName).Str(" is not allowed under top-level static")
	var why textbuf.Buffer
	why.Str("top-level static { table ... } only accepts the main table \"default\"; named-table static routes belong inside routing { table ").
		Str(tableName).Str(" { static { ... } } }")
	var fix textbuf.Buffer
	fix.Str("delete static table ").Str(tableName).Str(" and add routes under routing { table ").Str(tableName).Str(" { static { ... } } }")
	return opererr.New(what.String(), why.String(), fix.String())
}

// localOutsideRoutingTableError is the defense-in-depth operator error refusing a
// local route action in the main table or in a network instance, beside the YANG
// choice restriction.
func localOutsideRoutingTableError(prefixStr string, scope routeScope) error {
	var what textbuf.Buffer
	what.Str("static route ").Str(prefixStr).Str(": local action is not allowed in ")
	if scope.networkInstance == "" {
		what.Str("the main table")
	} else {
		what.Str("network instance ").Str(scope.networkInstance)
	}
	var fix textbuf.Buffer
	fix.Str("move the route into routing { table <name> { static { route ").Str(prefixStr).Str(" { local { interface ...; } } } } }")
	return opererr.New(
		what.String(),
		"local routes (RTN_LOCAL) are supported only inside named routing tables and are never installed in the main table or in a network instance",
		fix.String(),
	)
}

// nextTableInRoutingTableError refuses static next-table inside named routing
// tables (/routing/table/*/static), where routes bypass the shared Loc-RIB.
func nextTableInRoutingTableError(prefixStr string, scope routeScope) error {
	var what textbuf.Buffer
	what.Str("routing table ").Str(scope.tableName).Str(" static route ").Str(prefixStr).Str(": next-table is not allowed in a named routing table")
	var fix textbuf.Buffer
	fix.Str("delete routing table ").Str(scope.tableName).Str(" static route ").Str(prefixStr).
		Str(" next-table, or move the route under static { table default { ... } } or network { instance <name> { static { ... } } }")
	return opererr.New(
		what.String(),
		"static next-table routes redirect lookups between network instances through the shared Loc-RIB, and named routing tables are outside network instances",
		fix.String(),
	)
}
