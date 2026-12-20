// Design: docs/architecture/core-design.md — ExaBGP route conversion to Ze update blocks
// Overview: migrate.go — migration orchestration and neighbor conversion
// Related: migrate_family.go — family syntax conversion helpers
// Related: migrate_serialize.go — tree serialization

package migration

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/nlriconfig"
	"github.com/ze-software/ze/internal/component/bgp/textparse"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/bgp/nlri/flowspec"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/exabgp/bridge"
)

const (
	routeAttributeNextHop           = "next-hop"
	routeAttributeLocalPreference   = "local-preference"
	routeAttributeMED               = "med"
	routeAttributeExtendedCommunity = "extended-community"
	routeAttributeLargeCommunity    = "large-community"
	routeAttributeCommunity         = "community"
	routeAttributeOriginatorID      = "originator-id"
	routeAttributeASPath            = "as-path"
	routeAttributeClusterList       = "cluster-list"
)

// ExaBGP's FlowSpec match words for a prefix component. They name no address
// family: the migration qualifies each one with the route's AFI, into Ze's
// source-ipv4, source-ipv6, destination-ipv4 or destination-ipv6.
const (
	exabgpFlowSource      = "source"
	exabgpFlowDestination = "destination"
)

// flexAttrKeywords lists path attribute keywords that go in the attribute block
// when converting flex container entries (mcast-vpn, mup) to update blocks.
// Everything else is treated as NLRI fields.
var flexAttrKeywords = map[string]bool{
	routeAttributeNextHop:           true,
	"origin":                        true,
	routeAttributeLocalPreference:   true,
	routeAttributeMED:               true,
	routeAttributeExtendedCommunity: true,
	routeAttributeLargeCommunity:    true,
	routeAttributeCommunity:         true,
	routeAttributeOriginatorID:      true,
	routeAttributeClusterList:       true,
	routeAttributeASPath:            true,
	"bgp-prefix-sid-srv6":           true,
}

// convertAnnounceToUpdate converts ExaBGP announce blocks to Ze update blocks.
// ExaBGP: announce { ipv4 { unicast PREFIX next-hop NH; } }.
// Ze: update { attribute { next-hop NH; } nlri { ipv4/unicast add PREFIX; } }.
//
// It reports an attribute ExaBGP itself refuses (checkExtCommunityAttr).
func convertAnnounceToUpdate(announce, dst *config.Tree, ledger *consumptionLedger) error {
	// Process each AFI (ipv4, ipv6, l2vpn)
	for _, afi := range []string{afiIPv4, afiIPv6, "l2vpn"} {
		afiBlock := announce.GetContainer(afi)
		if afiBlock == nil {
			continue
		}
		ledger.markContainer(announce, afi)

		// Process each SAFI (unicast, multicast, nlri-mpls, mpls-vpn, flow, vpls, evpn)
		safis := []string{"unicast", "multicast", safiNLRIMPLS, "mpls-vpn", safiFlow, safiVPLS, "evpn"}
		for _, safi := range safis {
			// With ze:syntax "inline-list", routes are stored as list entries, not container values.
			// Each list entry has: Key=prefix, Value=Tree containing attributes.
			routeList := afiBlock.GetListOrdered(safi)
			if len(routeList) == 0 {
				continue
			}

			// Convert fam name using Ze's canonical SAFI (e.g. nlri-mpls -> mpls-label).
			var tb textbuf.Buffer
			fam := tb.Str(afi).Byte('/').Str(canonicalSAFI(safi)).String()

			// Process each route entry
			for _, routeEntry := range routeList {
				ledger.markListEntry(afiBlock, safi, routeEntry.Key)
				prefix := afiBlock.ListEntryKey(safi, routeEntry.Key)
				attrTree := routeEntry.Value
				if err := checkExtCommunityAttr(attrTree); err != nil {
					return fmt.Errorf("route %s: %w", prefix, err)
				}

				attrBlock, err := buildUpdateAttributeBlock(prefix, attrTree, ledger)
				if err != nil {
					return err
				}

				update := config.NewTree()
				update.SetContainer("attribute", attrBlock)

				if err := addNLRI(update, fam, prefixWords(prefix, attrTree, ledger)); err != nil {
					return err
				}

				copyRouteWatchdog(attrTree, update, ledger)

				// Add update to dst as list entry
				dst.AddListEntry("update", "", update)
			}
		}

		// Handle flex SAFIs which store inline values via AppendValue.
		// These use ze:syntax "flex" in the ExaBGP YANG schema, so GetListOrdered returns nothing.
		flexSafis := []string{"mcast-vpn", "mup", safiVPLS, "sr-policy", "evpn", safiFlow}
		for _, safi := range flexSafis {
			values := afiBlock.GetMultiValues(safi)
			if len(values) == 0 {
				continue
			}
			ledger.markValue(afiBlock, safi)
			if err := convertFlexToUpdate(afi, safi, values, dst); err != nil {
				return err
			}
		}
	}

	// Handle announce { route PREFIX ... } (generic route syntax)
	// This uses inline-list as well, so use GetListOrdered.
	routeList := announce.GetListOrdered("route")
	for _, routeEntry := range routeList {
		ledger.markListEntry(announce, "route", routeEntry.Key)
		if err := convertRouteToUpdate(announce.ListEntryKey("route", routeEntry.Key), routeEntry.Value, dst, ledger); err != nil {
			return err
		}
	}
	return nil
}

