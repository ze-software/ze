// Design: docs/architecture/plugin/rib-storage-design.md -- shared Adj-RIB-In and pre-policy query filters and row helpers
// Related: rib_commands.go -- Adj-RIB-In route and status command handlers
// Related: pre_policy_view.go -- pre-policy route query handler
package adj_rib_in

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/netip"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/ribinspect"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/aspathmatch"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/attrmatch"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// Limit key names added by the show rib shared set and BGP provider.
const (
	limitKeyLonger        = ribrows.KeyLonger
	limitKeyNextHop       = ribrows.KeyNextHop
	limitKeyTable         = ribrows.KeyTable
	limitKeyTableID       = ribrows.KeyTableID
	limitKeyPath          = "path"
	limitKeyRegexp        = "regexp"
	limitKeyCommunity     = "community"
	limitKeyCommunityList = ribinspect.FilterCommunityList
	limitKeyASPathList    = ribinspect.FilterASPathList
	limitKeyOrigin        = "origin"
	limitKeyRPKI          = "rpki"
	limitKeyStale         = "stale"
)

// Core show rib row keys written beside routeKeyPrefix, routeKeyFamily, and
// routeKeyNextHop (internal/core/rib/ribrows/row.go).
// enumeration: exempt (these are the JSON keys and fixed values of a show rib row; interface is a row key and bgp the row's protocol, not plugin names).
const (
	rowKeyProtocol     = "protocol"
	rowKeySelected     = "selected"
	rowKeyInterface    = "interface"
	rowKeyDistance     = "distance"
	rowKeyMetric       = "metric"
	rowKeyAge          = "age"
	rowKeyTable        = "table"
	rowKeyRouteType    = "route-type"
	rowKeyHidden       = "hidden"
	rowKeyHiddenReason = "hidden-reason"
	rowKeyECMPPaths    = "ecmp-paths"

	protocolNameBGP                  = "bgp"
	rowTableDefault                  = "default"
	hiddenReasonValidationIneligible = "validation-ineligible"
	hiddenReasonImportPolicyDenied   = "import-policy-denied"

	showRIBBGPCmd    = "ze show rib bgp"
	pipeOpReceived   = "received"
	fixShowRIBAdjIn  = "ze show rib bgp | limit peer <peer> | limit family <afi/safi> | adj-rib-in"
	fixShowRIBPrePol = "ze show rib bgp | limit peer <peer> | limit family <afi/safi> | pre-policy"
)

// adjRIBInAttrFilters holds the attribute-based `| limit` predicates shared by
// `| adj-rib-in` and `| pre-policy`. NOT safe for concurrent use: one query
// walk owns its instance and reuses its matcher and evaluator scratch buffers.
type adjRIBInAttrFilters struct {
	nextHopAddr   netip.Addr
	hasPath       bool
	pathPattern   aspathmatch.Pattern
	regexpMatcher *aspathmatch.RegexpMatcher
	communities   []attribute.Community
	hasOrigin     bool
	origin        attribute.Origin
	listFilters   []*ribinspect.ListFilter
	eval          ribinspect.Evaluator
}

// isRepeatableLimitKey reports whether key may appear more than once on a
// query line (combined with AND semantics, matching bgp-rib).
func isRepeatableLimitKey(key string) bool {
	switch key {
	case limitKeyCommunity, limitKeyCommunityList, limitKeyASPathList:
		return true
	default:
		return false
	}
}

// needsAttrBytes reports whether any active attribute predicate needs the
// route's raw wire path-attributes bytes.
func (f *adjRIBInAttrFilters) needsAttrBytes() bool {
	if f.hasPath {
		return true
	}
	if f.regexpMatcher != nil {
		return true
	}
	if len(f.communities) > 0 {
		return true
	}
	if f.hasOrigin {
		return true
	}
	return len(f.listFilters) > 0
}

