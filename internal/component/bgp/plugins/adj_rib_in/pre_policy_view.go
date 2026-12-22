// Design: docs/architecture/plugin/rib-storage-design.md -- opt-in pre-import routes.
// Design: docs/architecture/api/commands.md -- unified show rib route row layout and nested BGP attributes
package adj_rib_in

import (
	"cmp"
	"encoding/hex"
	"encoding/json"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/format"
	"github.com/ze-software/ze/internal/component/bgp/importobserve"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// coverageStatusComplete is the coverage status of a family whose retained
// paths are all present; the answer's "complete" summary tests every family
// for it.
const coverageStatusComplete = "complete"

type prePolicySelection struct {
	// peerFilter is the line's peer selector (the request's peer, or its
	// `| limit peer` or `| limit asn`), "" for every peer, and peerSel that
	// selector parsed once, nil when peerFilter is "". admitsPeer reads both,
	// as for the received routes, so every selector form (a name, an address,
	// a list, a glob, `as<N>`, a `!` exclusion) selects alike in both views.
	peerFilter       string
	peerSel          *selector.Selector
	family           family.Family
	hasPrefix        bool
	prefixFilter     netip.Prefix
	prefixRaw        string
	longerFilter     netip.Prefix
	exactFilter      netip.Prefix
	coveringAddr     netip.Addr
	longestMatchAddr netip.Addr
	emptyTable       bool
	attrFilters      adjRIBInAttrFilters
	postOps          []rowPostOp
	countOnly        bool
}

// admitsSession reports whether the selection admits the observed session
// source, by its address, its configured name and its negotiated remote AS.
func (s *prePolicySelection) admitsSession(source importobserve.Session) bool {
	// The config refuses an empty peer name (validatePeerName), so an empty
	// Name is the observation's one spelling of a session with no name.
	src := routeSource{address: source.Address, name: source.Name, nameKnown: source.Name != ""}
	src.as, src.asKnown = source.AS.ASN()
	return admitsPeer(s.peerFilter, s.peerSel, src)
}

// admitsWatched reports whether the selection admits a watched peer no
// session was observed for, by the key it is watched under (name): its
// address when the key is one (addr), else its name. No session told its
// remote AS, so `as<N>` never admits it and `!as<N>` always does.
func (s *prePolicySelection) admitsWatched(name string, addr netip.Addr) bool {
	src := routeSource{address: addr}
	if !addr.IsValid() {
		src.name, src.nameKnown = name, true
	}
	return admitsPeer(s.peerFilter, s.peerSel, src)
}

func matchesConfiguredPeer(name string, addr netip.Addr, source importobserve.Session) bool {
	if name == source.Name {
		return true
	}
	return addr.IsValid() && addr == source.Address
}

func readPrePolicySelection(peer string, pipes []sdk.PipeOperation, definitions *policy.Registry) (prePolicySelection, error) {
	selection := prePolicySelection{peerFilter: peer}
	if selection.peerFilter == "*" {
		selection.peerFilter = ""
	}
	// pipePeer is the peer selection a `| limit peer` or `| limit asn` of this
	// line already made: a line selects its peers once, as in the RIB.
	pipePeer := ""
	seenLimit := make(map[string]struct{}, len(pipes))
	for _, pipe := range pipes {
		name := strings.ToLower(pipe.Name)
		switch name {
		case pipeOpPrePolicy, pipeOpAdjRIBIn, pipeOpDepth, pipeOpRecursive:
			continue
		case pipeOpLimit:
			if len(pipe.Args) != 2 {
				return prePolicySelection{}, opererr.New(
					"pre-policy limit filter requires a key and a value",
					"Use | limit <key> <value> with a supported show rib bgp limit key",
					fixShowRIBPrePol,
				)
			}
			key := strings.ToLower(pipe.Args[0])
			value := pipe.Args[1]
			if !isRepeatableLimitKey(key) {
				if _, repeated := seenLimit[key]; repeated {
					return prePolicySelection{}, opererr.New(
						"use the pre-policy "+key+" filter once",
						"Each pre-policy | limit key may appear at most once on a query",
						fixShowRIBPrePol,
					)
				}
				seenLimit[key] = struct{}{}
			}
			switch key {
			case routeKeyPeer, limitKeyASN:
				peerSelector, err := readPeerLimit(pipeOpPrePolicy, key == limitKeyASN, value, pipePeer)
				if err != nil {
					return prePolicySelection{}, err
				}
				pipePeer = peerSelector
				selection.peerFilter = peerSelector
				if peerSelector == "*" {
					selection.peerFilter = ""
				}
			case routeKeyFamily:
				fam, ok := family.LookupFamily(value)
				if !ok {
					return prePolicySelection{}, opererr.New(
						"unknown address family "+strconv.Quote(value),
						"Use a registered AFI/SAFI such as ipv4/unicast or ipv6/unicast",
						showRIBLimitFix(routeKeyFamily, "ipv4/unicast", pipeOpPrePolicy),
					)
				}
				selection.family = fam
			case routeKeyPrefix:
				if value == "" {
					return prePolicySelection{}, opererr.New(
						"invalid prefix \"\"",
						"limit prefix expects a CIDR prefix or leading prefix text such as 192.0.2.0/24 or 192.0.2.",
						showRIBLimitFix(routeKeyPrefix, "192.0.2.0/24", pipeOpPrePolicy),
					)
				}
				selection.hasPrefix = true
				selection.prefixRaw = value
				if pfx, err := netip.ParsePrefix(value); err == nil {
					selection.prefixFilter = pfx.Masked()
				}
			case limitKeyLonger:
				pfx, err := netip.ParsePrefix(value)
				if err != nil {
					return prePolicySelection{}, opererr.Wrap(err,
						"invalid prefix "+strconv.Quote(value)+" for limit longer",
						"limit longer expects CIDR notation such as 10.0.0.0/8",
						showRIBLimitFix(limitKeyLonger, "10.0.0.0/8", pipeOpPrePolicy),
					)
				}
				selection.longerFilter = pfx.Masked()
			case limitKeyExact:
				prefix, err := netip.ParsePrefix(value)
				if err != nil {
					return prePolicySelection{}, opererr.Wrap(err,
						"invalid prefix for pre-policy route filter "+strconv.Quote(value),
						"limit exact expects CIDR notation such as 192.0.2.0/24",
						showRIBLimitFix(limitKeyExact, "192.0.2.0/24", pipeOpPrePolicy),
					)
				}
				selection.exactFilter = prefix.Masked()
			case limitKeyCovering:
				addr, err := netip.ParseAddr(value)
				if err != nil {
					return prePolicySelection{}, opererr.Wrap(err,
						"invalid IP address "+strconv.Quote(value)+" for limit covering",
						"limit covering expects an IPv4 or IPv6 host address",
						showRIBLimitFix(limitKeyCovering, "192.0.2.1", pipeOpPrePolicy),
					)
				}
				selection.coveringAddr = addr
			case limitKeyLongestMatch:
				addr, err := netip.ParseAddr(value)
				if err != nil {
					return prePolicySelection{}, opererr.Wrap(err,
						"invalid IP address "+strconv.Quote(value)+" for limit longest-match",
						"limit longest-match expects an IPv4 or IPv6 host address",
						showRIBLimitFix(limitKeyLongestMatch, "192.0.2.1", pipeOpPrePolicy),
					)
				}
				selection.longestMatchAddr = addr
			case limitKeyTable:
				if value != rowTableDefault {
					selection.emptyTable = true
				}
			case limitKeyTableID:
				if !holdsTableID(value) {
					selection.emptyTable = true
				}
			case limitKeyStale, limitKeyRPKI:
				return prePolicySelection{}, missingFactLimitRefusal(pipeOpPrePolicy, key, pipes)
			default:
				if err := parseAttrLimit(pipeOpPrePolicy, key, value, definitions, &selection.attrFilters); err != nil {
					return prePolicySelection{}, err
				}
			}
		case pipeOpCount:
			selection.countOnly = true
		case pipeOpFirst:
			n, err := parsePositiveCountArg(pipeOpFirst, pipe.Args, "ze show rib bgp | pre-policy | first 10")
			if err != nil {
				return prePolicySelection{}, err
			}
			selection.postOps = append(selection.postOps, rowPostOp{kind: rowPostOpFirst, n: n})
		case pipeOpLast:
			n, err := parsePositiveCountArg(pipeOpLast, pipe.Args, "ze show rib bgp | pre-policy | last 10")
			if err != nil {
				return prePolicySelection{}, err
			}
			selection.postOps = append(selection.postOps, rowPostOp{kind: rowPostOpLast, n: n})
		case pipeOpMatch:
			if len(pipe.Args) == 0 {
				return prePolicySelection{}, opererr.New(
					"match requires a search pattern",
					"Supply text or a regular expression after | match",
					"ze show rib bgp | pre-policy | match 192.0.2",
				)
			}
			selection.postOps = append(selection.postOps, rowPostOp{
				kind:    rowPostOpMatch,
				pattern: strings.Join(pipe.Args, " "),
			})
		case ribrows.ViewBest, ribrows.ViewHidden, ribrows.ViewECMP, ribrows.ViewTotals, ribrows.ViewHistogram:
			return prePolicySelection{}, unsupportedSharedViewRefusal(pipeOpPrePolicy, name, pipes)
		default:
			return prePolicySelection{}, undeclaredShowRIBOperationRefusal(pipe.Name)
		}
	}
	if selection.peerFilter != "" {
		selection.peerSel = selector.ParseDefault(selection.peerFilter)
	}
	return selection, nil
}

type prePolicyView struct {
	coverage []map[string]any
	paths    []prePolicyViewPath
}

type prePolicyViewPath struct {
	peer   importobserve.Session
	family family.Family
	key    prePolicyPathKey
	path   prePolicyPath
	prefix netip.Prefix
}

func (s *prePolicyStore) snapshot(selection *prePolicySelection) (prePolicyView, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.config.peers) == 0 {
		return prePolicyView{}, opererr.New(
			"pre-policy routes are disabled; configure bgp pre-policy-rib peer <name> family <afi/safi>",
			"Pre-policy route retention is opt-in and no peer or family is configured under bgp pre-policy-rib",
			"ze show rib bgp | adj-rib-in",
		)
	}
	view := prePolicyView{coverage: make([]map[string]any, 0)}
	type sourceFamily struct {
		owner  uint64
		family family.Family
	}
	seen := make(map[sourceFamily]struct{})
	for name, families := range s.config.peers {
		var watchedAddr netip.Addr
		if parsed, err := netip.ParseAddr(name); err == nil {
			watchedAddr = parsed
		}
		for fam := range families {
			if selection.family != (family.Family{}) && selection.family != fam {
				continue
			}
			matched := false
			for _, session := range s.sessions {
				if !matchesConfiguredPeer(name, watchedAddr, session.source) {
					continue
				}
				matched = true
				if !selection.admitsSession(session.source) {
					continue
				}
				source := sourceFamily{owner: session.source.Owner, family: fam}
				if _, already := seen[source]; !already {
					if err := view.addSession(session, fam, selection); err != nil {
						return prePolicyView{}, err
					}
					seen[source] = struct{}{}
				}
			}
			if !matched && selection.admitsWatched(name, watchedAddr) {
				entry := map[string]any{routeKeyFamily: fam.String(), "status": "no-observed-session"}
				if watchedAddr.IsValid() {
					entry[routeKeyAddress] = watchedAddr.String()
				} else {
					entry[routeKeyPeer] = name
				}
				view.coverage = append(view.coverage, entry)
			}
		}
	}
	if len(view.coverage) == 0 {
		return prePolicyView{}, opererr.New(
			"no watched peer and family match; check bgp pre-policy-rib and the peer and family filters",
			"No peer and family configured under bgp pre-policy-rib matched the query filters",
			"ze show rib bgp | pre-policy",
		)
	}
	if selection.longestMatchAddr.IsValid() && len(view.paths) > 0 {
		view.paths = filterPrePolicyLongestMatch(view.paths)
	}
	return view, nil
}