// convertStaticToUpdate converts ExaBGP static blocks to Ze update blocks.
// ExaBGP: static { route PREFIX next-hop NH; }.
// Ze: update { attribute { next-hop NH; } nlri { ipv4/unicast add PREFIX; } }.
func convertStaticToUpdate(static, dst *config.Tree, ledger *consumptionLedger) error {
	// With ze:syntax "inline-list", routes are stored as list entries.
	routeList := static.GetListOrdered("route")
	for _, routeEntry := range routeList {
		ledger.markListEntry(static, "route", routeEntry.Key)
		if err := convertRouteToUpdate(static.ListEntryKey("route", routeEntry.Key), routeEntry.Value, dst, ledger); err != nil {
			return err
		}
	}
	return nil
}

// convertFlowToUpdate converts ExaBGP flow blocks to Ze update blocks.
// ExaBGP: flow { route NAME { match { criteria; } scope { interface-set [ ... ]; } then { actions; } } }
// Ze: update { attribute { extended-community ...; } nlri { ipv4/flow criterion value ...; } }.
//
// It reports the error of a scope block ze cannot express, so a filter is never
// announced with a wider reach than the ExaBGP config gave it. A route no packet
// can match is left out with a warning in result, as ExaBGP 6.0 drops it at load
// (configuration/grammar/tree/flow.py, propagated): the config still loads, and
// ze would refuse the route.
//
// A route name may repeat (exabgp.yang, flow route): each block is a route of
// its own, converted in the order written. Every message names the route as
// the operator wrote it, never the storage key the tree gave a repeat.
func convertFlowToUpdate(flow, dst *config.Tree, result *MigrateResult, ledger *consumptionLedger) error {
	for _, entry := range flow.GetListOrdered("route") {
		ledger.markListEntry(flow, "route", entry.Key)
		route := entry.Value
		name := flow.ListEntryKey("route", entry.Key)

		rd, hasRD := route.Get("rd")
		if hasRD {
			ledger.markValue(route, "rd")
		}
		nextHop, hasNextHop := route.Get(routeAttributeNextHop)
		if hasNextHop {
			ledger.markValue(route, routeAttributeNextHop)
		}

		// Parse match criteria and detect IPv6.
		isIPv6 := false
		var nlriCriteria []string
		// The notes of a rewritten traffic-class, said only once the route is migrated.
		var notes []string
		if match := route.GetContainer("match"); match != nil {
			ledger.markContainer(route, "match")
			ledger.markAllValues(match)
			for _, key := range match.Values() {
				val, _ := match.Get(key)
				criterion, value := parseFlowMatchEntry(key, val)
				if criterion == "" {
					continue
				}
				if criterion == flowspec.KwTrafficClass {
					var note string
					value, note = flowTrafficClassDSCP(name, value)
					if note != "" {
						notes = append(notes, note)
					}
				}
				// Detect IPv6 by address content or IPv6-only FlowSpec criteria.
				if isIPv6FlowCriterion(criterion, value) {
					isIPv6 = true
				}
				// Add AFI suffix to source/destination.
				nlriCriteria = append(nlriCriteria, flowCriterionWithValues(criterion, value, isIPv6)...)
			}
		}

		// RFC 8955 Section 4.2
		if err := flowRouteMatchable(route.GetContainer("match"), isIPv6); err != nil {
			// Unmatchable route intentionally dropped with a warning (matches ExaBGP 6.0).
			ledger.markSubtree(route)
			result.Warnings = append(result.Warnings, "flow route "+name+" is not migrated: "+err.Error())
			continue
		}
		result.Warnings = append(result.Warnings, notes...)

		// Parse scope block → interface-set extended communities. They are
		// written BEFORE the then block's traffic actions because ExaBGP sorts
		// its extended communities by value before it packs them
		// (bgp/message/update/attribute/community/extended/communities.py,
		// pack), and an interface set's type octet (0x07 or 0x47) sorts before
		// a traffic action's (0x80). Writing them first reproduces that order.
		var extComms []string
		if scope := route.GetContainer("scope"); scope != nil {
			ledger.markContainer(route, "scope")
			scopeComms, err := flowScopeExtCommunities(name, scope)
			if err != nil {
				return err
			}
			ledger.markAllValues(scope)
			extComms = append(extComms, scopeComms...)
		}

		// Parse then block → attributes.
		var community string
		var largeCommunity string
		var rawAttr string
		if then := route.GetContainer("then"); then != nil {
			ledger.markContainer(route, "then")
			for _, key := range then.Values() {
				val, _ := then.Get(key)
				action, value := parseFlowMatchEntry(key, val)
				switch action {
				case "accept":
					// Explicit no-op FlowSpec action (permit without traffic-rate).
				case "discard":
					extComms = append(extComms, "rate-limit:0")
				case "rate-limit":
					rate, unit, hasUnit := strings.Cut(value, " ")
					if hasUnit {
						switch unit {
						case "packets":
							extComms = append(extComms, "rate-limit:"+rate+":packets")
						case "bytes":
							extComms = append(extComms, "rate-limit:"+rate)
						default:
							extComms = append(extComms, "rate-limit:"+value)
						}
					} else {
						extComms = append(extComms, "rate-limit:"+value)
					}
				case "rate-limit-packets":
					extComms = append(extComms, "rate-limit:"+value+":packets")
				case exaRedirect, exaRedirectSimpson, exaCopy, exaCopySimpson,
					exaRedirectToNextHop, exaRedirectToNextHopIETF, exaRedirectToNextHopSimpson:
					redirect, err := flowRedirectAction(action, value)
					if err != nil {
						return fmt.Errorf("flow route %s: %w", name, err)
					}
					if redirect.nextHop != "" {
						nextHop = redirect.nextHop
					}
					extComms = append(extComms, redirect.extCommunity)
				case "mark":
					extComms = append(extComms, "mark "+value)
				case "action":
					extComms = append(extComms, "action "+value)
				case routeAttributeCommunity:
					community = strings.Trim(value, "[] ")
				case routeAttributeLargeCommunity:
					largeCommunity = strings.Trim(value, "[] ")
				case routeAttributeExtendedCommunity:
					// Inline extended communities: "[ origin:... origin:... ]"
					if err := bridge.CheckExtendedCommunityList(value); err != nil {
						return fmt.Errorf("flow route %s: %w", name, err)
					}
					inner := strings.Trim(value, "[] ")
					extComms = append(extComms, strings.Fields(inner)...)
				case "attribute":
					migrated, err := migrateRawAttribute(value)
					if err != nil {
						return fmt.Errorf("flow route %s: %w", name, err)
					}
					rawAttr = migrated
				default:
					return fmt.Errorf("flow route %s: unsupported then action %q", name, action)
				}
				ledger.markValue(then, key)
			}
		}

		// Determine family.
		fam := "ipv4/flow"
		if isIPv6 {
			fam = "ipv6/flow"
		}
		if rd != "" {
			if isIPv6 {
				fam = "ipv6/flow-vpn"
			} else {
				fam = "ipv4/flow-vpn"
			}
		}

		// Build NLRI content: [rd <rd>] add <criteria...>
		// FlowSpec-VPN parser expects rd before operation keyword.
		var words []string
		if rd != "" {
			words = append(words, "rd", rd)
		}
		words = append(words, textparse.KWAdd)
		words = append(words, nlriCriteria...)

		// Build update block.
		update := config.NewTree()

		attrBlock := config.NewTree()
		if nextHop != "" {
			attrBlock.Set(routeAttributeNextHop, nextHop)
		}
		if len(extComms) > 0 {
			var tb textbuf.Buffer
			attrBlock.Set(routeAttributeExtendedCommunity, tb.Byte('[').Join(extComms, " ").Byte(']').String())
		}
		if community != "" {
			var tb textbuf.Buffer
			attrBlock.Set(routeAttributeCommunity, tb.Byte('[').Str(community).Byte(']').String())
		}
		if largeCommunity != "" {
			var tb textbuf.Buffer
			attrBlock.Set(routeAttributeLargeCommunity, tb.Byte('[').Str(largeCommunity).Byte(']').String())
		}
		if rawAttr != "" {
			attrBlock.Set("attribute", rawAttr)
		}
		update.SetContainer("attribute", attrBlock)

		if err := addNLRI(update, fam, words); err != nil {
			return err
		}

		dst.AddListEntry("update", "", update)
	}

	return nil
}

