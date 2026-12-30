// Design: docs/architecture/rib-transition.md — watchdog plugin extraction
// Overview: watchdog.go — plugin main and SDK lifecycle
// Related: server.go — command dispatch and state management
// Related: pool.go — route pool management

package watchdog

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/bgp/nlriconfig"
	routepkg "github.com/ze-software/ze/internal/component/bgp/route"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// parseConfig extracts per-peer watchdog route pools from a BGP config JSON tree.
// The JSON is the bgp section delivered via OnConfigure, lowered by
// Tree.ToPluginMap or the active projection of Tree.ToRunningMap, so a list
// entry stored under a generated key carries the key it was written under
// (configvalue.EntryKey):
//
//	{
//	  "update": {"global": {"attribute": {...}, "nlri": {...}, "watchdog": {...}}},
//	  "group":  {"g1": {"update": {...}, "peer": {...}}},
//	  "peer":   {"peer1": {"connection": {"remote": {"ip": "10.0.0.1"}}, "update": {...}}}
//	}
//
// Returns a map from peer address to PoolSet containing watchdog route definitions.
// Update blocks without a watchdog container are skipped. A route the pools
// cannot hold is refused: the first held peer's refusal is the answer.
func parseConfig(jsonData string) (map[string]*poolSet, error) {
	cfg, err := readWatchdogConfig(jsonData)
	if err != nil {
		return nil, err
	}
	if len(cfg.held) > 0 {
		first := cfg.held[0]
		logger().Warn("watchdog configuration refused",
			"code", codeDoctorBGPWatchdogRouteDropped,
			"peer", first.name,
			"address", first.addr,
			"reason", first.fault.reason,
			"fix", fixConfigValidate)
		return nil, first.fault.refusal
	}
	return cfg.pools, nil
}

// parseStartConfig is parseConfig for the daemon start. One peer's duplicate
// or unknown-family route must not keep Ze out of service (syntax.md,
// Design decisions, 2026-12-25): a held peer gets no pool and is logged, and
// the other peers' pools are the answer. BGP leaves the held peer down
// (watchdogPeerHolds), and the commit that corrects its route brings its pools
// through verify and apply.
func parseStartConfig(jsonData string) (map[string]*poolSet, error) {
	cfg, err := readWatchdogConfig(jsonData)
	if err != nil {
		return nil, err
	}
	for i := range cfg.held {
		logger().Warn("no watchdog route is loaded for the peer: it is not started",
			"code", codeDoctorBGPWatchdogRouteDropped,
			"peer", cfg.held[i].name,
			"address", cfg.held[i].addr,
			"reason", cfg.held[i].fault.reason,
			"fix", fixConfigValidate)
	}
	return cfg.pools, nil
}

// watchdogPeerHolds is the configjson.PeerHoldFunc of this plugin: BGP leaves
// down each peer whose watchdog routes the pools cannot hold, and runs every
// other peer. parseStartConfig reads the same config, so the two agree on the
// peers.
func watchdogPeerHolds(sections []sdk.ConfigSection) ([]configjson.PeerHold, error) {
	var holds []configjson.PeerHold
	for _, section := range sections {
		if section.Root != configRootBGP {
			continue
		}
		cfg, err := readWatchdogConfig(section.Data)
		if err != nil {
			return nil, err
		}
		for i := range cfg.held {
			holds = append(holds, configjson.PeerHold{
				Peer:   cfg.held[i].name,
				Reason: cfg.held[i].fault.reason,
			})
		}
	}
	return holds, nil
}

// reportHeldPeer is the configjson.PeerHoldReport of this plugin.
func reportHeldPeer(log *slog.Logger, hold configjson.PeerHold) {
	log.Error("the peer is not started: a plugin cannot run its configuration",
		"peer", hold.Peer, "reason", hold.Reason,
		"code", codeDoctorBGPWatchdogRouteDropped, "fix", fixConfigValidate)
}

