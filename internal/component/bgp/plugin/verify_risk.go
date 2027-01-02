// Design: docs/architecture/config/transaction-protocol.md -- BGP session-path risk warnings
// Related: register.go -- OnConfigVerifyWithContext emits BGP risk warnings
// Related: operation.go -- collectBGPEffectivePeers lists the peers and the levels they inherit from

package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"reflect"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	riskCodeBGPRootRemoved   = "bgp-session-root-removed"
	riskCodeBGPPeerRemoved   = "bgp-session-peer-removed"
	riskCodeBGPPeerDisabled  = "bgp-session-peer-disabled"
	riskCodeBGPPolicyChanged = "bgp-session-policy-changed"
	riskCodeBGPGroupChanged  = "bgp-session-group-changed"

	bgpRiskFix = "run commit confirmed <seconds> to apply with automatic rollback, or commit now force to override risk warnings"
)

const (
	bgpKeyGroup       = "group"
	bgpKeyShutdown    = "shutdown"
	bgpKeyUpdate      = "update"
	bgpKeyMD5         = "md5"
	bgpKeyPassword    = "password"
	bgpKeyDescription = "description"
)

// bgpRiskIgnored names what bgpRiskLayerChanged does not compare at the bgp level, in a
// group and in a peer. Every other setting counts as a change, so a setting that the
// schema gains later is judged with no edit here. Do not add one that can end a session
// or change which of its routes Ze selects.
var bgpRiskIgnored = map[string]bool{
	// Judged on their own.
	bgpKeyPeer:     true,
	bgpKeyGroup:    true,
	bgpKeyShutdown: true,
	// The order in which the operator wrote these lists decides nothing.
	configorder.OrderKey(bgpKeyPeer):   true,
	configorder.OrderKey(bgpKeyGroup):  true,
	configorder.OrderKey(bgpKeyUpdate): true,
	// A label, a diagnostic file, the way Ze writes an AS number, and what Ze does when
	// the daemon stops.
	bgpKeyDescription:   true,
	"capture":           true,
	"as-notation":       true,
	"drain-on-shutdown": true,
}

// bgpRouteSource is a peer of the running configuration, or a dynamic group, whose
// peers connect from its ranges. Either can have given the route of the session.
type bgpRouteSource struct {
	peer       string // empty for a dynamic group
	group      string // empty for a top-level peer
	address    netip.Addr
	ranges     []netip.Prefix
	groupLevel map[string]any
	body       map[string]any // nil for a dynamic group
}

// at reports whether the source has the address, or accepts a peer that has it.
func (s *bgpRouteSource) at(address netip.Addr) bool {
	if s.address == address {
		return true
	}
	return slices.ContainsFunc(s.ranges, func(r netip.Prefix) bool { return r.Contains(address) })
}

// carriesVPN reports whether the source has an address family of RFC 4364 routes, which
// a network instance can import.
func (s *bgpRouteSource) carriesVPN() bool {
	for _, layer := range []map[string]any{s.groupLevel, s.body} {
		session, _ := layer[bgpKeySession].(map[string]any)
		families, _ := session["family"].(map[string]any)
		for name := range families {
			if carried, known := family.LookupFamily(name); known && carried.SAFI == family.SAFIVPN {
				return true
			}
		}
	}
	return false
}

// checkBGPInstanceRiskWarnings judges the BGP config of one network instance, empty for
// the default one, when it can have given the committing session's route.
//
// The config of the session's own instance can. So can the default one for a session in
// another instance, when that instance imported the route from a VPN peer. The peer is
// then unknown, so each default peer with a VPN address family is judged.
func checkBGPInstanceRiskWarnings(instance string, running, candidate map[string]any, origin *rpc.VerifyOrigin) []rpc.VerifyWarning {
	route, judged := origin.SessionRouteFor(configRootBGP)
	// refuse-by-default: guards runBGPEngine -- another protocol owns the route, so BGP does not carry the session
	if !judged {
		return nil
	}
	sessionInstance := strings.TrimSpace(route.VRF)
	if sessionInstance == instance {
		return checkBGPRiskWarnings(instance, running, candidate, route, nil)
	}
	if instance != "" {
		return nil
	}
	if !bgpRouteMayBeImported(sessionInstance, route.RoutePrefix) {
		return nil
	}
	return checkBGPRiskWarnings(instance, running, candidate, route, (*bgpRouteSource).carriesVPN)
}