// convertL2VPNToUpdate converts neighbor-level l2vpn blocks to Ze update blocks.
// Handles inline VPLS routes (flex multi-values) and VPLS blocks (list
// entries), named (`vpls site5 { }`) or nameless (`vpls { }`): the schema
// declares vpls a sequence, so every block is an entry and none is merged
// into another (exabgp.yang, l2vpn vpls).
func convertL2VPNToUpdate(l2vpn, dst *config.Tree, ledger *consumptionLedger) error {
	// Handle inline VPLS routes (stored via AppendValue by the flex parser).
	vplsValues := l2vpn.GetMultiValues(safiVPLS)
	if len(vplsValues) > 0 {
		ledger.markValue(l2vpn, safiVPLS)
		if err := convertFlexToUpdate("l2vpn", safiVPLS, vplsValues, dst); err != nil {
			return err
		}
	}

	// Handle VPLS blocks, named or nameless (stored via AddListEntry by the
	// flex parser, a nameless one under config.KeyDefault). The name is a
	// label ExaBGP does not send, so it is not read.
	for _, entry := range l2vpn.GetListOrdered(safiVPLS) {
		ledger.markListEntry(l2vpn, safiVPLS, entry.Key)
		if err := convertNamedVPLSToUpdate(entry.Value, dst, ledger); err != nil {
			return err
		}
	}
	return nil
}