// watchdogConfig is what one bgp section gives the plugin.
type watchdogConfig struct {
	pools map[string]*poolSet // by peer address, never nil; a held peer has no entry
	held  []heldPeer          // in the order the peers are read
}

// heldPeer is a peer whose watchdog routes the pools cannot hold. Verify
// refuses a configuration that has one. The daemon start runs the other peers
// and leaves this one down (watchdogPeerHolds).
type heldPeer struct {
	name  string // the peer's list key
	addr  string
	fault *routeFault
}

// routeFault is a duplicate or unknown-family route of one peer. Every other
// unreadable value is a plain error, which refuses the whole configuration.
type routeFault struct {
	refusal *opererr.Error
	reason  string // the fault for a peer already named, with what to remove and where
}

func (f *routeFault) Error() string { return f.refusal.Error() }

func (f *routeFault) Unwrap() error { return f.refusal }

// updateLayer is the update blocks one level of the configuration gives a peer.
type updateLayer struct {
	blocks map[string]any
	where  string // names the level for the operator
}

// peerUpdateLayers answers the update blocks that reach one peer, in the order
// the pools take them: bgp level, then group, then peer. groupMap is nil for a
// standalone peer.
func peerUpdateLayers(peerName string, peerTree, globalUpdateMap map[string]any, groupName string, groupMap map[string]any) []updateLayer {
	var layers []updateLayer
	if globalUpdateMap != nil {
		layers = append(layers, updateLayer{blocks: globalUpdateMap, where: "the update block at the bgp level"})
	}
	if groupUpdateMap, ok := getMap(groupMap, "update"); ok {
		layers = append(layers, updateLayer{
			blocks: groupUpdateMap,
			where:  textbuf.New().Str("the update block of bgp group ").Str(groupName).String(),
		})
	}
	if peerUpdateMap, ok := getMap(peerTree, "update"); ok {
		layers = append(layers, updateLayer{
			blocks: peerUpdateMap,
			where:  textbuf.New().Str("the update block of bgp peer ").Str(peerName).String(),
		})
	}
	return layers
}

// readWatchdogConfig reads every configured peer from the bgp section. It is
// the one judge of a held peer: verify, Stage 2 and the hold BGP asks for all
// take its answer.
func readWatchdogConfig(jsonData string) (watchdogConfig, error) {
	cfg := watchdogConfig{pools: make(map[string]*poolSet)}
	var tree map[string]any
	if err := json.Unmarshal([]byte(jsonData), &tree); err != nil {
		return watchdogConfig{}, fmt.Errorf("unmarshal config: %w", err)
	}

	// Navigate the "bgp" wrapper — ExtractConfigSubtree wraps data as {"bgp": {...}}
	bgpTree, ok := getMap(tree, configRootBGP)
	// refuse-by-default: guards parseConfig -- a delivery with no bgp block configures no peer, so no pool and no held peer is its answer
	if !ok {
		return cfg, nil
	}

	globalUpdateMap, _ := getMap(bgpTree, "update")

	// Standalone peers: bgp.peer.<addr>
	if peerMap, ok := getMap(bgpTree, "peer"); ok {
		if err := cfg.readPeers(peerMap, globalUpdateMap, "", nil); err != nil {
			return watchdogConfig{}, err
		}
	}

	// Grouped peers: bgp.group.<name>.peer.<addr>
	if groupsMap, ok := getMap(bgpTree, "group"); ok {
		for _, groupName := range slices.Sorted(maps.Keys(groupsMap)) {
			groupMap, ok := groupsMap[groupName].(map[string]any)
			if !ok {
				continue
			}
			if peerMap, ok := getMap(groupMap, "peer"); ok {
				if err := cfg.readPeers(peerMap, globalUpdateMap, groupName, groupMap); err != nil {
					return watchdogConfig{}, err
				}
			}
		}
	}

	return cfg, nil
}