// bgpRouteMayBeImported reports whether instance imported prefix from a VPN peer of the
// default instance. The next hop of such a route is looked up in the table of the default
// instance. It reports true when the Loc-RIB cannot tell, as after a lookup that failed.
func bgpRouteMayBeImported(instance, prefix string) bool {
	best, err := selectedInstancePath(instance, prefix)
	// refuse-by-default: guards checkBGPInstanceRiskWarnings -- true is the careful answer, and the default VPN peers are then judged
	if err != nil {
		return true
	}
	if redistevents.ProtocolName(best.Source) != configRootBGP {
		return false
	}
	return best.NextHopTableID == ni.DefaultTableID
}

// selectedInstancePath returns the path that the Loc-RIB of instance selected for prefix,
// and an error when it holds none.
func selectedInstancePath(instance, prefix string) (locrib.Path, error) {
	ref, err := ni.GetRegistry().Ref(instance)
	if err != nil {
		return locrib.Path{}, err
	}
	destination, err := netip.ParsePrefix(strings.TrimSpace(prefix))
	if err != nil {
		return locrib.Path{}, err
	}
	tables := locrib.DefaultTables()
	if tables == nil {
		return locrib.Path{}, errors.New("this process holds no Loc-RIB")
	}
	rib, held := tables.Lookup(ref.TableID())
	if !held {
		return locrib.Path{}, fmt.Errorf("network instance %s has no Loc-RIB", instance)
	}
	unicast := family.IPv6Unicast
	if destination.Addr().Is4() {
		unicast = family.IPv4Unicast
	}
	best, selected := rib.Best(unicast, destination.Masked())
	if !selected {
		return locrib.Path{}, fmt.Errorf("the Loc-RIB of network instance %s holds no route to %s", instance, destination)
	}
	return best, nil
}

