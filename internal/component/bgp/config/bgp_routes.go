// Design: docs/architecture/config/syntax.md — BGP route extraction from config tree
// Detail: bgp_routes_flowspec.go — FlowSpec route parsing and extraction
// Detail: bgp_routes_plugin.go — generic attributes of a plugin family's update block
// Note: MUP/VPLS/MVPN routes are parsed by their bgp-nlri-* plugins' config route parsers.

package bgpconfig

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"

	"github.com/ze-software/ze/internal/component/bgp/nlriconfig"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var errMissingNlriBlockInUpdate = errors.New("missing nlri block in update")

// parseAnnounceAFIRoutes parses routes from an AFI container (ipv4 or ipv6).
// Handles unicast, multicast, nlri-mpls, and mpls-vpn SAFIs.
func parseAnnounceAFIRoutes(afiTree *config.Tree) ([]StaticRouteConfig, error) {
	var routes []StaticRouteConfig
	safis := []string{"unicast", "multicast", "nlri-mpls", "mpls-vpn"}
	for _, safi := range safis {
		for _, entry := range afiTree.GetListOrdered(safi) {
			sr, err := parseRouteConfig(afiTree.ListEntryKey(safi, entry.Key), entry.Value)
			if err != nil {
				return nil, err
			}
			routes = append(routes, sr)
		}
	}
	return routes, nil
}

// extractRoutesFromTree extracts all routes from a neighbor or template tree.
// Handles both static { route ... } and announce { ipv4/ipv6 { unicast/multicast ... } } blocks.
// Uses GetListOrdered to preserve config order.
// Returns UpdateBlockRoutes containing all route types (static, flowspec, vpls, mvpn, mup).
func extractRoutesFromTree(tree *config.Tree) (*UpdateBlockRoutes, error) {
	result := &UpdateBlockRoutes{}

	// Static routes - use ordered iteration to preserve config order
	if static := tree.GetContainer("static"); static != nil {
		for _, entry := range static.GetListOrdered("route") {
			sr, err := parseRouteConfig(static.ListEntryKey("route", entry.Key), entry.Value)
			if err != nil {
				return nil, err
			}
			result.StaticRoutes = append(result.StaticRoutes, sr)
		}
	}

	// Announce routes - parse from announce { ipv4 { unicast ... } } structure
	if announce := tree.GetContainer("announce"); announce != nil {
		// Parse routes from IPv4 and IPv6 containers using shared helper
		for _, afiName := range []string{"ipv4", "ipv6"} {
			if afiTree := announce.GetContainer(afiName); afiTree != nil {
				routes, err := parseAnnounceAFIRoutes(afiTree)
				if err != nil {
					return nil, err
				}
				result.StaticRoutes = append(result.StaticRoutes, routes...)
			}
		}
	}

	// Native update blocks - parse from update { attribute { ... } nlri { ... } } structure
	for _, entry := range tree.GetListOrdered("update") {
		updateRoutes, err := extractRoutesFromUpdateBlock(entry.Value)
		if err != nil {
			return nil, fmt.Errorf("update block: %w", err)
		}

		// All watchdog routes are owned by the bgp-watchdog plugin and must not
		// be added as engine static routes. The plugin sends them via UpdateRoute
		// on peer session establishment (for non-withdrawn routes) and on
		// explicit "request bgp watchdog announce" commands (for withdrawn routes).
		if hasWatchdogContainer(entry.Value) {
			continue
		}

		// Aggregate all route types
		result.StaticRoutes = append(result.StaticRoutes, updateRoutes.StaticRoutes...)
		result.PluginRoutes = append(result.PluginRoutes, updateRoutes.PluginRoutes...)
	}

	return result, nil
}

// hasWatchdogContainer returns true if an update block has a watchdog container.
// All watchdog routes are owned by the bgp-watchdog plugin and must not be
// added as engine static routes.
func hasWatchdogContainer(update *config.Tree) bool {
	return update.GetContainer("watchdog") != nil
}

// UpdateBlockRoutes holds all route types extracted from an update { } block.
type UpdateBlockRoutes struct {
	StaticRoutes []StaticRouteConfig
	PluginRoutes []PluginRouteConfig
}

// extractRoutesFromUpdateBlock parses a single update { attribute { } nlri { } } block.
// Returns all route types (static, flowspec, vpls, mvpn, mup) for each NLRI in the block.
func extractRoutesFromUpdateBlock(update *config.Tree) (*UpdateBlockRoutes, error) {
	result := &UpdateBlockRoutes{}

	// Parse attributes from attribute { } container
	attr := update.GetContainer("attribute")
	if attr == nil {
		attr = config.NewTree() // Empty attributes if not specified
	}

	nlriEntries := update.GetListOrdered("nlri")
	if len(nlriEntries) == 0 {
		return nil, errMissingNlriBlockInUpdate
	}

	for _, nlriEntry := range nlriEntries {
		famName := update.ListEntryKey("nlri", nlriEntry.Key)
		nlri, err := nlriconfig.Read(famName, nlriEntry.Value)
		if err != nil {
			return nil, fmt.Errorf("%s nlri: %w", famName, err)
		}
		// End-of-RIB markers carry no route to validate or originate.
		if nlri.Operation == "eor" {
			continue
		}

		fam, known := config.LookupConfigFamily(famName)
		if !known {
			return nil, fmt.Errorf("invalid family: %s", famName)
		}
		if parser := registry.ConfigRouteParserByFamily(famName); parser != nil {
			req, generic, err := buildConfigRouteRequest(attr, nlri.Payload, fam.AFI == family.AFIIPv6, fam)
			if err != nil {
				return nil, fmt.Errorf("%s attributes: %w", famName, err)
			}
			pr, err := parser(req)
			if err != nil {
				return nil, fmt.Errorf("%s nlri: %w", famName, err)
			}
			// Withdrawals are validated symmetrically above but never originated.
			if nlri.Operation != "add" {
				continue
			}
			route, err := pluginRouteFromRegistry(famName, req, pr, generic)
			if err != nil {
				return nil, fmt.Errorf("%s attributes: %w", famName, err)
			}
			result.PluginRoutes = append(result.PluginRoutes, route)
			continue
		}
		// Withdrawals never originate a static route.
		if nlri.Operation != "add" {
			continue
		}

		if len(nlri.Prefixes) == 0 {
			return nil, fmt.Errorf("no config route parser for family %s", famName)
		}
		for _, prefix := range nlri.Prefixes {
			sr := StaticRouteConfig{Prefix: prefix, RD: nlri.RD, Label: nlri.Label}
			if err := applyAttributesFromTree(attr, &sr); err != nil {
				return nil, err
			}

			result.StaticRoutes = append(result.StaticRoutes, sr)
		}
	}

	return result, nil
}