// readPeers reads the watchdog routes of each peer in peerMap into cfg.
// globalUpdateMap holds the bgp-level update blocks (nil when absent), and
// groupMap is the enclosing group's config (nil for standalone peers).
//
// The pools are keyed by peer IP address (from remote.ip), not by peer name,
// because state events and the engine identify peers by IP address.
//
// A peer with a route fault is held and gives no pool, and the other peers are
// still read. Any other unreadable value is the error.
func (cfg *watchdogConfig) readPeers(peerMap, globalUpdateMap map[string]any, groupName string, groupMap map[string]any) error {
	for _, peerName := range slices.Sorted(maps.Keys(peerMap)) {
		peerTree, ok := peerMap[peerName].(map[string]any)
		if !ok {
			continue
		}

		// Use remote.ip as the peer identifier. State events use peer.Address (IP),
		// so the pool key must match. Peers without remote.ip are skipped (invalid config).
		peerAddr := extractRemoteIP(peerTree)
		if peerAddr == "" {
			continue
		}

		pools, err := readPeerPools(peerAddr, peerUpdateLayers(peerName, peerTree, globalUpdateMap, groupName, groupMap))
		if fault, held := errors.AsType[*routeFault](err); held {
			cfg.held = append(cfg.held, heldPeer{name: peerName, addr: peerAddr, fault: fault})
			continue
		}
		if err != nil {
			return err
		}
		if pools != nil {
			cfg.pools[peerAddr] = pools
		}
	}
	return nil
}

// readPeerPools reads one peer's routes. The pools are nil when no layer
// configures a watchdog route.
func readPeerPools(peerAddr string, layers []updateLayer) (*poolSet, error) {
	var pools *poolSet
	for _, layer := range layers {
		var err error
		if pools, err = collectWatchdogRoutes(layer, peerAddr, pools); err != nil {
			return nil, err
		}
	}
	return pools, nil
}

// extractRemoteIP extracts the remote IP address from a peer config tree.
// With the YANG peer config reorganization, remote IP is at connection > remote > ip.
// Returns empty string if the connection or remote container or ip field is missing.
func extractRemoteIP(peerTree map[string]any) string {
	connMap, ok := getMap(peerTree, "connection")
	if !ok {
		return ""
	}
	remoteMap, ok := getMap(connMap, "remote")
	if !ok {
		return ""
	}
	return getString(remoteMap, "ip")
}

// collectWatchdogRoutes scans update blocks for watchdog containers and adds
// their routes to pools. Creates a new PoolSet if pools is nil and routes are found.
// It refuses a route attribute that does not parse, naming the peer and the
// watchdog pool. A duplicate route key or an unknown address family is a
// routeFault.
func collectWatchdogRoutes(layer updateLayer, peerAddr string, pools *poolSet) (*poolSet, error) {
	for _, updateKey := range slices.Sorted(maps.Keys(layer.blocks)) {
		updateTree, ok := layer.blocks[updateKey].(map[string]any)
		if !ok {
			continue
		}

		// Only process update blocks with a watchdog container.
		wdMap, ok := getMap(updateTree, "watchdog")
		if !ok {
			continue
		}

		wdName := getString(wdMap, "name")
		if wdName == "" {
			continue
		}

		// An omitted setting announces, as ExaBGP does. A present setting
		// must carry a boolean; malformed delivery cannot choose that default.
		wdWithdraw := false
		if value, present := wdMap["withdraw"]; present {
			var valid bool
			wdWithdraw, valid = configvalue.Bool(value)
			if !valid {
				return nil, opererr.New(
					fmt.Sprintf("peer %s watchdog %s has invalid withdraw value %v", peerAddr, wdName, value),
					"The withdraw setting must be true or false before the route can choose its initial announcement state.",
					"withdraw false",
				)
			}
		}

		// Parse attributes into a base Route (family/prefix/RD/labels added per NLRI).
		attrMap, _ := getMap(updateTree, "attribute")
		base, err := buildRouteFromAttrs(attrMap)
		if err != nil {
			return nil, fmt.Errorf("peer %s watchdog %s: %w; correct the attribute in that update block", peerAddr, wdName, err)
		}

		entries, err := parseNLRIEntries(updateTree, &base, wdWithdraw, peerAddr, wdName, layer.where)
		if err != nil {
			return nil, err
		}
		if len(entries) == 0 {
			continue
		}

		if pools == nil {
			pools = newPoolSet()
		}

		for _, entry := range entries {
			if err := pools.AddRoute(wdName, entry); err != nil {
				if !errors.Is(err, ErrRouteExists) {
					return nil, fmt.Errorf("peer %s watchdog %s route %s: %w", peerAddr, wdName, entry.Key, err)
				}
				return nil, &routeFault{
					refusal: opererr.New(
						textbuf.New().Str("peer ").Str(peerAddr).Str(" watchdog ").Str(wdName).
							Str(" has duplicate route ").Str(entry.Route.Prefix).Str(" (").Str(entry.Key).Byte(')').String(),
						"Two watchdog entries for this peer and pool produce the same route key, so the duplicate route cannot be tracked independently.",
						fixConfigValidate,
					),
					reason: textbuf.New().Str("watchdog ").Str(wdName).Str(" has duplicate route ").Str(entry.Route.Prefix).
						Str("; ").Str(removeCopyText(layer.where)).String(),
				}
			}
		}
	}
	return pools, nil
}