// filterPrePolicyLongestMatch keeps, for each family, only the covering paths
// whose prefix length is the longest present in paths.
func filterPrePolicyLongestMatch(paths []prePolicyViewPath) []prePolicyViewPath {
	bestBits := make(map[family.Family]int)
	for i := range paths {
		bits := paths[i].prefix.Bits()
		if cur, ok := bestBits[paths[i].family]; !ok || bits > cur {
			bestBits[paths[i].family] = bits
		}
	}
	kept := paths[:0]
	for i := range paths {
		if paths[i].prefix.Bits() == bestBits[paths[i].family] {
			kept = append(kept, paths[i])
		}
	}
	return kept
}

func prePolicyRouteName(destination netip.Prefix, identity string) string {
	if destination.IsValid() {
		return destination.String()
	}
	return hex.EncodeToString([]byte(identity))
}

func (s *prePolicySelection) admitsPath(fam family.Family, key prePolicyPathKey, path prePolicyPath, destination netip.Prefix) (bool, error) {
	if s.exactFilter.IsValid() {
		if !destination.IsValid() {
			return false, nil
		}
		if destination != s.exactFilter {
			return false, nil
		}
	}
	if s.hasPrefix {
		if s.prefixFilter.IsValid() {
			if !prefixContainedIn(destination, s.prefixFilter) {
				return false, nil
			}
		} else if !strings.HasPrefix(prePolicyRouteName(destination, key.identity), s.prefixRaw) {
			return false, nil
		}
	}
	if s.longerFilter.IsValid() && !prefixContainedIn(destination, s.longerFilter) {
		return false, nil
	}
	if s.coveringAddr.IsValid() {
		if !destination.IsValid() {
			return false, nil
		}
		if !destination.Contains(s.coveringAddr) {
			return false, nil
		}
	}
	if s.longestMatchAddr.IsValid() {
		if !destination.IsValid() {
			return false, nil
		}
		if !destination.Contains(s.longestMatchAddr) {
			return false, nil
		}
	}
	if s.attrFilters.nextHopAddr.IsValid() {
		nh, ok := decodeWireNextHop(fam, path.nextHop, path.attributes)
		if !ok {
			return false, nil
		}
		if nh != s.attrFilters.nextHopAddr {
			return false, nil
		}
	}
	if s.attrFilters.needsAttrBytes() {
		matched, err := s.attrFilters.matchesWireAttrs(path.attributes, true, path.asn4)
		if err != nil {
			return false, err
		}
		if !matched {
			return false, nil
		}
	}
	return true, nil
}

