// Design: docs/architecture/plugin/rib-storage-design.md -- opt-in pre-import routes.
package adj_rib_in

import (
	"cmp"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/format"
	"github.com/ze-software/ze/internal/component/bgp/importobserve"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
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
	peerFilter    string
	peerSel       *selector.Selector
	family        family.Family
	prefix        netip.Prefix
	matchPatterns []string
	sliceOps      []rowSliceOp
	countOnly     bool
}

// admitsSession reports whether the selection admits the observed session
// source, by its address, its configured name and its negotiated remote AS.
func (s prePolicySelection) admitsSession(source importobserve.Session) bool {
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
func (s prePolicySelection) admitsWatched(name string, addr netip.Addr) bool {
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

func readPrePolicySelection(peer string, pipes []sdk.PipeOperation) (prePolicySelection, error) {
	const prePolicyFix = "ze show bgp rib | pre-policy | limit peer <peer> | limit family <afi/safi>"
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
					"Use | limit <key> <value> with one of peer, asn, family, or exact",
					prePolicyFix,
				)
			}
			key := strings.ToLower(pipe.Args[0])
			value := pipe.Args[1]
			if _, repeated := seenLimit[key]; repeated {
				return prePolicySelection{}, fmt.Errorf("use the pre-policy %s filter once", key)
			}
			seenLimit[key] = struct{}{}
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
					return prePolicySelection{}, fmt.Errorf("unknown address family %q; use a registered AFI/SAFI such as ipv4/unicast", value)
				}
				selection.family = fam
			case limitKeyExact:
				prefix, err := netip.ParsePrefix(value)
				if err != nil {
					return prePolicySelection{}, fmt.Errorf("invalid prefix for pre-policy route filter %q: %w", value, err)
				}
				selection.prefix = prefix.Masked()
			default:
				return prePolicySelection{}, opererr.New(
					"unsupported pre-policy limit key "+strconv.Quote(key),
					"Pre-policy route queries support limit keys: peer, asn, family, exact",
					prePolicyFix,
				)
			}
		case pipeOpCount:
			selection.countOnly = true
		case pipeOpFirst:
			n, err := parsePositiveCountArg(pipeOpFirst, pipe.Args, "ze show bgp rib | pre-policy | first 10")
			if err != nil {
				return prePolicySelection{}, err
			}
			selection.sliceOps = append(selection.sliceOps, rowSliceOp{n: n})
		case pipeOpLast:
			n, err := parsePositiveCountArg(pipeOpLast, pipe.Args, "ze show bgp rib | pre-policy | last 10")
			if err != nil {
				return prePolicySelection{}, err
			}
			selection.sliceOps = append(selection.sliceOps, rowSliceOp{last: true, n: n})
		case pipeOpMatch:
			if len(pipe.Args) != 1 {
				return prePolicySelection{}, opererr.New(
					"match requires a search pattern",
					"Supply text or a regular expression after | match",
					"ze show bgp rib | pre-policy | match 192.0.2",
				)
			}
			selection.matchPatterns = append(selection.matchPatterns, pipe.Args[0])
		case routeKeyPeer, routeKeyFamily, limitKeyExact:
			var fix textbuf.Buffer
			fix.Str("ze show bgp rib | pre-policy | limit ").Str(name).Str(" <value>")
			return prePolicySelection{}, opererr.New(
				"pre-policy filter "+strconv.Quote(name)+" moved under | limit",
				"Single-key pre-policy filters now use | limit <key> <value>",
				fix.String(),
			)
		default:
			return prePolicySelection{}, fmt.Errorf("unsupported pre-policy route filter %q", pipe.Name)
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

func (s *prePolicyStore) snapshot(selection prePolicySelection) (prePolicyView, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.config.peers) == 0 {
		return prePolicyView{}, errors.New("pre-policy routes are disabled; configure bgp pre-policy-rib peer <name> family <afi/safi>")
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
					view.addSession(session, fam, selection.prefix)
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
		return prePolicyView{}, errors.New("no watched peer and family match; check bgp pre-policy-rib and the peer and family filters")
	}
	return view, nil
}

func (v *prePolicyView) addSession(session *prePolicySession, fam family.Family, prefix netip.Prefix) {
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
	if routes == nil {
		return
	}
	for key, path := range routes.paths {
		var destination netip.Prefix
		if isSimplePrefixFamily(fam) || nlrisplit.KeysByCIDR(fam) {
			destination, _ = nlri.WirePrefixToKey([]byte(key.identity), fam)
		}
		if prefix.IsValid() && destination != prefix {
			continue
		}
		v.paths = append(v.paths, prePolicyViewPath{peer: identity, family: fam, key: key, path: path, prefix: destination})
	}
}

func (s *prePolicyStore) show(peer string, pipes []sdk.PipeOperation) (any, error) {
	selection, err := readPrePolicySelection(peer, pipes)
	if err != nil {
		return nil, err
	}
	view, err := s.snapshot(selection)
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
	type destination struct {
		family family.Family
		key    string
	}
	prefixes := make(map[destination]struct{})
	for i := range view.paths {
		held := &view.paths[i]
		rows = append(rows, held.row())
		prefixes[destination{family: held.family, key: held.key.identity}] = struct{}{}
	}
	rows, err = applyRowPipePostProcess(rows, selection.matchPatterns, selection.sliceOps)
	if err != nil {
		return nil, err
	}
	if selection.countOnly {
		return map[string]any{pipeOpCount: len(rows)}, nil
	}
	complete := !slices.ContainsFunc(view.coverage, func(familyStatus map[string]any) bool {
		return familyStatus["status"] != coverageStatusComplete
	})
	return map[string]any{
		"coverage":         map[string]any{"complete": complete, "families": view.coverage},
		"selection-totals": map[string]any{"prefix-count": len(prefixes), "path-count": len(rows)},
		routeKeyRoutes:     rows,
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
	row := map[string]any{
		routeKeyAddress:      held.peer.Address.String(),
		routeKeyPeerOwner:    held.peer.Owner,
		routeKeyConnectionID: held.peer.Connection,
		routeKeyFamily:       held.family.String(),
	}
	if held.peer.Name != "" {
		row[routeKeyPeer] = held.peer.Name
	}
	if held.prefix.IsValid() {
		row[routeKeyPrefix] = held.prefix.String()
	} else {
		row["destination"] = hex.EncodeToString([]byte(held.key.identity))
	}
	if held.key.hasPathID {
		row[routeKeyPathID] = held.key.pathID
	}
	if decoded, err := wireu.ParseNLRIs(path.nlri, held.family, false); err == nil && len(decoded) != 0 {
		row["nlri"] = format.FormatNLRIsAsJSON(decoded, false)
	} else {
		row[routeKeyNLRIHex] = hex.EncodeToString(path.nlri)
	}
	attrs := make(map[string]any)
	profile := attribute.MPNextHopProfile(attribute.AFI(held.family.AFI), attribute.SAFI(held.family.SAFI))
	if hops, err := profile.DecodeNextHops(attribute.AFI(held.family.AFI), path.nextHop); err == nil && hops.Len() != 0 {
		addresses := hops.Slice()
		attrs[routeKeyNextHop] = addresses[0].String()
		if len(addresses) > 1 {
			attrs["link-local-next-hop"] = addresses[1].String()
		}
	} else if len(path.nextHop) != 0 {
		attrs["next-hop-hex"] = hex.EncodeToString(path.nextHop)
	}
	appendPrePolicyAttributes(attrs, path)
	if len(attrs) > 0 {
		row[routeKeyAttributes] = attrs
	}
	return row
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