// buildRouteFromAttrs creates a bgp.Route with path attributes from an attribute map.
//
// A value that does not parse is reported rather than dropped: a watchdog route
// announced without the attribute its config gave it is a different route.
func buildRouteFromAttrs(attrMap map[string]any) (bgp.Route, error) {
	var route bgp.Route

	if v := getStringAny(attrMap, "origin"); v != "" {
		var o attribute.Origin
		if err := o.UnmarshalText([]byte(v)); err != nil {
			return bgp.Route{}, fmt.Errorf("origin %q: %w", v, err)
		}
		route.Origin = &o
	}
	route.NextHop = getStringAny(attrMap, "next-hop")

	if v := getStringAny(attrMap, "local-preference"); v != "" {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return bgp.Route{}, fmt.Errorf("local-preference %q is not a number 0 to 4294967295", v)
		}
		n32 := uint32(n)
		route.LocalPreference = &n32
	}

	if v := getStringAny(attrMap, "med"); v != "" {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return bgp.Route{}, fmt.Errorf("med %q is not a number 0 to 4294967295", v)
		}
		n32 := uint32(n)
		route.MED = &n32
	}

	if v := getStringAny(attrMap, "as-path"); v != "" {
		path, err := parseASPath(v)
		if err != nil {
			return bgp.Route{}, fmt.Errorf("as-path %q: %w", v, err)
		}
		route.ASPath = path
	}

	if v := getStringAny(attrMap, "community"); v != "" {
		route.Communities = bgp.ParseCommunityStrings(splitCommaOrSpace(v))
	}

	if v := getStringAny(attrMap, "large-community"); v != "" {
		route.LargeCommunities = bgp.ParseLargeCommunityStrings(splitCommaOrSpace(v))
	}

	if v := getStringAny(attrMap, "extended-community"); v != "" {
		ecs, _, err := routepkg.ParseExtendedCommunities(splitCommaOrSpace(v))
		if err != nil {
			return bgp.Route{}, fmt.Errorf("extended-community %q: %w", v, err)
		}
		route.ExtendedCommunities = ecs
	}

	return route, nil
}

