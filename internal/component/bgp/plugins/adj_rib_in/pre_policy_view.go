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

	"github.com/ze-software/ze/internal/component/bgp/format"
	"github.com/ze-software/ze/internal/component/bgp/importobserve"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const prePolicyCommand = "show bgp adj-rib-in pre-policy"

// coverageStatusComplete is the coverage status of a family whose retained
// paths are all present; the answer's "complete" summary tests every family
// for it.
const coverageStatusComplete = "complete"

type prePolicySelection struct {
	peer     string
	peerAddr netip.Addr
	family   family.Family
	prefix   netip.Prefix
}

func (s prePolicySelection) matchesSession(watchedName string, source importobserve.Session) bool {
	if s.peer == "" {
		return true
	}
	if s.peer == watchedName {
		return true
	}
	if s.peer == source.Name {
		return true
	}
	return s.peerAddr.IsValid() && s.peerAddr == source.Address
}

func matchesConfiguredPeer(name string, addr netip.Addr, source importobserve.Session) bool {
	if name == source.Name {
		return true
	}
	return addr.IsValid() && addr == source.Address
}

func readPrePolicySelection(peer string, pipes []sdk.PipeOperation) (prePolicySelection, error) {
	selection := prePolicySelection{peer: peer}
	if selection.peer == "*" {
		selection.peer = ""
	}
	seen := make(map[string]struct{}, len(pipes))
	for _, pipe := range pipes {
		if _, repeated := seen[pipe.Name]; repeated {
			return prePolicySelection{}, fmt.Errorf("use the pre-policy %s filter once", pipe.Name)
		}
		seen[pipe.Name] = struct{}{}
		if len(pipe.Args) != 1 {
			return prePolicySelection{}, fmt.Errorf("pre-policy route filter %q takes one argument", pipe.Name)
		}
		value := pipe.Args[0]
		switch pipe.Name {
		case routeKeyPeer:
			selection.peer = value
			if value == "*" {
				selection.peer = ""
			}
		case routeKeyFamily:
			fam, ok := family.LookupFamily(value)
			if !ok {
				return prePolicySelection{}, fmt.Errorf("unknown address family %q; use a registered AFI/SAFI such as ipv4/unicast", value)
			}
			selection.family = fam
		case "exact":
			prefix, err := netip.ParsePrefix(value)
			if err != nil {
				return prePolicySelection{}, fmt.Errorf("invalid prefix for pre-policy route filter %q: %w", value, err)
			}
			selection.prefix = prefix.Masked()
		default:
			return prePolicySelection{}, fmt.Errorf("unsupported pre-policy route filter %q", pipe.Name)
		}
	}
	if address, err := netip.ParseAddr(selection.peer); err == nil {
		selection.peer = address.String()
		selection.peerAddr = address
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
				if !selection.matchesSession(name, session.source) {
					continue
				}
				source := sourceFamily{owner: session.source.Owner, family: fam}
				if _, already := seen[source]; !already {
					view.addSession(session, fam, selection.prefix)
					seen[source] = struct{}{}
				}
			}
			if !matched && (selection.peer == "" || selection.peer == name) {
				view.coverage = append(view.coverage, map[string]any{routeKeyPeer: name, routeKeyFamily: fam.String(), "status": "no-observed-session"})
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
	v.coverage = append(v.coverage, map[string]any{routeKeyPeer: identity.Address.String(), routeKeyPeerName: identity.Name,
		routeKeyPeerOwner: identity.Owner, routeKeyConnectionID: identity.Connection, routeKeyFamily: fam.String(), "status": state, "retained-paths": paths})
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
		return cmp.Or(cmp.Compare(a[routeKeyPeer].(string), b[routeKeyPeer].(string)), cmp.Compare(a[routeKeyFamily].(string), b[routeKeyFamily].(string)))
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
	complete := !slices.ContainsFunc(view.coverage, func(familyStatus map[string]any) bool {
		return familyStatus["status"] != coverageStatusComplete
	})
	return map[string]any{
		"coverage":         map[string]any{"complete": complete, "families": view.coverage},
		"selection-totals": map[string]any{"prefix-count": len(prefixes), "path-count": len(rows)},
		"routes":           rows,
	}, nil
}

func (held prePolicyViewPath) row() map[string]any {
	path := held.path
	row := map[string]any{routeKeyPeer: held.peer.Address.String(), routeKeyPeerName: held.peer.Name, routeKeyPeerOwner: held.peer.Owner,
		routeKeyConnectionID: held.peer.Connection, routeKeyFamily: held.family.String()}
	if held.prefix.IsValid() {
		row[routeKeyPrefix] = held.prefix.String()
	} else {
		row["destination"] = hex.EncodeToString([]byte(held.key.identity))
	}
	if held.key.hasPathID {
		row[routeKeyPathID] = held.key.pathID
	}
	profile := attribute.MPNextHopProfile(attribute.AFI(held.family.AFI), attribute.SAFI(held.family.SAFI))
	if hops, err := profile.DecodeNextHops(attribute.AFI(held.family.AFI), path.nextHop); err == nil && hops.Len() != 0 {
		addresses := hops.Slice()
		row["next-hop"] = addresses[0].String()
		if len(addresses) > 1 {
			row["link-local-next-hop"] = addresses[1].String()
		}
	} else if len(path.nextHop) != 0 {
		row["next-hop-hex"] = hex.EncodeToString(path.nextHop)
	}
	if decoded, err := wireu.ParseNLRIs(path.nlri, held.family, false); err == nil && len(decoded) != 0 {
		row["nlri"] = format.FormatNLRIsAsJSON(decoded, false)
	} else {
		row["nlri-hex"] = hex.EncodeToString(path.nlri)
	}
	appendPrePolicyAttributes(row, path)
	return row
}

func appendPrePolicyAttributes(row map[string]any, path prePolicyPath) {
	attributes := make(map[string]any)
	var tb textbuf.Buffer
	iter := attribute.NewAttrIterator(path.attributes)
	for {
		code, flags, raw, more := iter.Next()
		if !more {
			break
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
		// Only these attributes are also projected as top-level row fields; every
		// attribute is already in the attributes map above.
		//exhaustive:ignore
		switch code {
		case attribute.AttrASPath, attribute.AttrOrigin, attribute.AttrMED, attribute.AttrLocalPref, attribute.AttrCommunity:
			if formatter != nil && err == nil && known {
				row[name] = value
			}
		}
	}
	row["attributes"] = attributes
}
