// Design: docs/guide/graceful-restart.md -- long-lived stale routes toward a neighbor without LLGR
// RFC: standards/rfc/short/rfc9494.md -- Section 4.6, optional partial deployment
// Related: gr_egress.go -- LLGREgressFilter, which reads the setting for each stale route
// Related: gr_capability.go -- refuseUncarriedGRSections, the refusal validate, commit and start share
// Related: doctor_runtime.go -- grRuntimeConfig, the transaction value that holds the settings

package gr

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// The leaf session > advertise-llgr-stale and its two values
// (ze-graceful-restart.yang).
const (
	advertiseStaleLeaf    = "advertise-llgr-stale"
	advertiseStaleEnable  = "enable"
	advertiseStaleDisable = "disable"
)

// advertiseStalePeers holds the effective advertise-llgr-stale value of each
// peer of one network instance whose own block or group states one, the peer's
// block first. A static peer is keyed by its name, a dynamic group by
// configjson.GroupKey.
//
// A static peer that says disable keeps its entry: without it, a lookup would
// fall through to the entry of a dynamic group that also names the peer.
type advertiseStalePeers map[configjson.PeerConfigKey]bool

// advertiseStaleSettings holds the peers of each normalized network instance.
// It is immutable once published.
type advertiseStaleSettings map[string]advertiseStalePeers

// staleAdvertising is what the egress step reads of advertise-llgr-stale while
// one plugin run serves routes: the installed settings, and which external
// members of a listen range it has already named in the log. The zero value has
// the setting on for no peer. Safe for concurrent use.
type staleAdvertising struct {
	settings atomic.Pointer[advertiseStaleSettings]

	mu sync.Mutex
	// externalNoted is, per external member of a listen range, the last
	// connection the log named. onPeerRemoved drops the member's entry.
	externalNoted map[externalMemberKey]uint64
}

// externalMemberKey names one neighbor of one normalized network instance by
// its immutable owner.
type externalMemberKey struct {
	instance string
	owner    uint64
}

// enabledFor reports whether configuration lets dest have a long-lived stale
// route without LLGR. A member of a listen range is in no config document, so
// its group answers for it.
func (a *staleAdvertising) enabledFor(dest *filterapi.PeerFilterInfo) bool {
	// refuse-by-default: guards LLGREgressFilter -- a state built with no settings leaves the RFC 9494 Section 4.3 default, a withdrawal
	if a == nil {
		return false
	}
	settings := a.settings.Load()
	// refuse-by-default: guards LLGREgressFilter -- settings not installed yet leave the RFC 9494 Section 4.3 default, a withdrawal
	if settings == nil {
		return false
	}
	peers := (*settings)[normalizeGRInstance(dest.NetworkInstance)]
	enabled, configured := configjson.LookupPeerConfig(peers, "", dest.Name, dest.GroupName)
	return configured && enabled
}

// noteExternalMember logs, once per session, that a member of a listen range
// gets no long-lived stale route although its group has the setting on, because
// its session is external. A static peer shown to be external is refused with
// its configuration, so it never reaches this line.
func (a *staleAdvertising) noteExternalMember(dest *filterapi.PeerFilterInfo) {
	key := externalMemberKey{instance: normalizeGRInstance(dest.NetworkInstance), owner: dest.PeerOwner}
	if !a.firstForSession(key, dest.ConnectionID) {
		return
	}
	logger().Info("long-lived stale routes are withdrawn from this member: its session is external",
		"network-instance", key.instance,
		"peer", dest.Name,
		"group", dest.GroupName,
		"address", dest.Address,
		"peer-as", dest.PeerAS,
		"local-as", dest.LocalAS,
		"setting", advertiseStaleLeaf,
		"rfc", "RFC 9494 Section 4.6")
}

// firstForSession records connectionID as the last connection noted for key and
// reports whether it was not already.
func (a *staleAdvertising) firstForSession(key externalMemberKey, connectionID uint64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if last, noted := a.externalNoted[key]; noted {
		if last == connectionID {
			return false
		}
	}
	if a.externalNoted == nil {
		a.externalNoted = make(map[externalMemberKey]uint64)
	}
	a.externalNoted[key] = connectionID
	return true
}

// forgetMember drops what the log remembers of a removed neighbor.
func (a *staleAdvertising) forgetMember(instance string, owner uint64) {
	a.mu.Lock()
	delete(a.externalNoted, externalMemberKey{instance: normalizeGRInstance(instance), owner: owner})
	a.mu.Unlock()
}

// advertiseStaleValue reads session advertise-llgr-stale of one peer or group.
func advertiseStaleValue(block map[string]any) (enabled, configured bool) {
	session, _ := block["session"].(map[string]any) // no session container states no value
	value, present := session[advertiseStaleLeaf]
	// refuse-by-default: guards effectiveAdvertiseStale -- configured is false, so the caller reads the next layer
	if !present {
		return false, false
	}
	return value == advertiseStaleEnable, true
}