// matchesWireAttrs evaluates every active attribute predicate against raw wire
// path attributes. When asn4Known is true, asn4 specifies whether AS_PATH uses
// 4-octet ASNs; when false, wireAttrsASPath infers 4-octet vs 2-octet framing.
func (f *adjRIBInAttrFilters) matchesWireAttrs(attrBytes []byte, asn4Known, asn4 bool) (bool, error) {
	if f.hasOrigin {
		if !attrmatch.WireAttrsMatchOrigin(attrBytes, f.origin) {
			return false, nil
		}
	}
	for _, comm := range f.communities {
		if !attrmatch.WireAttrsContainCommunity(attrBytes, comm) {
			return false, nil
		}
	}
	asn2 := !asn4
	asn2Known := asn4Known
	if f.hasPath || f.regexpMatcher != nil {
		asPath, inferredASN2, err := wireAttrsASPath(attrBytes, asn4Known, asn4)
		if err != nil {
			return false, err
		}
		if !asn2Known {
			asn2 = inferredASN2
			asn2Known = true
		}
		if f.hasPath && !f.pathPattern.Matches(asPath) {
			return false, nil
		}
		if f.regexpMatcher != nil && !f.regexpMatcher.Matches(asPath) {
			return false, nil
		}
	}
	if len(f.listFilters) > 0 {
		if !asn2Known {
			asn2 = wireAttrsIsASN2(attrBytes)
		}
		for _, lf := range f.listFilters {
			matched, err := f.eval.MatchesWireAttrs(lf, attrBytes, asn2)
			if err != nil {
				return false, err
			}
			if !matched {
				return false, nil
			}
		}
	}
	return true, nil
}

// parseAttrLimit parses one shared or BGP attribute `| limit` key into dst,
// refusing any unrecognized key with view's unsupported-key operator error.
func parseAttrLimit(view, key, val string, definitions *policy.Registry, dst *adjRIBInAttrFilters) error {
	switch key {
	case limitKeyNextHop:
		addr, err := netip.ParseAddr(val)
		if err != nil {
			return opererr.Wrap(err,
				"invalid IP address "+strconv.Quote(val)+" for limit next-hop",
				"limit next-hop expects an IPv4 or IPv6 host address",
				showRIBLimitFix(limitKeyNextHop, "192.0.2.1", view),
			)
		}
		dst.nextHopAddr = addr
		return nil
	case limitKeyPath:
		pattern, problem := aspathmatch.ParsePattern(val)
		if problem != "" {
			return opererr.New(
				problem,
				"| limit path matches AS_PATH segments against a comma-separated ASN sequence with optional ^ and $ anchors",
				showRIBLimitFix(limitKeyPath, "65001", view),
			)
		}
		dst.hasPath = true
		dst.pathPattern = pattern
		return nil
	case limitKeyRegexp:
		re, err := aspathmatch.CompileRegexp(val)
		if err != nil {
			return opererr.Wrap(err,
				err.Error(),
				"| limit regexp takes an RE2 regular expression over decimal AS numbers, where _ matches start, end or space",
				showRIBLimitFix(limitKeyRegexp, "_65001_", view),
			)
		}
		dst.regexpMatcher = aspathmatch.NewRegexpMatcher(re)
		return nil
	case limitKeyCommunity:
		comm, err := attribute.ParseCommunity(val)
		if err != nil {
			return opererr.Wrap(err,
				"invalid community "+strconv.Quote(val),
				"| limit community expects ASN:value, a 32-bit integer, hex, or a well-known community name",
				showRIBLimitFix(limitKeyCommunity, "65000:100", view),
			)
		}
		dst.communities = append(dst.communities, attribute.Community(comm))
		return nil
	case limitKeyOrigin:
		origin, ok := attrmatch.ParseOrigin(val)
		if !ok {
			return opererr.New(
				"invalid ORIGIN "+strconv.Quote(val),
				"| limit origin accepts igp, egp, or incomplete",
				showRIBLimitFix(limitKeyOrigin, "igp", view),
			)
		}
		dst.hasOrigin = true
		dst.origin = origin
		return nil
	case limitKeyCommunityList, limitKeyASPathList:
		kind, ok := ribinspect.ParseListKind(key)
		if !ok {
			panic("BUG: adj_rib_in: unexpected list filter key " + key)
		}
		filter, err := ribinspect.CompileListFilter(definitions, kind, val, view)
		if err != nil {
			return err
		}
		dst.listFilters = append(dst.listFilters, filter)
		return nil
	default:
		if view == pipeOpPrePolicy {
			return opererr.New(
				"unsupported pre-policy limit key "+strconv.Quote(key),
				"Pre-policy route queries support peer, asn, family, prefix, exact, covering, longest-match, longer, next-hop, table, table-id, path, regexp, community, community-list, as-path-list, and origin",
				fixShowRIBPrePol,
			)
		}
		return opererr.New(
			"unsupported Adj-RIB-In limit key "+strconv.Quote(key),
			"Adj-RIB-In route queries support peer, asn, family, prefix, exact, covering, longest-match, longer, next-hop, table, table-id, path, regexp, community, community-list, as-path-list, origin, and rpki",
			fixShowRIBAdjIn,
		)
	}
}