func (v *prePolicyView) addSession(session *prePolicySession, fam family.Family, selection *prePolicySelection) error {
	identity := session.source
	routes := session.families[fam]
	state := "awaiting-initial-routes"
	paths := 0
	if routes != nil {
		switch {
		case routes.incomplete:
			state = "incomplete"
		case routes.refreshing:
			state = "refreshing"
		case routes.ready:
			state = coverageStatusComplete
		}
		paths = len(routes.paths)
	}
	if !session.snapshotFromOpen && state == "awaiting-initial-routes" {
		state = "awaiting-full-refresh"
	}
	covEntry := map[string]any{
		routeKeyAddress:      identity.Address.String(),
		routeKeyPeerOwner:    identity.Owner,
		routeKeyConnectionID: identity.Connection,
		routeKeyFamily:       fam.String(),
		"status":             state,
		"retained-paths":     paths,
	}
	if identity.Name != "" {
		covEntry[routeKeyPeer] = identity.Name
	}
	v.coverage = append(v.coverage, covEntry)
	if routes != nil && !selection.emptyTable {
		for key, path := range routes.paths {
			var destination netip.Prefix
			if isSimplePrefixFamily(fam) || nlrisplit.KeysByCIDR(fam) {
				destination, _ = nlri.WirePrefixToKey([]byte(key.identity), fam)
			}
			ok, err := selection.admitsPath(fam, key, path, destination)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			v.paths = append(v.paths, prePolicyViewPath{peer: identity, family: fam, key: key, path: path, prefix: destination})
		}
	}
	return nil
}