// parseNLRIEntries parses NLRI map entries into PoolEntry objects.
// The delivered order and the written family are separate from the storage
// keys. A repeated family has its own entry under a generated key. An unknown
// address family is a routeFault, and where names its update block.
func parseNLRIEntries(update map[string]any, base *bgp.Route, initiallyWithdrawn bool, peerAddr, wdName, where string) ([]*PoolEntry, error) {
	rows, err := configorder.Entries(update, "nlri", "name")
	if err != nil {
		return nil, opererr.New(
			textbuf.New().Str("peer ").Str(peerAddr).Str(" watchdog ").Str(wdName).
				Str(" has an unreadable NLRI list: ").Err(err).String(),
			"The configuration delivered to the plugin is malformed, so the watchdog routes cannot be read.",
			fixConfigValidate,
		)
	}
	var entries []*PoolEntry
	for _, row := range rows {
		famStr, err := nlriFamilyName(row)
		if err != nil {
			return nil, opererr.New(
				textbuf.New().Str("peer ").Str(peerAddr).Str(" watchdog ").Str(wdName).
					Str(" has an NLRI entry whose family could not be read: ").Err(err).String(),
				"The configuration delivered to the plugin is malformed, so the route's address family is unknown.",
				fixConfigValidate,
			)
		}
		fam, ok := family.LookupFamily(famStr)
		if !ok {
			routeDesc := formatUnknownFamilyRouteDesc(famStr, row.Map)
			return nil, &routeFault{
				refusal: opererr.New(
					textbuf.New().Str("peer ").Str(peerAddr).Str(" watchdog ").Str(wdName).
						Str(" route ").Str(routeDesc).Str(" uses unknown address family ").Quoted(famStr).String(),
					"The watchdog route index does not recognize this address family, so the route cannot be tracked or advertised.",
					fixConfigValidate,
				),
				reason: textbuf.New().Str("watchdog ").Str(wdName).Str(" route ").Str(routeDesc).
					Str(" uses unknown address family ").Quoted(famStr).Str("; ").Str(removeRouteText(where)).String(),
			}
		}

		nlri, err := readWatchdogNLRI(famStr, row.Map)
		if err != nil {
			return nil, opererr.New(
				textbuf.New().Str("peer ").Str(peerAddr).Str(" watchdog ").Str(wdName).
					Str(" has an invalid ").Str(famStr).Str(" route: ").Err(err).String(),
				"The watchdog needs a valid prefix route to announce or withdraw.",
				fixConfigValidate,
			)
		}
		if nlri.Operation != nlriOpAdd {
			continue
		}
		var labels []uint32
		if nlri.Label != "" {
			label, err := strconv.ParseUint(nlri.Label, 10, 20)
			if err != nil {
				// Defensive: nlriconfig.Read already validates label as a 20-bit unsigned integer.
				return nil, opererr.New(
					textbuf.New().Str("peer ").Str(peerAddr).Str(" watchdog ").Str(wdName).
						Str(" has invalid label ").Quoted(nlri.Label).Str(": ").Err(err).String(),
					"The MPLS label must be an integer from 0 through 1048575 before the watchdog can announce the route.",
					fixConfigValidate,
				)
			}
			labels = []uint32{uint32(label)}
		}
		for _, prefix := range nlri.Prefixes {
			route := *base
			route.Family = fam
			route.Prefix = prefix.String()
			route.RD = nlri.RD
			route.Labels = labels

			entry := newPoolEntry(
				watchdogRouteKey(route.Prefix, route.RD, route.PathID),
				bgp.FormatAnnounceCommand(&route),
				bgp.FormatWithdrawCommand(&route),
			)
			entry.Route = route
			entry.initiallyAnnounced = !initiallyWithdrawn

			entries = append(entries, entry)
		}
	}

	return entries, nil
}

// removeRouteText tells the operator where to remove a route of an unknown
// family. No copy of it can stay.
func removeRouteText(where string) string {
	return textbuf.New().Str("remove that route from ").Str(where).Str(", and commit").String()
}

// removeCopyText tells the operator where to remove one copy of a duplicate
// route. The other copy stays, and both can be in where.
func removeCopyText(where string) string {
	return textbuf.New().Str("remove one copy of that route from ").Str(where).Str(", and commit").String()
}