// effectiveAdvertiseStale answers the value that governs one peer: its own when
// it states one, else its group's.
func effectiveAdvertiseStale(peerMap, groupMap map[string]any) (enabled, configured bool) {
	if own, stated := advertiseStaleValue(peerMap); stated {
		return own, true
	}
	return advertiseStaleValue(groupMap)
}

// advertiseStaleOf reads the settings of one network instance's bgp subtree,
// nil when no peer and no group states one.
func advertiseStaleOf(bgpSubtree map[string]any) advertiseStalePeers {
	var peers advertiseStalePeers
	configjson.ForEachPeer(bgpSubtree, func(name string, peerMap, groupMap map[string]any, origin configjson.PeerOrigin) {
		enabled, configured := effectiveAdvertiseStale(peerMap, groupMap)
		if !configured {
			return
		}
		key := configjson.PeerConfigKey{ID: name}
		if origin.Template {
			key = configjson.GroupKey(origin.Group)
		}
		if peers == nil {
			peers = make(advertiseStalePeers)
		}
		peers[key] = enabled
	})
	return peers
}

// parseAdvertiseStale reads the settings one delivery holds over running. An
// instance the delivery does not name keeps its settings, and one delivered
// with no bgp block loses them.
func parseAdvertiseStale(running advertiseStaleSettings, sections []sdk.ConfigSection) (advertiseStaleSettings, error) {
	next := make(advertiseStaleSettings, len(running))
	maps.Copy(next, running)
	for _, section := range sections {
		var instance string
		var bgpSubtree map[string]any
		switch section.Root {
		case configRootBGP:
			// JSON that cannot be read states no setting here: the capability
			// extractor refuses the same section with the cause.
			bgpSubtree, _ = configjson.ParseBGPSubtree(section.Data)
		case instanceRootBGP:
			var err error
			instance, bgpSubtree, _, err = parseGRInstanceBGPSection(section)
			if err != nil {
				return nil, err
			}
		default:
			continue // a root this plugin did not ask for holds no peer
		}
		delete(next, instance)
		if peers := advertiseStaleOf(bgpSubtree); len(peers) > 0 {
			next[instance] = peers
		}
	}
	return next, nil
}

// changedAdvertiseStale answers the peers and dynamic groups for which
// llgr-egress decides differently between two configs. A peer that states no
// value and one that states disable get the same decision, so a move between
// the two changes nothing.
func changedAdvertiseStale(before, after grRuntimeConfig) filterapi.DefinitionChange {
	var change filterapi.DefinitionChange
	note := func(key configjson.PeerConfigKey) {
		change.Filters = []string{llgrEgressFilterName}
		if key.Template {
			change.Groups = append(change.Groups, key.ID)
			return
		}
		change.Peers = append(change.Peers, key.ID)
	}
	for instance, peers := range before.advertiseStale {
		for key, was := range peers {
			if was != after.advertiseStale[instance][key] {
				note(key)
			}
		}
	}
	for instance, peers := range after.advertiseStale {
		for key, enabled := range peers {
			if _, had := before.advertiseStale[instance][key]; had {
				continue // compared above
			}
			if enabled {
				note(key)
			}
		}
	}
	return change
}

// newRuntimeConfigTx returns the plugin's side of the config transaction. An
// install replaces the capability omissions the doctor check reports and the
// advertise-llgr-stale settings the egress step reads. notifier tells the
// reactor which peers and groups the settings changed for, so a commit sends
// them their stale routes, or the withdrawals, with no session restart.
func (gp *grPlugin) newRuntimeConfigTx(notifier filterapi.DefinitionNotifier) *filterapi.DefinitionTx[grRuntimeConfig] {
	published := filterapi.NewScopedDefinitionPublisher(notifier, grPluginName, changedAdvertiseStale,
		func(cfg grRuntimeConfig) {
			gp.setCapabilityOmissions(cfg.omissions)
			gp.staleAdvertising.settings.Store(&cfg.advertiseStale)
		})
	parse := func(sections []sdk.ConfigSection) (grRuntimeConfig, bool, error) {
		running := gp.staleAdvertising.settings.Load()
		if running == nil {
			return parseGRRuntimeConfig(sections)
		}
		return parseGRRuntimeConfigOver(*running, sections)
	}
	install := func(cfg grRuntimeConfig) error {
		return published.Publish(context.Background(), cfg)
	}
	return filterapi.NewDefinitionTx(grRuntimeConfig{}, parse, published, install)
}

// externalStalePeer is one peer whose configuration has the setting on and
// shows its session to be external.
type externalStalePeer struct {
	name, group       string
	remoteAS, localAS uint32
	// groupEnables reports that the peer's group has the setting on, so the peer
	// has to state disable: with its own line deleted, the group's would govern.
	groupEnables bool
}