// parseRPKILimit parses a `| limit rpki` value into its adj_rib_in validation
// state constant.
func parseRPKILimit(val string) (uint8, error) {
	switch strings.ToLower(val) {
	case ribevents.ValidationStateWordValid:
		return ValidationValid, nil
	case ribevents.ValidationStateWordNotFound:
		return ValidationNotFound, nil
	case ribevents.ValidationStateWordInvalid:
		return ValidationInvalid, nil
	default:
		return 0, opererr.New(
			"invalid RPKI validation state "+strconv.Quote(val),
			"| limit rpki accepts valid, invalid, or not-found",
			showRIBLimitFix(limitKeyRPKI, ribevents.ValidationStateWordValid, pipeOpAdjRIBIn),
		)
	}
}

// rpkiDisabledRefusal refuses `| limit rpki` when RPKI origin validation is
// not enabled, matching bgp-rib's validateRPKIStages refusal.
func rpkiDisabledRefusal() error {
	return opererr.New(
		"no path carries an RFC 6811 validation state",
		"Origin validation is not enabled.",
		"Configure an RTR cache server under bgp { rpki { } } to enable RPKI origin validation",
	)
}

// appendCLIValue writes val into tb, quoting it when it contains whitespace so
// rebuilt command lines remain valid single-token arguments.
func appendCLIValue(tb *textbuf.Buffer, val string) {
	if strings.ContainsAny(val, " \t") {
		tb.Quoted(val)
		return
	}
	tb.Str(val)
}

// showRIBLimitFix formats `ze show rib bgp | limit <key> <example> | <view>`.
func showRIBLimitFix(key, example, view string) string {
	var tb textbuf.Buffer
	tb.Str(showRIBBGPCmd).Str(" | limit ").Str(key).Byte(' ')
	appendCLIValue(&tb, example)
	tb.Str(" | ").Str(view)
	return tb.String()
}

// rebuildShowRIBLine builds a living `ze show rib bgp` command line placing
// every `| limit` operation from pipes before targetView, and preserving any
// trailing `| first`, `| last`, or `| match` operations after targetView when
// includePostOps is true.
func rebuildShowRIBLine(pipes []sdk.PipeOperation, targetView string, includePostOps bool) string {
	var tb textbuf.Buffer
	tb.Str(showRIBBGPCmd)
	for _, op := range pipes {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		if len(op.Args) != 2 {
			continue
		}
		tb.Str(" | limit ").Str(op.Args[0]).Byte(' ')
		appendCLIValue(&tb, op.Args[1])
	}
	if targetView != "" {
		tb.Str(" | ").Str(targetView)
	}
	if includePostOps {
		for _, op := range pipes {
			name := strings.ToLower(op.Name)
			switch name {
			case pipeOpFirst, pipeOpLast:
				if len(op.Args) == 1 {
					tb.Str(" | ").Str(name).Byte(' ')
					appendCLIValue(&tb, op.Args[0])
				}
			case pipeOpMatch:
				if len(op.Args) > 0 {
					tb.Str(" | ").Str(name).Byte(' ')
					appendCLIValue(&tb, strings.Join(op.Args, " "))
				}
			}
		}
	}
	return tb.String()
}