// convertNamedVPLSToUpdate converts one VPLS block, named (vpls site5 { ... })
// or nameless (vpls { ... }), to a Ze update block. The block's Tree has
// parsed fields like endpoint, base, rd, etc.
func convertNamedVPLSToUpdate(vpls, dst *config.Tree, ledger *consumptionLedger) error {
	if err := checkExtCommunityAttr(vpls); err != nil {
		return fmt.Errorf("vpls: %w", err)
	}
	update := config.NewTree()

	attrBlock := config.NewTree()

	// Extract path attributes from the VPLS block.
	// Simple values (single word) are stored as-is.
	simpleFields := []string{routeAttributeNextHop, "origin", routeAttributeLocalPreference, routeAttributeMED, routeAttributeOriginatorID}
	for _, field := range simpleFields {
		if v, ok := vpls.Get(field); ok {
			ledger.markValue(vpls, field)
			attrBlock.Set(field, v)
		}
	}
	// Array fields: value-or-array strips brackets, so re-wrap multi-word values.
	arrayFields := []string{routeAttributeASPath, routeAttributeCommunity, routeAttributeExtendedCommunity, routeAttributeLargeCommunity, routeAttributeClusterList}
	for _, field := range arrayFields {
		if v, ok := vpls.Get(field); ok {
			ledger.markValue(vpls, field)
			if strings.Contains(v, " ") && !strings.HasPrefix(v, "[") {
				var tb textbuf.Buffer
				v = tb.Byte('[').Str(v).Byte(']').String()
			}
			attrBlock.Set(field, v)
		}
	}
	if _, ok := attrBlock.Get("origin"); !ok {
		attrBlock.Set("origin", "igp")
	}
	update.SetContainer("attribute", attrBlock)

	// Build NLRI line from VPLS-specific fields.
	// Format: "l2vpn/vpls [rd X] add endpoint Y base Z offset A size B"
	// VPLS parser expects rd before operation keyword.
	var nlriParts []string
	if v, ok := vpls.Get("rd"); ok {
		ledger.markValue(vpls, "rd")
		nlriParts = append(nlriParts, "rd", v)
	}
	nlriParts = append(nlriParts, textparse.KWAdd)
	for _, field := range []string{"endpoint", "ve-id", "base", "offset", "ve-block-offset", "size", "ve-block-size"} {
		if v, ok := vpls.Get(field); ok {
			ledger.markValue(vpls, field)
			nlriParts = append(nlriParts, field, v)
		}
	}

	if err := addNLRI(update, familyL2VPNVPLS.String(), nlriParts); err != nil {
		return err
	}

	dst.AddListEntry("update", "", update)
	return nil
}

// convertRouteToUpdate converts a single ExaBGP route to a Ze update block.
// prefix is the NLRI prefix (e.g., "10.0.0.0/24").
// attrTree contains the route attributes from ExaBGP.
// dst is the peer block where the update will be added.
//
// Family detection: rd present → mpls-vpn, label present (no rd) → nlri-mpls, else → unicast.
// RD and label go inline in the NLRI (config loader expects them there, not in attribute block).
func convertRouteToUpdate(prefix string, attrTree, dst *config.Tree, ledger *consumptionLedger) error {
	if err := checkExtCommunityAttr(attrTree); err != nil {
		return fmt.Errorf("route %s: %w", prefix, err)
	}
	attrBlock, err := buildUpdateAttributeBlock(prefix, attrTree, ledger)
	if err != nil {
		return err
	}

	update := config.NewTree()
	update.SetContainer("attribute", attrBlock)

	// Detect fam from prefix format and route attributes.
	isIPv6 := strings.Contains(prefix, ":")
	_, hasRD := attrTree.Get("rd")
	_, hasLabel := attrTree.Get("label")
	fam := detectRouteFamily(isIPv6, hasRD, hasLabel)

	if err := addNLRI(update, fam, prefixWords(prefix, attrTree, ledger)); err != nil {
		return err
	}

	copyRouteWatchdog(attrTree, update, ledger)

	dst.AddListEntry("update", "", update)
	return nil
}