// applyAttributesFromTree applies path attributes from a Tree to a StaticRouteConfig.
// Used by both parseRouteConfig (announce/static syntax) and extractRoutesFromUpdateBlock (update syntax).
func applyAttributesFromTree(tree *config.Tree, sr *StaticRouteConfig) error {
	if v, ok := tree.Get("next-hop"); ok {
		if v == configSelf {
			sr.NextHopSelf = true
		} else {
			sr.NextHop = v
		}
	}
	if v, ok := tree.Get("local-preference"); ok {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return fmt.Errorf("invalid local-preference %q: %w", v, err)
		}
		sr.LocalPreference = uint32(n)
		sr.HasLocalPreference = true
	}
	if v, ok := tree.Get("med"); ok {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return fmt.Errorf("invalid med %q: %w", v, err)
		}
		sr.MED = uint32(n)
		sr.HasMED = true
	}
	if items := tree.GetSlice("community"); len(items) > 0 {
		sr.Community = textbuf.Join(items, " ")
	}
	if items := tree.GetSlice("extended-community"); len(items) > 0 {
		sr.ExtendedCommunity = textbuf.Join(items, " ")
	}
	if items := tree.GetSlice("large-community"); len(items) > 0 {
		sr.LargeCommunity = textbuf.Join(items, " ")
	}
	if items := tree.GetSlice("as-path"); len(items) > 0 {
		sr.ASPath = textbuf.Join(items, " ")
	}
	if v, ok := tree.Get("origin"); ok {
		sr.Origin = v
	}
	if v, ok := tree.Get("path-information"); ok {
		sr.PathInformation = v
	}
	if v, ok := tree.Get("label"); ok {
		sr.Label = v
	}
	// RFC 8277: Multi-label support via `labels [100 200 300]` syntax
	if items := tree.GetSlice("labels"); len(items) > 0 {
		sr.Labels = items
	}
	// Note: rd is parsed inline with NLRI, not from attributes
	if v, ok := tree.Get("aggregator"); ok {
		sr.Aggregator = v
	}
	// atomic-aggregate can be a standalone flag or have a value
	if _, ok := tree.Get("atomic-aggregate"); ok {
		sr.AtomicAggregate = true
	}
	if items := tree.GetSlice("attribute"); len(items) > 0 {
		sr.Attribute = textbuf.Join(items, " ")
	}
	if v, ok := tree.Get("originator-id"); ok {
		sr.OriginatorID = v
	}
	if items := tree.GetSlice("cluster-list"); len(items) > 0 {
		sr.ClusterList = textbuf.Join(items, " ")
	}
	if v, ok := tree.Get("aigp"); ok {
		sr.AIGP = v
	}
	// Flex syntax stores in multiValues, so use GetFlex
	if v, ok := tree.GetFlex("bgp-prefix-sid"); ok {
		sr.PrefixSID = v
	}
	// SRv6 Prefix-SID overrides label-index Prefix-SID if both are specified
	if v, ok := tree.GetFlex("bgp-prefix-sid-srv6"); ok {
		sr.PrefixSID = v
	}
	if v, ok := tree.Get("split"); ok {
		sr.Split = v
	}
	return nil
}

// parseRouteConfig extracts a StaticRouteConfig from a parsed route tree.
// prefix is the key of the route as written (config.Tree.ListEntryKey): two routes
// may be written under one prefix (ADD-PATH), and the tree stores the second
// under a key of its own.
func parseRouteConfig(prefix string, route *config.Tree) (StaticRouteConfig, error) {
	sr := StaticRouteConfig{}

	// Try as prefix first, then as bare IP (host route)
	p, err := netip.ParsePrefix(prefix)
	if err != nil {
		// Try as bare IP, convert to /32 or /128
		ip, err2 := netip.ParseAddr(prefix)
		if err2 != nil {
			return sr, fmt.Errorf("invalid prefix %s: %w", prefix, err)
		}
		bits := 32
		if ip.Is6() {
			bits = 128
		}
		p = netip.PrefixFrom(ip, bits)
	}
	sr.Prefix = p

	if err := applyAttributesFromTree(route, &sr); err != nil {
		return sr, err
	}

	return sr, nil
}