// checkBGPRiskWarnings warns of each change in the BGP config of instance to what can
// have given the session's route, or to a level it inherits from. can limits the peers
// that can have given it, and nil limits none.
//
// The peer whose address is the next hop of the route gave it. When no peer has that
// address, as for a NEXT_HOP that another route reaches, any peer can have given it, so
// each of them is judged. The peer that gave an imported route is not known from its next
// hop, which is a router behind the core, so each peer that can have given one is judged.
//
// A peer whose address is the next hop, for a route that another peer gave, is taken for
// the giver. Nothing here can tell the two apart.
//
// A warning names the peer or the group and never a value of the configuration, which
// can be a secret.
func checkBGPRiskWarnings(instance string, running, candidate map[string]any, route rpc.SessionRoute, can func(*bgpRouteSource) bool) []rpc.VerifyWarning {
	if len(running) == 0 {
		return nil
	}
	root := configRootBGP
	if instance != "" {
		root = instanceRootBGP
	}
	var warnings []rpc.VerifyWarning
	carries := "that may carry the session route"
	add := func(code, subject, action string) {
		var message textbuf.Buffer
		message.Str(action).Byte(' ').Str(carries)
		if prefix := strings.TrimSpace(route.RoutePrefix); prefix != "" {
			message.Byte(' ').Str(prefix)
		}
		warnings = append(warnings, rpc.VerifyWarning{
			Code:     code,
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  subject,
			Message:  message.String(),
			Fix:      bgpRiskFix,
		})
	}
	// A configuration that cannot be read is at risk too. The errors name peers, groups
	// and Go types, and no value.
	unread := func(err error) []rpc.VerifyWarning {
		add(riskCodeBGPPolicyChanged, configRootBGP, "changes BGP configuration that Ze cannot compare ("+err.Error()+")")
		return warnings
	}

	sources, err := collectBGPRouteSources(root, running)
	if err != nil {
		return unread(err)
	}
	if can == nil {
		if givers := bgpSourcesAt(sources, route.NextHop); len(givers) > 0 {
			sources = givers
			carries = "carrying the session route"
		}
	} else {
		sources = slices.DeleteFunc(sources, func(s bgpRouteSource) bool { return !can(&s) })
		if len(sources) == 0 {
			return nil
		}
	}
	if len(candidate) == 0 {
		add(riskCodeBGPRootRemoved, configRootBGP, "removes BGP configuration")
		return warnings
	}
	peers, err := collectBGPRouteSources(root, candidate)
	if err != nil {
		return unread(err)
	}
	groups, err := bgpSubtree(candidate, bgpKeyGroup)
	if err != nil {
		return unread(err)
	}

	if bgpRiskLayerChanged(bgpRiskLevel(root, running), bgpRiskLevel(root, candidate)) {
		add(riskCodeBGPPolicyChanged, configRootBGP, "modifies BGP settings that apply to the peer")
	}
	judgedGroups := make(map[string]bool)
	for i := range sources {
		before := &sources[i]
		if before.group != "" && !judgedGroups[before.group] {
			subject := "group " + before.group
			after, kept := groups[before.group].(map[string]any)
			// The warning about each peer of a removed group says enough, and the peers
			// of a dynamic group have none.
			switch {
			case kept:
				judgedGroups[before.group] = true
				if bgpRiskShutdown(before.groupLevel, after) {
					add(riskCodeBGPGroupChanged, subject, "disables BGP group "+before.group)
				}
				if bgpRiskLayerChanged(before.groupLevel, after) {
					add(riskCodeBGPGroupChanged, subject, "modifies routing or policy configuration on BGP group "+before.group)
				}
			case before.peer == "":
				add(riskCodeBGPGroupChanged, subject, "removes BGP group "+before.group)
			}
		}
		if before.peer == "" {
			continue
		}
		subject := "peer " + before.peer
		position := slices.IndexFunc(peers, func(s bgpRouteSource) bool { return s.peer == before.peer })
		if position < 0 {
			add(riskCodeBGPPeerRemoved, subject, "removes BGP peer "+before.peer)
			continue
		}
		after := &peers[position]
		if bgpRiskShutdown(before.body, after.body) {
			add(riskCodeBGPPeerDisabled, subject, "disables BGP peer "+before.peer)
		}
		// A peer that goes to another group takes the settings of that group.
		if before.group != after.group || bgpRiskLayerChanged(before.body, after.body) {
			add(riskCodeBGPPolicyChanged, subject, "modifies routing or policy configuration on BGP peer "+before.peer)
		}
	}
	return warnings
}

// collectBGPRouteSources lists the peers of tree, top-level and grouped, in the order of
// their names, and then its dynamic groups.
func collectBGPRouteSources(root string, tree map[string]any) ([]bgpRouteSource, error) {
	peers, err := collectBGPEffectivePeers(root, tree)
	if err != nil {
		return nil, err
	}
	sources := make([]bgpRouteSource, 0, len(peers))
	for _, name := range slices.Sorted(maps.Keys(peers)) {
		// The collector writes the levels as [bgp level, group name, group level, peer].
		var levels []any
		if err := json.Unmarshal([]byte(peers[name].resolved), &levels); err != nil {
			return nil, fmt.Errorf("peer %s: %w", name, err)
		}
		if len(levels) != 4 {
			return nil, fmt.Errorf("peer %s has %d levels, want 4", name, len(levels))
		}
		source := bgpRouteSource{peer: name}
		source.group, _ = levels[1].(string)
		source.groupLevel, _ = levels[2].(map[string]any)
		source.body, _ = levels[3].(map[string]any)
		source.address = bgpRiskAddress(bgpPeerLayerString(tree, source.groupLevel, source.body, bgpKeyConnection, bgpKeyRemote, "ip"))
		sources = append(sources, source)
	}
	groups, err := bgpSubtree(tree, bgpKeyGroup)
	if err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(groups)) {
		group, ok := groups[name].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("group %s has type %T", name, groups[name])
		}
		if !config.IsDynamicBGPGroup(group) {
			continue
		}
		remote, _ := config.BGPRemote(group)
		// A range that names an address group does not resolve here. The group then has
		// no range, so no gateway is known to be in it, and it is judged with every
		// other source unless the gateway is another peer.
		accepted, err := config.BGPRemoteRanges(name, remote, policygroup.Lookup{})
		if err != nil {
			accepted.Ranges = nil
		}
		sources = append(sources, bgpRouteSource{group: name, groupLevel: group, ranges: accepted.Ranges})
	}
	return sources, nil
}