// buildUpdateAttributeBlock builds the Ze update > attribute container from an
// ExaBGP route attribute tree, preserving explicit origin, re-bracketing
// multi-word array attributes so SerializeTree never double-quotes them, and
// mapping IPv4 next hops on IPv6 routes.
func buildUpdateAttributeBlock(prefix string, attrTree *config.Tree, ledger *consumptionLedger) (*config.Tree, error) {
	attrBlock := config.NewTree()
	if origin, ok := attrTree.Get("origin"); ok {
		ledger.markValue(attrTree, "origin")
		attrBlock.Set("origin", origin)
	} else {
		attrBlock.Set("origin", "igp")
	}

	// Scalar attributes that go in the attribute block.
	// Note: rd and label are NOT here — they go inline in the NLRI line.
	scalarFields := []string{
		routeAttributeNextHop, routeAttributeLocalPreference, routeAttributeMED,
		"aggregator", routeAttributeOriginatorID, "path-information", "split",
	}
	for _, field := range scalarFields {
		if v, ok := attrTree.Get(field); ok {
			ledger.markValue(attrTree, field)
			attrBlock.Set(field, v)
		}
	}

	// Array attributes: value-or-array strips brackets, so re-wrap multi-word
	// values so SerializeTree writes `[a b]` rather than quoted `"a b"`.
	arrayFields := []string{
		routeAttributeASPath, routeAttributeCommunity, routeAttributeExtendedCommunity,
		routeAttributeLargeCommunity, routeAttributeClusterList, "labels",
	}
	for _, field := range arrayFields {
		if v, ok := attrTree.Get(field); ok {
			ledger.markValue(attrTree, field)
			attrBlock.Set(field, bracketMultiWord(v))
		}
	}

	mapIPv6RouteIPv4NextHop(prefix, attrBlock)

	// BGP Prefix-SID (RFC 8669) — inline-list parser stores bracketed values via Set().
	if v, ok := attrTree.Get("bgp-prefix-sid"); ok {
		ledger.markValue(attrTree, "bgp-prefix-sid")
		attrBlock.Set("bgp-prefix-sid", v)
	}

	// BGP Prefix-SID SRv6 (RFC 9252) — flex parser stores parenthesized content via Set/AppendValue.
	if v, ok := attrTree.GetFlex("bgp-prefix-sid-srv6"); ok {
		ledger.markValue(attrTree, "bgp-prefix-sid-srv6")
		attrBlock.Set("bgp-prefix-sid-srv6", v)
	}

	// Handle atomic-aggregate (flag attribute stored as "true").
	if v, ok := attrTree.Get("atomic-aggregate"); ok {
		ledger.markValue(attrTree, "atomic-aggregate")
		if v == configTrue {
			attrBlock.Set("atomic-aggregate", configTrue)
		}
	}

	// The generic attribute, "[0x20 0xc0 0x...]" -> "0x20 0xc0 0x...".
	if v, ok := attrTree.Get("attribute"); ok {
		ledger.markValue(attrTree, "attribute")
		migrated, err := migrateRawAttribute(v)
		if err != nil {
			return nil, fmt.Errorf("route %s: %w", prefix, err)
		}
		attrBlock.Set("attribute", migrated)
	}

	// ExaBGP `name <label>` is an internal display label never sent on the wire.
	if _, ok := attrTree.Get("name"); ok {
		ledger.markValue(attrTree, "name")
	}

	return attrBlock, nil
}

// bracketMultiWord wraps space-separated values in `[...]` when not already
// bracketed so SerializeTree writes a Ze list instead of a quoted string.
func bracketMultiWord(v string) string {
	if !strings.Contains(v, " ") {
		return v
	}
	if strings.HasPrefix(v, "[") {
		return v
	}
	var tb textbuf.Buffer
	return tb.Byte('[').Str(v).Byte(']').String()
}

// familyL2VPNVPLS and familyL2VPNEVPN are the two families whose ExaBGP field
// names addNLRI translates. They are values, never names: the registry renders
// the name each one is written under (family.MustRegister in the vpls and evpn
// plugins).
var (
	familyL2VPNVPLS = family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIVPLS}
	familyL2VPNEVPN = family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}
)

// addNLRI gives imported rows the same family fields and validation as native rows.
func addNLRI(update *config.Tree, familyName string, words []string) error {
	// Translate ExaBGP field names at the import boundary without mutating the
	// caller's slice. Both inline VPLS announcements and named or anonymous
	// blocks pass through here.
	words = slices.Clone(words)
	// A name no linked plugin registers carries no ExaBGP field names to
	// translate: it is passed on as written, for nlriconfig.Parse to judge.
	if fam, registered := family.LookupFamily(familyName); registered {
		// Every other family's NLRI fields are written in Ze's words already.
		switch fam {
		case familyL2VPNVPLS:
			for i := 0; i < len(words); {
				switch words[i] {
				case textparse.KWAdd, textparse.KWDel, textparse.KWEOR:
					i++
					continue
				case "route-distinguisher":
					words[i] = "rd"
				case "endpoint":
					words[i] = "ve-id"
				case "base":
					words[i] = "label-base"
				case "offset":
					words[i] = "ve-block-offset"
				case "size":
					words[i] = "ve-block-size"
				}
				if i+1 >= len(words) {
					break
				}
				i += 2
			}
		case familyL2VPNEVPN:
			if len(words) > 1 {
				switch strings.ToLower(words[1]) {
				case "ethernet-auto-discovery":
					words[1] = "ethernet-ad"
				case "mac-advertisement", "mac-ip-advertisement":
					words[1] = "mac-ip"
				case "multicast-etag":
					words[1] = "multicast"
				}
			}
		}
	}
	entry, err := nlriconfig.Parse(familyName, words)
	if err != nil {
		return fmt.Errorf("migrating %s route: %w", familyName, err)
	}
	update.AddListEntry("nlri", familyName, entry)
	return nil
}

