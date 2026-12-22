// Design: docs/architecture/bgp/filter-irr.md -- IRR filter config parsing from OnConfigure JSON

package filter_irr

import (
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// pluginName is the registered plugin name (register.go). It is also the
// left-hand side of a filter chain reference: the engine routes a chain entry to
// a plugin by cutting the ref at the first ':' and dispatching on that prefix
// (internal/component/bgp/config/library_chains.go compileLibraryChain). An
// entry naming the plugin alone runs its filter named `default` (policy.go).
const pluginName = "bgp-filter-irr"

// irrConfig is what the filter enforces: the policies of every configured peer
// and of every listen range. Where and how often the lists are fetched is the
// irr plugin's config (system irr, system peeringdb), not the filter's. It is
// never written after parseIRRConfig built it.
type irrConfig struct {
	Peers     []peerIRRConfig  // by name: every peer that states a remote AS number
	PeerNames []string         // sorted: every configured peer name, including peers without a remote AS
	Groups    []groupIRRConfig // by name: every listen range whose chains name the filter
}

// groupIRRConfig is a listen range (a group whose remote ip is `dynamic`), whose
// members connect without a configuration of their own. A group's configured
// peers are in irrConfig.Peers, with the group's settings already applied.
type groupIRRConfig struct {
	Name     string
	Policies []irrPolicy

	// RefreshGrant, RefreshFix and RouteRefresh are those of peerIRRConfig, as the
	// group states them for every member.
	RefreshGrant bool
	RefreshFix   string
	RouteRefresh bool
}

type peerIRRConfig struct {
	PeerAddr  string
	GroupName string
	RemoteASN uint32

	// ASSet is the effective `session irr as-set`, ASSetFrom the level that
	// states it, and Disabled the effective `session irr enabled false`.
	ASSet     string
	ASSetFrom selection
	Disabled  bool

	// Policies is what the session enforces: one entry per distinct IRR
	// reference of its import chains, or the one unenforced entry of a peer that
	// states an as-set and names no IRR filter. It is empty for a peer that asked
	// for nothing: it merely has a remote AS number, and resolving that would be
	// an unsolicited whois and PeeringDB request on the operator's behalf.
	Policies []irrPolicy

	// RemoteIP is the peer's address (connection > remote > ip), the key the
	// engine names the peer by in a filter UPDATE. PeerAddr is the config
	// list key, which is the peer's NAME. Invalid when the config states none.
	RemoteIP netip.Addr

	// RefreshGrant reports whether the peer, or its group, attaches this
	// plugin with `send [ refresh ]`, without which the engine refuses the
	// ROUTE-REFRESH the re-admission worker asks for (readmit.go).
	RefreshGrant bool

	// RefreshFix is the exact config command that clears a missing RefreshGrant,
	// empty when RefreshGrant is true.
	RefreshFix string

	// RouteRefresh reports whether ze advertises the Route Refresh capability
	// to the peer: its `session > capability > route-refresh`, or its group's, is enable
	// or require (reactor config_capabilities.go). Without it the capability
	// is never negotiated and the re-admission worker cannot ask the peer.
	RouteRefresh bool
}

// parseIRRConfig reads the policies of every peer and listen range from the bgp
// root. Both lists are sorted by name: the traversal visits Go maps in a random
// order, and nothing the filter does may follow it.
func parseIRRConfig(bgpCfg map[string]any) *irrConfig {
	cfg := &irrConfig{}

	configjson.ForEachPeer(bgpCfg, func(peerAddr string, peerMap, groupMap map[string]any, origin configjson.PeerOrigin) {
		if origin.Template {
			// A listen range has no AS number until one of its members sends OPEN,
			// and no peer to show or to ask, so it has policies and nothing else.
			references := importReferences(bgpCfg, groupMap)
			if len(references) == 0 {
				return
			}
			template := parsePeerIRR(origin.Group, [2]map[string]any{nil, groupMap})
			group := groupIRRConfig{
				Name: origin.Group, Policies: template.settings().policies(references),
				RefreshGrant: grantsRefresh(nil, groupMap),
				RouteRefresh: advertisesRouteRefresh(nil, groupMap),
			}
			if !group.RefreshGrant {
				group.RefreshFix = refreshGrantFix("", origin.Group, nil, groupMap)
			}
			cfg.Groups = append(cfg.Groups, group)
			return
		}
		cfg.PeerNames = append(cfg.PeerNames, peerAddr)
		p := parsePeerIRR(peerAddr, [2]map[string]any{peerMap, groupMap})
		if p.RemoteASN == 0 {
			return
		}
		p.GroupName = origin.Group
		p.Policies = p.settings().policies(importReferences(bgpCfg, groupMap, peerMap))
		if ip, err := netip.ParseAddr(configjson.PeerRemoteIP(peerMap, groupMap)); err == nil {
			p.RemoteIP = ip
		}
		p.RefreshGrant = grantsRefresh(peerMap, groupMap)
		if !p.RefreshGrant {
			p.RefreshFix = refreshGrantFix(peerAddr, origin.Group, peerMap, groupMap)
		}
		p.RouteRefresh = advertisesRouteRefresh(peerMap, groupMap)
		cfg.Peers = append(cfg.Peers, p)
	})

	slices.SortFunc(cfg.Peers, func(a, b peerIRRConfig) int { return strings.Compare(a.PeerAddr, b.PeerAddr) })
	slices.Sort(cfg.PeerNames)
	slices.SortFunc(cfg.Groups, func(a, b groupIRRConfig) int { return strings.Compare(a.Name, b.Name) })
	return cfg
}

// settings is the peer's effective `session irr` block.
func (p *peerIRRConfig) settings() irrSettings {
	return irrSettings{asSet: p.ASSet, asSetFrom: p.ASSetFrom, disabled: p.Disabled}
}

// enrolled reports whether a list stands behind one of the peer's policies, so
// the filter may have to ask the peer for its routes again.
func (p *peerIRRConfig) enrolled() bool {
	return slices.ContainsFunc(p.Policies, func(policy irrPolicy) bool { return !policy.optedOut() })
}

// filtered reports whether a chain of the peer runs the filter.
func (p *peerIRRConfig) filtered() bool {
	return slices.ContainsFunc(p.Policies, irrPolicy.enforced)
}

// peersOf names the configured peers a policy of which follows the list ref. It
// is safe on a nil config, the plugin before its first configure.
func (cfg *irrConfig) peersOf(ref datasetRef) []string {
	if cfg == nil {
		return nil
	}
	var names []string
	for i := range cfg.Peers {
		peer := &cfg.Peers[i]
		follows := slices.ContainsFunc(peer.Policies, func(policy irrPolicy) bool {
			return !policy.optedOut() && policy.dataset(peer.RemoteASN) == ref
		})
		if follows {
			names = append(names, peer.PeerAddr)
		}
	}
	return names
}

// busRefreshMessage is the bus message that lets a plugin ask the engine for a
// ROUTE-REFRESH on a peer.
const (
	busRefreshMessage     = "bgp:refresh"
	busFilterIRREndpoint  = "/bus/endpoint/" + pluginName
	busEndpointParentPath = "/bus/endpoint"
	busRootPath           = "/bus"
	busKeywordNone        = "none"
	busNamespaceWildcard  = "bgp:*"
)

// refreshDenial identifies which clause in a bus > receive block blocked
// bgp:refresh from /bus/endpoint/bgp-filter-irr.
type refreshDenial uint8

const (
	refreshDenialNone refreshDenial = iota
	refreshDenialAllow
	refreshDenialFrom
	refreshDenialMessageFrom
)

// grantsRefresh reports whether the peer's and group's bus receive blocks
// permit bgp-filter-irr to send bgp:refresh to this peer. By default, every BGP
// peer accepts bgp:refresh from every declared sender; a peer's or group's bus
// block denies it only when its receive allow-list excludes bgp:refresh or its
// receive from / message bgp:refresh from list excludes /bus/endpoint/bgp-filter-irr.
func grantsRefresh(peerMap, groupMap map[string]any) bool {
	return levelAllowsRefresh(groupMap) && levelAllowsRefresh(peerMap)
}

func levelAllowsRefresh(m map[string]any) bool {
	return levelRefreshDenial(m) == refreshDenialNone
}

func levelRefreshDenial(m map[string]any) refreshDenial {
	if m == nil {
		return refreshDenialNone
	}
	bus, ok := m["bus"].(map[string]any)
	if !ok {
		return refreshDenialNone
	}
	recv, ok := bus["receive"].(map[string]any)
	// refuse-by-default: guards grantsRefresh -- absent bus > receive block means default-accept on the bus.
	if !ok {
		return refreshDenialNone
	}
	if rawAllow, stated := recv["allow"]; stated {
		allow := configvalue.LeafList(rawAllow)
		if !busAllowCoversRefresh(allow) {
			return refreshDenialAllow
		}
	}
	if rawFrom, stated := recv["from"]; stated {
		from := configvalue.LeafList(rawFrom)
		if !busPathsCoverFilterIRR(from) {
			return refreshDenialFrom
		}
	}
	if msgs, ok := recv["message"].(map[string]any); ok {
		if msg, ok := msgs[busRefreshMessage].(map[string]any); ok {
			if rawFrom, stated := msg["from"]; stated {
				from := configvalue.LeafList(rawFrom)
				if !busPathsCoverFilterIRR(from) {
					return refreshDenialMessageFrom
				}
			}
		}
	}
	return refreshDenialNone
}

// peerConfigPrefix builds the `set bgp ...` prefix for a standalone or grouped peer.
func peerConfigPrefix(peerName, groupName string) string {
	var tb textbuf.Buffer
	tb.Str("set bgp ")
	if groupName != "" {
		tb.Str("group ").Str(groupName).Byte(' ')
	}
	return tb.Str("peer ").Str(peerName).String()
}

// refreshGrantFix returns the exact config command that lets bgp:refresh from
// /bus/endpoint/bgp-filter-irr through for peerName.
func refreshGrantFix(peerName, groupName string, peerMap, groupMap map[string]any) string {
	if denial := levelRefreshDenial(groupMap); denial != refreshDenialNone && groupName != "" {
		var tb textbuf.Buffer
		return refreshDenialFix(tb.Str("set bgp group ").Str(groupName).String(), denial)
	}
	denial := levelRefreshDenial(peerMap)
	return refreshDenialFix(peerConfigPrefix(peerName, groupName), denial)
}

func refreshDenialFix(prefix string, denial refreshDenial) string {
	var tb textbuf.Buffer
	tb.Str(prefix)
	switch denial {
	case refreshDenialAllow:
		return tb.Str(" bus receive allow ").Str(busRefreshMessage).String()
	case refreshDenialMessageFrom:
		return tb.Str(" bus receive message ").Str(busRefreshMessage).Str(" from ").Str(busFilterIRREndpoint).String()
	case refreshDenialFrom:
		return tb.Str(" bus receive from ").Str(busFilterIRREndpoint).String()
	case refreshDenialNone:
		return tb.Str(" bus receive from ").Str(busFilterIRREndpoint).String()
	default:
		panic("BUG: filter_irr: unhandled refreshDenial")
	}
}

// routeRefreshFix returns the exact config command enabling Route Refresh on peerName.
func routeRefreshFix(peerName, groupName string) string {
	var tb textbuf.Buffer
	return tb.Str(peerConfigPrefix(peerName, groupName)).Str(" session capability route-refresh enable").String()
}

// fixSetPeerIRRASSet returns the config command to set a valid AS-SET on peerName.
func fixSetPeerIRRASSet(peerName string) string {
	var tb textbuf.Buffer
	return tb.Str("set bgp peer ").Str(peerName).Str(" session irr as-set <as-set>").String()
}

// invalidASSet records one peer or group configuring an invalid session irr as-set.
type invalidASSet struct {
	target string
	value  string
	fix    string
	reason string
}

const validASSetFormDesc = "IRR AS-SET names may contain only letters, digits, hyphens, underscores, colons, and periods (for example AS-EXAMPLE or AS64500:AS-CUSTOMERS)"

// findInvalidASSets inspects standalone peers, groups, and grouped peers in
// bgpCfg for any session irr as-set that fails irr.ValidateASSetName. Results
// are sorted deterministically by target.
func findInvalidASSets(bgpCfg map[string]any) []invalidASSet {
	if bgpCfg == nil {
		return nil
	}
	var out []invalidASSet
	if peersMap, ok := bgpCfg["peer"].(map[string]any); ok {
		for peerName, rawPeer := range peersMap {
			peerMap, _ := rawPeer.(map[string]any)
			if inv, bad := checkOwnASSet("peer "+peerName, fixSetPeerIRRASSet(peerName), peerMap); bad {
				out = append(out, inv)
			}
		}
	}
	if groupsMap, ok := bgpCfg["group"].(map[string]any); ok {
		for groupName, rawGroup := range groupsMap {
			groupMap, ok := rawGroup.(map[string]any)
			if !ok {
				continue
			}
			var gFix textbuf.Buffer
			groupFix := gFix.Str("set bgp group ").Str(groupName).Str(" session irr as-set <as-set>").String()
			if inv, bad := checkOwnASSet("group "+groupName, groupFix, groupMap); bad {
				out = append(out, inv)
			}
			peersMap, ok := groupMap["peer"].(map[string]any)
			if !ok {
				continue
			}
			for peerName, rawPeer := range peersMap {
				peerMap, _ := rawPeer.(map[string]any)
				var pFix textbuf.Buffer
				peerFix := pFix.Str(peerConfigPrefix(peerName, groupName)).Str(" session irr as-set <as-set>").String()
				if inv, bad := checkOwnASSet("peer "+peerName, peerFix, peerMap); bad {
					out = append(out, inv)
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b invalidASSet) int {
		return strings.Compare(a.target, b.target)
	})
	return out
}

// checkOwnASSet checks one peer or group map's own session > irr > as-set leaf.
func checkOwnASSet(target, fix string, m map[string]any) (invalidASSet, bool) {
	if m == nil {
		return invalidASSet{}, false
	}
	session, ok := m["session"].(map[string]any)
	if !ok {
		return invalidASSet{}, false
	}
	irrBlock, ok := session["irr"].(map[string]any)
	if !ok {
		return invalidASSet{}, false
	}
	raw, stated := irrBlock["as-set"]
	if !stated {
		return invalidASSet{}, false
	}
	if raw == nil {
		return invalidASSet{}, false
	}
	if asSet, ok := raw.(string); ok {
		if asSet == "" {
			return invalidASSet{}, false
		}
		if err := irr.ValidateASSetName(asSet); err != nil {
			return invalidASSet{
				target: target,
				value:  asSet,
				fix:    fix,
				reason: err.Error(),
			}, true
		}
		return invalidASSet{}, false
	}
	return invalidASSet{
		target: target,
		value:  fmt.Sprint(raw),
		fix:    fix,
		reason: "as-set must be a string",
	}, true
}

// validateIRRASSetConfig refuses any bgp config that declares a peer or group
// session irr as-set failing irr.ValidateASSetName (exact-or-reject, AC-34).
func validateIRRASSetConfig(bgpCfg map[string]any) error {
	invalid := findInvalidASSets(bgpCfg)
	if len(invalid) == 0 {
		return nil
	}
	first := invalid[0]
	var what, why textbuf.Buffer
	what.Str("bgp-filter-irr: ").Str(first.target).Str(" sets invalid session irr as-set ").Quoted(first.value)
	why.Str(validASSetFormDesc).Str(", so bgp-filter-irr cannot fetch or enforce a prefix list for it (").Str(first.reason).Byte(')')
	return opererr.New(what.String(), why.String(), first.fix)
}

func busAllowCoversRefresh(allow []string) bool {
	if len(allow) == 0 {
		return false
	}
	if slices.Contains(allow, busKeywordNone) {
		return false
	}
	for _, entry := range allow {
		if entry == events.TokenWildcard {
			return true
		}
		if entry == busNamespaceWildcard {
			return true
		}
		if entry == busRefreshMessage {
			return true
		}
	}
	return false
}

func busPathsCoverFilterIRR(paths []string) bool {
	if len(paths) == 0 {
		return false
	}
	if slices.Contains(paths, busKeywordNone) {
		return false
	}
	for _, path := range paths {
		if path == events.TokenWildcard {
			return true
		}
		if path == busRootPath {
			return true
		}
		if path == busEndpointParentPath {
			return true
		}
		if path == busFilterIRREndpoint {
			return true
		}
	}
	return false
}

// advertisesRouteRefresh reports whether ze advertises Route Refresh to the
// peer. The peer's `session > capability > route-refresh` decides when it is
// set, and its group's otherwise, as ResolveBGPTree merges the capability
// container key by key. Absent means disabled (reactor config_capabilities.go).
func advertisesRouteRefresh(peerMap, groupMap map[string]any) bool {
	for _, level := range []map[string]any{peerMap, groupMap} {
		capabilities := configjson.GetCapability(level)
		if capabilities == nil {
			continue
		}
		mode, stated := capabilities["route-refresh"].(string)
		if !stated {
			continue
		}
		// The two modes that advertise; disable and refuse do not.
		return mode == "enable" || mode == "require"
	}
	return false
}

// peersMissingRouteRefresh names every enrolled peer to which ze does not
// advertise Route Refresh, so the filter can never ask it for its routes again.
func peersMissingRouteRefresh(cfg *irrConfig) []string {
	var names []string
	for i := range cfg.Peers {
		peer := &cfg.Peers[i]
		if !peer.enrolled() {
			continue
		}
		if peer.RouteRefresh {
			continue
		}
		names = append(names, peer.PeerAddr)
	}
	return names
}

// peersMissingRefreshGrant names every enrolled peer that does not let this
// plugin ask it for its routes again.
func peersMissingRefreshGrant(cfg *irrConfig) []string {
	var names []string
	for i := range cfg.Peers {
		peer := &cfg.Peers[i]
		if !peer.enrolled() {
			continue
		}
		if peer.RefreshGrant {
			continue
		}
		names = append(names, peer.PeerAddr)
	}
	return names
}

func parsePeerIRR(peerAddr string, levels [2]map[string]any) peerIRRConfig {
	p := peerIRRConfig{PeerAddr: peerAddr}
	if v, ok := readUint(effectiveSessionLeaf(levels, "asn", "remote")); ok {
		// An ASN is 32 bits wide. A larger value names no AS, and narrowing it
		// would name a different one, so it stays unset, as a negative value
		// readUint refuses does, and parseIRRConfig leaves the peer out.
		if v <= math.MaxUint32 {
			p.RemoteASN = uint32(v)
		}
	}

	if asSet, ok := effectiveSessionLeaf(levels, "irr", "as-set").(string); ok && asSet != "" {
		if irr.ValidateASSetName(asSet) == nil {
			p.ASSet, p.ASSetFrom = asSet, selectionGroup
			if _, own := sessionLeaf(levels[0], "irr", "as-set"); own {
				p.ASSetFrom = selectionPeer
			}
		} else {
			logger().Warn("irr: ignoring invalid as-set in config",
				"code", codeIRRASSetInvalid,
				"peer", peerAddr,
				"as-set", asSet,
				"fix", fixSetPeerIRRASSet(peerAddr))
		}
	}
	// A leaf neither level states reads as ok == false, and the peer keeps the
	// schema default: filtered.
	if enabled, ok := configvalue.Bool(effectiveSessionLeaf(levels, "irr", "enabled")); ok {
		p.Disabled = !enabled
	}

	return p
}

// effectiveSessionLeaf follows the reactor's session leaf precedence. The
// levels MUST be ordered from the specific peer to the group. The global
// schema has no remote ASN or session IRR settings.
func effectiveSessionLeaf(levels [2]map[string]any, block, leaf string) any {
	for _, level := range levels {
		if value, supplied := sessionLeaf(level, block, leaf); supplied {
			return value
		}
	}
	return nil
}

// sessionLeaf reads `session <block> <leaf>` of one level, and reports whether
// the level states it.
func sessionLeaf(level map[string]any, block, leaf string) (any, bool) {
	settings, _ := level["session"].(map[string]any)
	values, _ := settings[block].(map[string]any)
	value, supplied := values[leaf]
	return value, supplied
}

func readUint(v any) (uint64, bool) {
	switch n := v.(type) {
	case float64:
		if n < 0 {
			return 0, false
		}
		return uint64(n), true
	case int:
		if n < 0 {
			return 0, false
		}
		return uint64(n), true
	case int64:
		if n < 0 {
			return 0, false
		}
		return uint64(n), true //nolint:gosec // range checked above
	case uint64:
		return n, true
	case string:
		x, err := strconv.ParseUint(n, 10, 64)
		if err != nil {
			return 0, false
		}
		return x, true
	default:
		return 0, false
	}
}