// unsupportedSharedViewRefusal refuses one of show rib's shared views
// (hidden, best, ecmp, totals, histogram) on | adj-rib-in or | pre-policy,
// pointing to the living `ze show rib bgp | <op>` line instead of claiming
// show rib does not declare the operation.
func unsupportedSharedViewRefusal(view, opName string, pipes []sdk.PipeOperation) error {
	var problem, why textbuf.Buffer
	problem.Str("show rib bgp | ").Str(view).Str(" does not support | ").Str(opName)
	why.Str("| ").Str(opName).Str(" is a show rib view answered by bgp-rib, not by | ").Str(view)
	return opererr.New(problem.String(), why.String(), rebuildShowRIBLine(pipes, opName, false))
}

// missingFactLimitRefusal builds the C-1 / AC-16 refusal for `| limit stale`
// on both Adj-RIB-In views and `| limit rpki` on `| pre-policy`, whose store
// lacks that fact and whose one fix is the living `| received` line.
func missingFactLimitRefusal(view, key string, pipes []sdk.PipeOperation) error {
	var problem textbuf.Buffer
	problem.Str("| limit ").Str(key).Str(" cannot narrow show rib bgp | ").Str(view)
	why := "This view holds no fact for | limit " + key + "; query | received instead"
	switch key {
	case limitKeyStale:
		if view == pipeOpPrePolicy {
			why = "The pre-policy store holds no graceful-restart stale level, which bgp-rib keeps for received paths under | received"
		} else {
			why = "The Adj-RIB-In store holds no graceful-restart stale level, which bgp-rib keeps for received paths under | received"
		}
	case limitKeyRPKI:
		why = "The pre-policy store holds no RFC 6811 validation state, which the receive store records after import and | received answers"
	}
	return opererr.New(problem.String(), why, rebuildShowRIBLine(pipes, pipeOpReceived, false))
}

// undeclaredShowRIBOperationRefusal builds the generic undeclared-operation
// refusal matching internal/component/command's undeclaredOperationRefusal for
// show rib (Spec 11 C-2, AC-6).
func undeclaredShowRIBOperationRefusal(opName string) error {
	var problem, why textbuf.Buffer
	problem.Str("unknown pipe filter for show rib: ").Str(opName)
	why.Str("show rib declares no pipe operation named ").Str(opName).
		Str(", and no generic pipe operation has that name")
	return opererr.New(problem.String(), why.String(), `show command help "show rib"`)
}

// selectionUnavailableRefusal builds the C-3 / AC-17 refusal when
// request bgp rib query-selected fails to answer BGP selection state for
// `| adj-rib-in`. Timeouts offer the operator's command line to retry; all
// other causes (stopped bgp-rib, wrong status, decode or count mismatch) offer
// `ze doctor`.
func selectionUnavailableRefusal(err error, pipes []sdk.PipeOperation) error {
	fix := "ze doctor"
	if selErr, ok := errors.AsType[*ribinspect.SelectionQueryError](err); ok && selErr.Kind == ribinspect.SelectionFailureTimeout {
		fix = rebuildShowRIBLine(pipes, pipeOpAdjRIBIn, true)
	} else if errors.Is(err, context.DeadlineExceeded) {
		fix = rebuildShowRIBLine(pipes, pipeOpAdjRIBIn, true)
	}
	return opererr.Wrap(err,
		"the BGP selection of the stored paths could not be read",
		err.Error(),
		fix,
	)
}