// bgpSourcesAt returns the sources that have the gateway as address. It returns none when
// the gateway is unknown.
func bgpSourcesAt(sources []bgpRouteSource, gateway string) []bgpRouteSource {
	var givers []bgpRouteSource
	if address := bgpRiskAddress(gateway); address.IsValid() {
		for i := range sources {
			if sources[i].at(address) {
				givers = append(givers, sources[i])
			}
		}
	}
	return givers
}

// bgpRiskAddress parses an address. The answer is invalid for text that holds none, such
// as the word dynamic, and matches no gateway.
func bgpRiskAddress(text string) netip.Addr {
	address, err := netip.ParseAddr(strings.TrimSpace(text))
	if err != nil {
		return netip.Addr{}
	}
	return address.Unmap()
}

// bgpRiskLevel returns the settings of the bgp level itself, without the blocks of the
// plugins that own a root below it.
func bgpRiskLevel(root string, tree map[string]any) map[string]any {
	level := maps.Clone(tree)
	stripBGPChildPluginRoots(root, level)
	return level
}

// bgpRiskShutdown reports whether the change adds the shutdown container to one level.
func bgpRiskShutdown(before, after map[string]any) bool {
	_, held := before[bgpKeyShutdown]
	_, holds := after[bgpKeyShutdown]
	return holds && !held
}

// bgpRiskLayerChanged reports whether one level differs in a setting that is not known to
// be harmless. An update block that is new announces more routes and leaves the received
// ones alone, so it is no change.
func bgpRiskLayerChanged(before, after map[string]any) bool {
	old, next := bgpRiskLayer(before), bgpRiskLayer(after)
	if updates, present := next[bgpKeyUpdate].(map[string]any); present {
		announced, _ := old[bgpKeyUpdate].(map[string]any)
		kept := maps.Clone(updates)
		maps.DeleteFunc(kept, func(name string, _ any) bool {
			_, existed := announced[name]
			return !existed
		})
		next[bgpKeyUpdate] = kept
		if len(kept) == 0 {
			delete(next, bgpKeyUpdate)
		}
	}
	return !reflect.DeepEqual(old, next)
}

// bgpRiskLayer copies what bgpRiskLayerChanged compares. It keeps that a TCP MD5 password
// is set, and not its value: a new or a removed password is a change, and another value
// is none.
func bgpRiskLayer(layer map[string]any) map[string]any {
	compared := make(map[string]any, len(layer))
	for key, value := range layer {
		if !bgpRiskIgnored[key] {
			compared[key] = value
		}
	}
	connection, _ := layer[bgpKeyConnection].(map[string]any)
	md5, _ := connection[bgpKeyMD5].(map[string]any)
	if _, set := md5[bgpKeyPassword]; set {
		md5 = maps.Clone(md5)
		md5[bgpKeyPassword] = true
		connection = maps.Clone(connection)
		connection[bgpKeyMD5] = md5
		compared[bgpKeyConnection] = connection
	}
	return compared
}