const nlriOpAdd = "add"

// readWatchdogNLRI uses the same typed route as the peer loader. A watchdog
// builds a command for each prefix and cannot replay a non-prefix payload.
func readWatchdogNLRI(name string, fields map[string]any) (nlriconfig.Route, error) {
	tree, err := config.TreeFromPluginMap(fields)
	if err != nil {
		return nlriconfig.Route{}, err
	}
	nlri, err := nlriconfig.Read(name, tree)
	if err != nil {
		return nlriconfig.Route{}, err
	}
	if nlri.Operation == nlriOpAdd {
		if len(nlri.Prefixes) == 0 {
			return nlriconfig.Route{}, fmt.Errorf("family %s does not carry prefix routes", name)
		}
	}
	return nlri, nil
}

// formatUnknownFamilyRouteDesc retains the configured prefixes in a refusal
// even when the family cannot select a route parser.
func formatUnknownFamilyRouteDesc(name string, fields map[string]any) string {
	var tb textbuf.Buffer
	tb.Str(name)
	for _, leaf := range []string{watchdogKeyIPv4Prefix, "ipv6-prefix"} {
		for _, prefix := range configvalue.LeafList(fields[leaf]) {
			tb.Byte(' ').Str(prefix)
		}
	}
	return tb.String()
}

// watchdogRouteKey returns a unique key for a watchdog route.
// Format: "prefix#pathID" or "rd:prefix#pathID" for VPN routes.
func watchdogRouteKey(prefix, rd string, pathID uint32) string {
	key := prefix
	if rd != "" {
		key = rd + ":" + key
	}
	b := textbuf.Get()
	defer b.Release()
	return b.Str(key).Byte('#').Int(int64(pathID)).String()
}

// parseASPath parses space or comma-separated AS numbers, each in any RFC 5396
// notation (asn.Parse). A member that is not an AS number refuses the whole
// path: a path with a member dropped is a different path.
func parseASPath(s string) ([]uint32, error) {
	parts := splitCommaOrSpace(s)
	asns := make([]uint32, 0, len(parts))
	for _, p := range parts {
		n, err := asn.Parse(p)
		if err != nil {
			return nil, fmt.Errorf("member %q is not an AS number: %w", p, err)
		}
		asns = append(asns, n)
	}
	return asns, nil
}

// splitCommaOrSpace splits a string by commas or spaces.
func splitCommaOrSpace(s string) []string {
	s = strings.ReplaceAll(s, ",", " ")
	parts := strings.Fields(s)
	return parts
}

// nlriFamilyName answers the address family an `nlri` entry was written
// under. The map key is the entry's storage key: a second line of one family
// in one `nlri` block is delivered under a generated key with the family it
// was written under in its record (configvalue.EntryKey), and a key the
// operator wrote is the family as written, whatever it ends with.
func nlriFamilyName(row configorder.Entry) (string, error) {
	return configvalue.EntryKey(row.Key, row.Map)
}

// getMap extracts a map[string]any from a parent map by key.
func getMap(m map[string]any, key string) (map[string]any, bool) {
	if m == nil {
		return nil, false
	}
	v, ok := m[key]
	if !ok {
		return nil, false
	}
	sub, ok := v.(map[string]any)
	return sub, ok
}

// getString extracts a string value from a map.
func getString(m map[string]any, key string) string {
	v, ok := m[key]
	// refuse-by-default: guards collectWatchdogRoutes -- optional JSON config leaf returns empty string when absent
	if !ok {
		return ""
	}
	s, ok := v.(string)
	// refuse-by-default: guards collectWatchdogRoutes -- non-string JSON config leaf is treated as absent by callers that validate presence
	if !ok {
		return ""
	}
	return s
}

// getStringAny extracts a string from a map, handling nil maps gracefully.
func getStringAny(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	return getString(m, key)
}