// wireAttrsASPath extracts and flattens the AS_PATH (reconciling AS4_PATH when
// 2-byte ASNs are present) from raw wire path attributes, and reports whether
// the AS_PATH uses 2-octet framing. Returns nil, false, nil when no AS_PATH
// attribute is present.
func wireAttrsASPath(attrBytes []byte, asn4Known, asn4 bool) ([]uint32, bool, error) {
	if len(attrBytes) == 0 {
		return nil, false, nil
	}
	var asPathRaw, as4PathRaw []byte
	iter := attribute.NewAttrIterator(attrBytes)
	for {
		code, _, raw, more := iter.Next()
		if !more {
			break
		}
		if code == attribute.AttrASPath {
			asPathRaw = raw
			continue
		}
		if code == attribute.AttrAS4Path {
			as4PathRaw = raw
		}
	}
	if len(asPathRaw) == 0 {
		return nil, len(as4PathRaw) > 0, nil
	}
	if asn4Known {
		if asn4 {
			flat, err := aspathmatch.FlattenWireASPath(asPathRaw, true)
			return flat, false, err
		}
		flat, err := flattenASN2WithAS4(asPathRaw, as4PathRaw)
		return flat, true, err
	}
	if len(as4PathRaw) > 0 {
		flat, err := flattenASN2WithAS4(asPathRaw, as4PathRaw)
		return flat, true, err
	}
	if flat, err := aspathmatch.FlattenWireASPath(asPathRaw, true); err == nil {
		return flat, false, nil
	}
	flat, err := aspathmatch.FlattenWireASPath(asPathRaw, false)
	return flat, err == nil, err
}

// flattenASN2WithAS4 parses a 2-octet AS_PATH and merges any RFC 6793 AS4_PATH.
func flattenASN2WithAS4(asPathRaw, as4PathRaw []byte) ([]uint32, error) {
	asPath, err := attribute.ParseASPath(asPathRaw, false)
	if err != nil {
		return nil, err
	}
	if len(as4PathRaw) > 0 {
		if as4Path, err := attribute.ParseAS4Path(as4PathRaw); err == nil {
			asPath = attribute.MergeAS4Path(asPath, as4Path)
		}
	}
	return aspathmatch.FlattenASPath(asPath), nil
}

// asPathWireFramingValid checks whether raw AS_PATH bytes form a valid sequence
// of segments at asnSize (4 or 2) octets per ASN without allocating.
func asPathWireFramingValid(data []byte, asnSize int) bool {
	offset := 0
	totalASNs := 0
	for offset < len(data) {
		if offset+2 > len(data) {
			return false
		}
		segType := attribute.ASPathSegmentType(data[offset])
		count := int(data[offset+1])
		offset += 2
		if segType < attribute.ASSet {
			return false
		}
		if segType > attribute.ASConfedSet {
			return false
		}
		totalASNs += count
		if totalASNs > attribute.MaxASPathTotalLength {
			return false
		}
		needed := count * asnSize
		if offset+needed > len(data) {
			return false
		}
		offset += needed
	}
	return true
}

// wireAttrsIsASN2 reports whether raw wire path attributes appear to carry a
// 2-octet AS_PATH (either accompanied by AS4_PATH or unparseable as 4-octet).
func wireAttrsIsASN2(attrBytes []byte) bool {
	if len(attrBytes) == 0 {
		return false
	}
	var asPathRaw, as4PathRaw []byte
	iter := attribute.NewAttrIterator(attrBytes)
	for {
		code, _, raw, more := iter.Next()
		if !more {
			break
		}
		if code == attribute.AttrASPath {
			asPathRaw = raw
			continue
		}
		if code == attribute.AttrAS4Path {
			as4PathRaw = raw
		}
	}
	if len(as4PathRaw) > 0 {
		return true
	}
	if len(asPathRaw) == 0 {
		return false
	}
	if asPathWireFramingValid(asPathRaw, 4) {
		return false
	}
	return asPathWireFramingValid(asPathRaw, 2)
}

// wireAttrsMED returns the MULTI_EXIT_DISC (RFC 4271 Section 5.1.4) carried in
// raw wire path attributes, or false when absent or malformed.
func wireAttrsMED(attrBytes []byte) (uint32, bool) {
	if len(attrBytes) == 0 {
		return 0, false
	}
	iter := attribute.NewAttrIterator(attrBytes)
	for {
		code, _, raw, more := iter.Next()
		if !more {
			break
		}
		if code == attribute.AttrMED {
			if len(raw) != 4 {
				return 0, false
			}
			return binary.BigEndian.Uint32(raw), true
		}
	}
	return 0, false
}