func prefixWords(prefix string, attrTree *config.Tree, ledger *consumptionLedger) []string {
	words := []string{textparse.KWAdd}
	for _, qualifier := range []string{"rd", "label"} {
		if value, ok := attrTree.Get(qualifier); ok {
			ledger.markValue(attrTree, qualifier)
			words = append(words, qualifier, value)
		}
	}
	return append(words, prefix)
}

const routeAttributeWithdraw = "withdraw"

// copyRouteWatchdog migrates `watchdog NAME [withdraw]` onto the update tree.
// `withdraw` without `watchdog` changes nothing in ExaBGP and is an explicit
// no-op (docs/exabgp/exabgp-migration.md).
func copyRouteWatchdog(attrTree, update *config.Tree, ledger *consumptionLedger) {
	if _, held := attrTree.GetFlex(routeAttributeWithdraw); held {
		ledger.markValue(attrTree, routeAttributeWithdraw)
	}
	if wdName, ok := attrTree.Get("watchdog"); ok {
		ledger.markValue(attrTree, "watchdog")
		wdBlock := config.NewTree()
		wdBlock.Set("name", wdName)
		if _, held := attrTree.GetFlex(routeAttributeWithdraw); held {
			wdBlock.Set(routeAttributeWithdraw, configTrue)
		}
		update.SetContainer("watchdog", wdBlock)
	}
}

// isIPv6FlowCriterion reports whether a FlowSpec match criterion implies IPv6.
func isIPv6FlowCriterion(criterion, value string) bool {
	switch criterion {
	case exabgpFlowSource, exabgpFlowDestination:
		return strings.Contains(value, ":")
	case "source-ipv6", "destination-ipv6",
		flowspec.KwFlowLabel, flowspec.KwNextHeader, flowspec.KwTrafficClass:
		return true
	default:
		return false
	}
}

// checkExtCommunityAttr refuses an extended-community attribute holding an
// item ExaBGP refuses there (bridge.CheckExtendedCommunityList), so the
// migration stops rather than writing a route ExaBGP would never have sent.
func checkExtCommunityAttr(attrTree *config.Tree) error {
	value, ok := attrTree.Get(routeAttributeExtendedCommunity)
	if !ok {
		return nil
	}
	return bridge.CheckExtendedCommunityList(value)
}

// mapIPv6RouteIPv4NextHop rewrites the IPv4 next hop of an IPv6 route as its
// IPv4-mapped IPv6 address, as ExaBGP sends it (qa/encoding/extended-nexthop.ci:
// `next-hop 170.170.170.170` on an IPv6 route goes out as
// ::ffff:170.170.170.170; NLRICollection, bgp/message/update/nlri/collection.py
// at f9bfb853b, maps it on every IPv6 family whose next hop has no four octet
// form, VPN included). ze refuses a 4-octet next hop for IPv6 NLRI, so without
// this the route would never be sent; 4.2 and 5.0 sent the four octets, a
// malformed UPDATE (qa/bin/test_old_configs MALFORMED at f9bfb853b).
// RFC 2545 Section 3: the Length of Next Hop Network Address field "shall be
// set to 16, when only a global address is present, or 32 if a link-local
// address is also included in the Next Hop field". RFC 4798 Section 2: "The
// IPv4 address of the egress 6PE router MUST be encoded as an IPv4-mapped IPv6
// address in the BGP Next Hop field." A VPN route (rd set) is mapped too, the
// engine writing the zero RD before it: RFC 4659 Section 3.2.1.2, a VPN-IPv6
// address "whose 16-octet IPv6 address is encoded as an IPv4-mapped IPv6
// address [V6ADDR] containing the IPv4 address of the advertising BGP speaker".
func mapIPv6RouteIPv4NextHop(prefix string, attrBlock *config.Tree) {
	// ExaBGP takes a bare address as a host route (the upstream
	// extended-nexthop.conf writes `route DEAD:BEEF:...:BEEF next-hop ...`),
	// so only the address part decides the family.
	address, _, _ := strings.Cut(prefix, "/")
	routeAddr, err := netip.ParseAddr(address)
	if err != nil {
		return // A malformed prefix is the config loader's to refuse.
	}
	if !routeAddr.Is6() {
		return
	}
	value, ok := attrBlock.Get(routeAttributeNextHop)
	if !ok {
		return
	}
	nextHop, err := netip.ParseAddr(value)
	if err != nil {
		return // "self" and other keywords are not addresses.
	}
	if !nextHop.Is4() {
		return
	}
	attrBlock.Set(routeAttributeNextHop, netip.AddrFrom16(nextHop.As16()).String())
}

// detectRouteFamily determines the BGP address family from route characteristics.
// rd present → mpls-vpn, label present (no rd) → mpls-label, else → unicast.
// Family names match Ze's canonical SAFI strings registered via family.MustRegister.
func detectRouteFamily(isIPv6, hasRD, hasLabel bool) string {
	if hasRD && isIPv6 {
		return "ipv6/mpls-vpn"
	}
	if hasRD {
		return "ipv4/mpls-vpn"
	}
	if hasLabel && isIPv6 {
		return "ipv6/mpls-label"
	}
	if hasLabel {
		return "ipv4/mpls-label"
	}
	if isIPv6 {
		return familyIPv6Unicast
	}
	return familyIPv4Unicast
}