// queryPrePolicyCommand handles `request bgp adj-rib-in query-pre-policy`,
// refusing positional arguments and delegating pipe evaluation to store.show.
func queryPrePolicyCommand(store *prePolicyStore, args []string, peer string, pipes []sdk.PipeOperation) (string, any, error) {
	if len(args) != 0 {
		return statusError, nil, opererr.New(
			"show rib bgp | pre-policy does not take positional arguments",
			"peer, family, and route filters belong under | limit <key> <value>",
			fixShowRIBPrePol,
		)
	}
	result, err := store.show(peer, pipes)
	if err != nil {
		return statusError, nil, err
	}
	return statusDone, result, nil
}

func (s *prePolicyStore) show(peer string, pipes []sdk.PipeOperation) (any, error) {
	selection, err := readPrePolicySelection(peer, pipes, s.inspectionPolicy.Load())
	if err != nil {
		return nil, err
	}
	view, err := s.snapshot(&selection)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(view.paths, func(a, b prePolicyViewPath) int {
		return cmp.Or(a.peer.Address.Compare(b.peer.Address), cmp.Compare(a.peer.Owner, b.peer.Owner),
			cmp.Compare(a.family.AFI, b.family.AFI), cmp.Compare(a.family.SAFI, b.family.SAFI),
			cmp.Compare(a.key.identity, b.key.identity), cmp.Compare(a.key.pathID, b.key.pathID))
	})
	slices.SortFunc(view.coverage, func(a, b map[string]any) int {
		return cmp.Or(cmp.Compare(coverageSortKey(a), coverageSortKey(b)), cmp.Compare(coverageFamily(a), coverageFamily(b)))
	})
	rows := make([]map[string]any, 0, len(view.paths))
	for i := range view.paths {
		rows = append(rows, view.paths[i].row())
	}
	rows, err = applyRowPipePostProcess(rows, selection.postOps)
	if err != nil {
		return nil, err
	}
	if selection.countOnly {
		return map[string]any{pipeOpCount: len(rows)}, nil
	}
	complete := !slices.ContainsFunc(view.coverage, func(familyStatus map[string]any) bool {
		return familyStatus["status"] != coverageStatusComplete
	})
	routesTotal, prefixesTotal, routesSelected := countEnvelopeRows(rows, false)
	return map[string]any{
		"coverage":                     map[string]any{"complete": complete, "families": view.coverage},
		"selection-totals":             map[string]any{"prefix-count": prefixesTotal, "path-count": routesTotal},
		ribrows.EnvelopeRoutes:         rows,
		ribrows.EnvelopeRoutesTotal:    routesTotal,
		ribrows.EnvelopePrefixesTotal:  prefixesTotal,
		ribrows.EnvelopeRoutesSelected: routesSelected,
	}, nil
}