// decodeWireNextHop decodes the primary next-hop IP address from raw MP_REACH
// next-hop bytes and/or raw wire path attributes (AttrNextHop).
func decodeWireNextHop(fam family.Family, nhBytes, attrBytes []byte) (netip.Addr, bool) {
	if len(nhBytes) > 0 {
		profile := attribute.MPNextHopProfile(attribute.AFI(fam.AFI), attribute.SAFI(fam.SAFI))
		if hops, err := profile.DecodeNextHops(attribute.AFI(fam.AFI), nhBytes); err == nil && hops.Len() != 0 {
			return hops.Slice()[0], true
		}
	}
	if len(attrBytes) > 0 {
		_, _, raw, found := attribute.AttrFind(attrBytes, attribute.AttrNextHop)
		if found && len(raw) == 4 {
			if addr, ok := netip.AddrFromSlice(raw); ok {
				return addr, true
			}
		}
	}
	return netip.Addr{}, false
}

// rawRouteNextHop decodes the primary next-hop address of a stored RawRoute.
func rawRouteNextHop(rt *RawRoute, attrBytes []byte) (netip.Addr, bool) {
	var nhBytes []byte
	if rt.NHopHex != "" {
		if decoded, err := hex.DecodeString(rt.NHopHex); err == nil {
			nhBytes = decoded
		}
	}
	return decodeWireNextHop(rt.Family, nhBytes, attrBytes)
}

// rawRouteAttrBytes decodes rt.AttrHex when non-empty.
func rawRouteAttrBytes(rt *RawRoute) ([]byte, error) {
	if rt.AttrHex == "" {
		return nil, nil
	}
	return hex.DecodeString(rt.AttrHex)
}

// prefixContainedIn reports whether routePfx is valid and contained within (or
// equal to) container.
func prefixContainedIn(routePfx, container netip.Prefix) bool {
	if !routePfx.IsValid() {
		return false
	}
	if !container.Contains(routePfx.Addr()) {
		return false
	}
	return routePfx.Bits() >= container.Bits()
}

// countEnvelopeRows computes the E-5 envelope counters (`routes-total`,
// `prefixes-total`, `routes-selected`) over rows using ribrows.Counter. When
// selectedKnown is false (the pre-policy view), routesSelected is always nil
// (JSON null), including for an empty row list.
func countEnvelopeRows(rows []map[string]any, selectedKnown bool) (routesTotal int, prefixesTotal, routesSelected any) {
	var counter ribrows.Counter
	var familyScratch, prefixScratch []byte
	for _, row := range rows {
		family, _ := row[routeKeyFamily].(string)
		prefix, _ := row[routeKeyPrefix].(string)
		sel := ribrows.SelectionUnspecified
		if selectedKnown {
			if b, ok := row[rowKeySelected].(bool); ok {
				if b {
					sel = ribrows.SelectionSelected
				} else {
					sel = ribrows.SelectionNotSelected
				}
			}
		}
		familyScratch = append(familyScratch[:0], family...)
		prefixScratch = append(prefixScratch[:0], prefix...)
		counter.Count(familyScratch, prefixScratch, sel)
	}
	routesTotal = counter.RoutesTotal()
	if pfxCount, ok := counter.PrefixesTotal(); ok {
		prefixesTotal = pfxCount
	}
	if selectedKnown {
		if selCount, ok := counter.RoutesSelected(); ok {
			routesSelected = selCount
		}
	}
	return routesTotal, prefixesTotal, routesSelected
}

// holdsTableID reports whether the received routes sit in the table a
// `| limit table-id` value numbers. They all sit in the main table.
func holdsTableID(value string) bool {
	return value == textbuf.StringUint32(networkinstance.DefaultTableID)
}