// flowRouteMatchable answers flowspec.ErrFlowSpecUnmatchable when the match
// block of an ExaBGP flow route names a combination no packet can match, and nil
// otherwise. ExaBGP's match keywords for the components involved are ze's own
// (configuration/grammar/tree/flow.py), so the core vocabulary resolves them.
//
// The migration holds the component types, not their operator lists, so it
// judges the combinations of types (ICMP beside a port or TCP flags). A route
// whose protocol or fragment values contradict a transport component is
// migrated, and ze refuses it when it loads the config.
func flowRouteMatchable(match *config.Tree, isIPv6 bool) error {
	if match == nil {
		return nil
	}
	present := make(map[flowspec.FlowComponentType]bool)
	for _, key := range match.Values() {
		val, _ := match.Get(key)
		criterion, _ := parseFlowMatchEntry(key, val)
		if t, ok := flowspec.KeywordComponentType(criterion); ok {
			present[t] = true
		}
	}
	afi := flowspec.AFIIPv4
	if isIPv6 {
		afi = flowspec.AFIIPv6
	}
	// The nil operator lookup: the migration holds types only.
	return flowspec.CheckMatchable(afi, func(t flowspec.FlowComponentType) bool { return present[t] }, nil)
}

// parseFlowMatchEntry splits a freeform entry into criterion and value.
// Freeform stores "keyword value" as key→"true", or "keyword" as key→"[ values ]".
func parseFlowMatchEntry(key, val string) (string, string) {
	if val == configTrue || val == "" {
		parts := strings.SplitN(key, " ", 2)
		if len(parts) == 2 {
			return parts[0], parts[1]
		}
		return key, ""
	}
	return key, val
}

// flowCriterionWithValues splits the ExaBGP freeform match at its source.
// Leave each term separate, including the brackets of a multi-term match.
func flowCriterionWithValues(criterion, value string, isIPv6 bool) []string {
	switch criterion {
	case exabgpFlowSource, exabgpFlowDestination:
		if isIPv6 {
			criterion += "-ipv6"
		} else {
			criterion += "-ipv4"
		}
	}
	return append([]string{criterion}, strings.Fields(value)...)
}

// convertFlexToUpdate converts flex container entries to update blocks.
// Flex SAFIs (mcast-vpn, mup) store entire route lines as strings via AppendValue().
// Each string contains both NLRI fields and path attributes intermixed.
// This function separates them into attribute { } and nlri { } blocks.
func convertFlexToUpdate(afi, safi string, values []string, dst *config.Tree) error {
	// Translate ExaBGP SAFI to Ze canonical SAFI for the family name in the
	// emitted nlri block. The family selects the schema used by addNLRI.
	var tb textbuf.Buffer
	fam := tb.Str(afi).Byte('/').Str(canonicalSAFI(safi)).String()

	for _, value := range values {
		attrs, nlriParts := splitFlexAttrs(value)
		if err := bridge.CheckExtendedCommunityList(attrs[routeAttributeExtendedCommunity]); err != nil {
			return fmt.Errorf("%s %s: %w", afi, safi, err)
		}

		update := config.NewTree()

		// Build attribute block
		attrBlock := config.NewTree()
		if _, ok := attrs["origin"]; !ok {
			attrBlock.Set("origin", "igp")
		}
		for k, v := range attrs {
			attrBlock.Set(k, v)
		}
		update.SetContainer("attribute", attrBlock)

		// Build nlri block with add operation keyword.
		nlriWords := normalizeFlexNLRIParts(afi, safi, nlriParts)
		if err := addNLRI(update, fam, append([]string{textparse.KWAdd}, nlriWords...)); err != nil {
			return err
		}

		dst.AddListEntry("update", "", update)
	}
	return nil
}

// normalizeFlexNLRIParts splits bracketed value tokens such as "[=80 =443]"
// (from parseFlexValue) into separate "[", elements, and "]" tokens for
// nlriconfig.Parse, and qualifies bare FlowSpec source/destination keywords
// with the route's AFI.
func normalizeFlexNLRIParts(afi, safi string, nlriParts []string) []string {
	isFlow := isFlowSAFI(safi)
	words := make([]string, 0, len(nlriParts))
	expectKey := true
	inBrackets := false
	for _, part := range nlriParts {
		if isBracketedToken(part) {
			words = append(words, "[")
			words = append(words, strings.Fields(part[1:len(part)-1])...)
			words = append(words, "]")
			expectKey = true
			inBrackets = false
			continue
		}
		if inBrackets {
			words = append(words, part)
			if part == "]" {
				inBrackets = false
				expectKey = true
			}
			continue
		}
		if !expectKey && part == "[" {
			words = append(words, part)
			inBrackets = true
			continue
		}
		if isFlow && expectKey {
			part = qualifyFlowPrefixKeyword(afi, part)
		}
		words = append(words, part)
		expectKey = !expectKey
	}
	return words
}