// coverageFamily answers the family name of a coverage entry, which show
// sorts by. Both builders of an entry, snapshot for a watched peer with no
// observed session and addSession for a session, set routeKeyFamily to the
// family's name, so an entry without one is a Ze defect: the comparator of a
// sort has no error to return, and it panics naming the defect.
func coverageFamily(entry map[string]any) string {
	name, ok := entry[routeKeyFamily].(string)
	if !ok {
		panic("BUG: adj_rib_in: a pre-policy coverage entry carries no family name")
	}
	return name
}

func coverageSortKey(entry map[string]any) string {
	if addr, ok := entry[routeKeyAddress].(string); ok && addr != "" {
		return addr
	}
	if peer, ok := entry[routeKeyPeer].(string); ok {
		return peer
	}
	return ""
}

func (held prePolicyViewPath) row() map[string]any {
	path := held.path
	attrs := map[string]any{
		routeKeyAddress:      held.peer.Address.String(),
		routeKeyPeerOwner:    held.peer.Owner,
		routeKeyConnectionID: held.peer.Connection,
	}
	if held.peer.Name != "" {
		attrs[routeKeyPeer] = held.peer.Name
	}
	prefix := prePolicyRouteName(held.prefix, held.key.identity)
	if !held.prefix.IsValid() {
		attrs["destination"] = prefix
	}
	if held.key.hasPathID {
		attrs[routeKeyPathID] = held.key.pathID
	}
	if decoded, err := wireu.ParseNLRIs(path.nlri, held.family, false); err == nil && len(decoded) != 0 {
		attrs["nlri"] = format.FormatNLRIsAsJSON(decoded, false)
	} else {
		attrs[routeKeyNLRIHex] = hex.EncodeToString(path.nlri)
	}
	var nextHopVal any
	profile := attribute.MPNextHopProfile(attribute.AFI(held.family.AFI), attribute.SAFI(held.family.SAFI))
	if hops, err := profile.DecodeNextHops(attribute.AFI(held.family.AFI), path.nextHop); err == nil && hops.Len() != 0 {
		addresses := hops.Slice()
		nextHopVal = addresses[0].String()
		if len(addresses) > 1 {
			attrs["link-local-next-hop"] = addresses[1].String()
		}
	} else if len(path.nextHop) != 0 {
		attrs["next-hop-hex"] = hex.EncodeToString(path.nextHop)
	}
	appendPrePolicyAttributes(attrs, path)
	if nh, ok := attrs[routeKeyNextHop]; ok {
		if nextHopVal == nil {
			nextHopVal = nh
		}
		delete(attrs, routeKeyNextHop)
	}
	var metricVal any
	if med, ok := wireAttrsMED(path.attributes); ok {
		metricVal = med
	}
	return map[string]any{
		routeKeyPrefix:     prefix,
		routeKeyFamily:     held.family.String(),
		rowKeyProtocol:     protocolNameBGP,
		rowKeySelected:     nil,
		routeKeyNextHop:    nextHopVal,
		rowKeyInterface:    nil,
		rowKeyDistance:     nil,
		rowKeyMetric:       metricVal,
		rowKeyAge:          nil,
		rowKeyTable:        rowTableDefault,
		rowKeyRouteType:    nil,
		rowKeyHidden:       nil,
		rowKeyHiddenReason: nil,
		rowKeyECMPPaths:    nil,
		routeKeyAttributes: attrs,
	}
}

func appendPrePolicyAttributes(attributes map[string]any, path prePolicyPath) {
	var tb textbuf.Buffer
	iter := attribute.NewAttrIterator(path.attributes)
	for {
		code, flags, raw, more := iter.Next()
		if !more {
			break
		}
		if code == attribute.AttrNextHop {
			if _, exists := attributes[routeKeyNextHop]; !exists && len(raw) == 4 {
				if addr, ok := netip.AddrFromSlice(raw); ok {
					attributes[routeKeyNextHop] = addr.String()
				}
			}
			continue
		}
		name := tb.Reset().Str("attribute-").Uint(uint64(code)).String()
		var value any = hex.EncodeToString(raw)
		formatter := attribute.GetJSONFormatter(code)
		decoded, known, err := attribute.ParseKnownAttribute(code, raw, path.asn4)
		if formatter != nil && err == nil && known {
			if encoded := formatter.AppendValue(nil, decoded); encoded != nil {
				name, value = formatter.Key, json.RawMessage(encoded)
			}
		}
		attributes[name] = map[string]any{"value": value, "optional": flags.IsOptional(), "transitive": flags.IsTransitive(), "partial": flags.IsPartial()}
	}
}