// refuseExternalAdvertiseStale refuses advertise-llgr-stale enable on every peer
// that configuration shows to be external, whether the peer or its group states
// it. A dynamic group is not judged, because the AS of a member arrives in its
// OPEN, and neither is a peer with no configured AS pair: the egress step judges
// the session of both.
func refuseExternalAdvertiseStale(instance string, bgpSubtree map[string]any) error {
	var external []externalStalePeer
	var unreadable error
	configjson.ForEachPeer(bgpSubtree, func(name string, peerMap, groupMap map[string]any, origin configjson.PeerOrigin) {
		if origin.Template {
			return
		}
		if enabled, _ := effectiveAdvertiseStale(peerMap, groupMap); !enabled {
			return // an unstated value is not enabled
		}
		peer, isExternal, err := judgeStalePeer([]map[string]any{peerMap, groupMap, bgpSubtree})
		if err != nil {
			unreadable = fmt.Errorf("bgp-gr: %speer %s: %w", instanceErrorPrefix(instance), name, err)
			return
		}
		if !isExternal {
			return
		}
		peer.name, peer.group = name, origin.Group
		peer.groupEnables, _ = advertiseStaleValue(groupMap) // an unstated group value is not enabled
		external = append(external, peer)
	})
	if unreadable != nil {
		return unreadable
	}
	if len(external) == 0 {
		return nil
	}
	slices.SortFunc(external, func(a, b externalStalePeer) int {
		return cmp.Or(cmp.Compare(a.group, b.group), cmp.Compare(a.name, b.name))
	})
	return externalAdvertiseStaleRefusal(instance, external)
}

// judgeStalePeer reports whether configuration shows the session of one peer to
// be external. layers are the peer, its group and the bgp block.
func judgeStalePeer(layers []map[string]any) (peer externalStalePeer, external bool, err error) {
	remoteAS, hasRemote, err := configjson.SessionASN("remote", layers)
	if err != nil {
		return externalStalePeer{}, false, err
	}
	// refuse-by-default: guards refuseExternalAdvertiseStale -- an unstated AS is unknown, not external, and LLGREgressFilter judges that session by its own class
	if !hasRemote {
		return externalStalePeer{}, false, nil
	}
	localAS, hasLocal, err := configjson.SessionASN("local", layers)
	if err != nil {
		return externalStalePeer{}, false, err
	}
	// refuse-by-default: guards refuseExternalAdvertiseStale -- an unstated AS is unknown, not external, and LLGREgressFilter judges that session by its own class
	if !hasLocal {
		return externalStalePeer{}, false, nil
	}
	migrationAS, _, err := configjson.SessionASN("migration", layers) // none reads as 0, which is no peer's AS
	if err != nil {
		return externalStalePeer{}, false, err
	}
	// The reactor's own rule, so an RFC 7705 migration session is internal here too.
	external = !filterapi.InternalSession(remoteAS, localAS, migrationAS)
	return externalStalePeer{remoteAS: remoteAS, localAS: localAS}, external, nil
}

// externalAdvertiseStaleRefusal names every peer in one refusal, with one fix
// line per peer.
func externalAdvertiseStaleRefusal(instance string, external []externalStalePeer) error {
	var problem textbuf.Buffer
	problem.Str("bgp-gr: ").Str(instanceErrorPrefix(instance)).
		Str("session advertise-llgr-stale enable is set for an external peer: ")
	fixes := make([]string, len(external))
	for i, peer := range external {
		if i > 0 {
			problem.Str(", ")
		}
		problem.Str("peer ").Str(peer.name).
			Str(" (remote AS ").Str(textbuf.StringUint(uint64(peer.remoteAS))).
			Str(", local AS ").Str(textbuf.StringUint(uint64(peer.localAS))).Str(")")
		fixes[i] = peer.fix(instance)
	}
	// RFC 9494 Section 4.6: "The neighbors MUST be internal (Internal BGP (IBGP) or
	// Confederation) neighbors."
	return opererr.New(problem.String(),
		`Ze sends a long-lived stale route to a neighbor without LLGR under RFC 9494 Section 4.6, whose first condition is "The neighbors MUST be internal"`,
		strings.Join(fixes, "\n"))
}

// fix answers the command that takes the setting off this peer.
func (p externalStalePeer) fix(instance string) string {
	verb, value := "delete ", ""
	if p.groupEnables {
		verb, value = "set ", " "+advertiseStaleDisable
	}
	var tb textbuf.Buffer
	tb.Str(verb)
	if instance != "" {
		tb.Str("network instance ").Str(instance).Str(" ")
	}
	tb.Str("bgp ")
	if p.group != "" {
		tb.Str("group ").Str(p.group).Str(" ")
	}
	return tb.Str("peer ").Str(p.name).Str(" session ").Str(advertiseStaleLeaf).Str(value).String()
}

// instanceErrorPrefix names a named network instance in front of an error text.
func instanceErrorPrefix(instance string) string {
	if instance == "" {
		return ""
	}
	var tb textbuf.Buffer
	return tb.Str("network instance ").Str(instance).Str(": ").String()
}