func isBracketedToken(token string) bool {
	if len(token) < 2 {
		return false
	}
	if !strings.HasPrefix(token, "[") {
		return false
	}
	return strings.HasSuffix(token, "]")
}

func isFlowSAFI(safi string) bool {
	switch canonicalSAFI(safi) {
	case safiFlow, "flow-vpn":
		return true
	default:
		return false
	}
}

func qualifyFlowPrefixKeyword(afi, keyword string) string {
	switch keyword {
	case exabgpFlowSource, exabgpFlowDestination:
		switch afi {
		case afiIPv4:
			return keyword + "-ipv4"
		case afiIPv6:
			return keyword + "-ipv6"
		}
	}
	return keyword
}

// splitFlexAttrs separates a flex value string into path attributes and NLRI fields.
// Returns a map of attribute key→value and a slice of NLRI tokens.
// Attribute values with brackets [..] or parens (..) have the delimiters stripped.
func splitFlexAttrs(value string) (map[string]string, []string) {
	tokens := tokenizeFlexValue(value)
	attrs := make(map[string]string)
	var nlriParts []string

	i := 0
	for i < len(tokens) {
		token := tokens[i]
		// Skip backslash continuations — artifacts from multiline ExaBGP config parsing
		if token == `\` {
			i++
			continue
		}
		if flexAttrKeywords[token] {
			// Path attribute — next token is its value
			i++
			if i < len(tokens) {
				attrValue := tokens[i]
				// Bracket values [val1 val2]: keep brackets for multi-value (Ze value-or-array syntax),
				// strip for single-value (no spaces inside brackets).
				if strings.HasPrefix(attrValue, "[") && strings.HasSuffix(attrValue, "]") {
					inner := attrValue[1 : len(attrValue)-1]
					if !strings.Contains(inner, " ") {
						// Single value inside brackets — strip them
						attrValue = inner
					}
					// Multi-value: keep brackets as-is for Ze "[ val1 val2 ]" syntax
				}
				// Paren values (val1 val2): ExaBGP grouping — strip parens, content is the value.
				// Flex syntax handles "key value key value" natively without outer brackets.
				if strings.HasPrefix(attrValue, "(") && strings.HasSuffix(attrValue, ")") {
					attrValue = attrValue[1 : len(attrValue)-1]
				}
				attrs[token] = strings.TrimSpace(attrValue)
			}
			i++
		} else {
			nlriParts = append(nlriParts, token)
			i++
		}
	}
	return attrs, nlriParts
}

// tokenizeFlexValue splits a flex value string into tokens, grouping bracketed [...]
// and parenthesized (...) sequences as single atomic tokens.
// The flex parser (parseFlex value mode) joins brackets/parens with their content,
// so "[target:10:10 mup:10:10]" may split into ["[target:10:10", "mup:10:10]"]
// after strings.Fields. This function regroups them.
func tokenizeFlexValue(s string) []string {
	fields := strings.Fields(s)
	var tokens []string

	i := 0
	for i < len(fields) {
		f := fields[i]

		switch {
		case strings.HasPrefix(f, "["):
			// Collect until matching ]
			var parts []string
			for i < len(fields) {
				parts = append(parts, fields[i])
				if strings.HasSuffix(fields[i], "]") {
					i++
					break
				}
				i++
			}
			tokens = append(tokens, textbuf.Join(parts, " "))
		case strings.HasPrefix(f, "("):
			// Collect until paren depth returns to 0
			var parts []string
			depth := 0
			for i < len(fields) {
				part := fields[i]
				parts = append(parts, part)
				depth += strings.Count(part, "(") - strings.Count(part, ")")
				i++
				if depth <= 0 {
					break
				}
			}
			tokens = append(tokens, textbuf.Join(parts, " "))
		default: // plain token — no grouping
			tokens = append(tokens, f)
			i++
		}
	}
	return tokens
}

// migrateRawAttribute answers ExaBGP's generic attribute, `[ 0x<code> 0x<flag>
// 0x<data> ]`, in the spelling of Ze's config file, the three words without
// the brackets. It reads the value with textparse.ParseRawAttribute, the
// reader Ze's config file loads it with, so a value Ze would refuse at load
// (flags RFC 4271 Section 4.3 forbids a sender, a malformed value of a typed
// code) is refused here, naming the ExaBGP statement, rather than written into
// a config that will not load.
func migrateRawAttribute(value string) (string, error) {
	raw, err := textparse.ParseRawAttribute(value)
	if err != nil {
		return "", fmt.Errorf("ExaBGP attribute %s cannot be migrated: %w; correct it in the ExaBGP configuration and migrate again", value, err)
	}
	var tb textbuf.Buffer
	tb.Str("0x").Hex([]byte{raw.Code}).Str(" 0x").Hex([]byte{raw.Flags}).Str(" 0x").Hex(raw.Value)
	return tb.String(), nil
}
