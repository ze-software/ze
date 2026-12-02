// Design: docs/architecture/core-design.md — community filter plugin
// RFC: standards/rfc/short/rfc8195.md — Section 3.2, the relation-to-origin tag filter
// RFC: standards/rfc/short/rfc7454.md — Section 11, the own-Global-Administrator scrub
// RFC: standards/rfc/short/rfc7999.md — Section 3.2, the blackhole propagation guard
// Detail: config.go — config parsing for community definitions and filter rules
// Detail: filter.go — ingress filter (direct payload mutation)
// Detail: egress.go — egress filter (ModAccumulator ops)
// Detail: handler.go — AttrModHandlers for progressive build
// Detail: relation.go — RFC 9234 role to RFC 8195 parameter mapping
// Detail: scrub.go — Section 11 keep-list match
// Detail: blackhole.go — RFC 7999 propagation guard

// Package filter_community implements the bgp-filter-community plugin. It
// allows operators to tag and strip BGP communities on ingress and egress
// using named community definitions and cumulative filter rules.
package filter_community

import (
	"context"
	"errors"
	"fmt"
	"net"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/blackholecfg"
	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

var errFilterCommunityInvalidBgpConfigJson = errors.New("filter-community: invalid bgp config JSON")

var logger = slogutil.LazyLogger("bgp.filter.community")

const configRootBGP = "bgp"

// state holds the plugin's runtime state, the fields of the installed
// communityConfig. Protected by mu for concurrent access from filter closures.
var (
	mu          sync.RWMutex
	definitions communityDefs
	// peerConfigs is keyed by peer name, and by configjson.CapabilityGroupKey for
	// a dynamic group's template. lookupPeerConfigLocked resolves both.
	peerConfigs map[string]filterConfig
	// agreements is the RFC 7999 Section 3.1 agreement of every session, read by
	// the egress gate. It is not inside filterConfig: a peer whose only statement
	// is a blackhole container has no filterConfig (hasAnyRule drops it) and
	// still holds an agreement.
	agreements *blackholeAgreements
	// communityIssues carries internal-defect events raised by the community
	// attribute handlers to the daemon report bus (AC-80).
	communityIssues atomic.Pointer[issuequeue.Queue]
)

// communityConfig is everything the filter reads from the bgp subtree: one
// value, installed whole under mu, so a filter call sees the definitions, the
// per-peer configs and the agreements of one config and never a mix.
type communityConfig struct {
	definitions communityDefs
	peerConfigs map[string]filterConfig
	agreements  *blackholeAgreements
}

// newCommunityConfigTx is the plugin's side of the config transaction: Stage 2
// installs the parsed config, a reload's verify parses the candidate, apply
// installs it and keeps the replaced one, and rollback installs that back.
// Before any install no community is defined and no session agreed.
// notifier tells the reactor which export members an apply or a rollback
// changed (bgp:filter-definition-changed, changedCommunityExports).
func newCommunityConfigTx(notifier filterapi.DefinitionNotifier) *sdk.ConfigTx[communityConfig] {
	parse := configjson.BGPSectionParser("filter-community", errFilterCommunityInvalidBgpConfigJson, parseCommunityConfig)
	published := filterapi.NewDefinitionPublisher(notifier, "bgp-filter-community",
		changedCommunityExports, publishCommunityConfig)
	install := func(cfg communityConfig) error {
		if err := published.Publish(context.Background(), cfg); err != nil {
			return err
		}
		logger().Debug("configured",
			"definitions", len(cfg.definitions),
			"peers-with-filters", len(cfg.peerConfigs),
		)
		return nil
	}
	return sdk.NewConfigTx(communityConfig{}, parse, install)
}

// publishCommunityConfig makes cfg what every later filter call reads. It
// cannot fail.
func publishCommunityConfig(cfg communityConfig) {
	mu.Lock()
	definitions = cfg.definitions
	peerConfigs = cfg.peerConfigs
	agreements = cfg.agreements
	mu.Unlock()
}

// changedCommunityExports answers the export members whose decisions differ
// between two configs. The egress member reads the community definitions, the
// blackhole agreements and each peer's egress tag and strip lists
// (egressFilter); the blackhole-agreement member reads the agreements alone
// (evaluateCommunityFilter). An edit of only the ingress side changes neither.
func changedCommunityExports(before, after communityConfig) []string {
	var changed []string
	agreementsChanged := !reflect.DeepEqual(before.agreements, after.agreements)
	if agreementsChanged {
		changed = append(changed, blackholeFilterName)
	}
	egressChanged := agreementsChanged || !reflect.DeepEqual(before.definitions, after.definitions) ||
		!reflect.DeepEqual(egressSides(before.peerConfigs), egressSides(after.peerConfigs))
	if egressChanged {
		changed = append(changed, egressFilterName)
	}
	return changed
}

// egressSide is what the egress member reads of one peer's filter config.
type egressSide struct {
	tag, strip []string
}

// egressSides projects each peer's filter config to its egress side. Every
// key is kept, even one with neither list: lookupPeerConfigLocked answers a
// peer's own entry before its group's, so a removed entry can change the lists
// the peer reads.
func egressSides(configs map[string]filterConfig) map[string]egressSide {
	sides := make(map[string]egressSide, len(configs))
	for name, fc := range configs {
		sides[name] = egressSide{tag: fc.egressTag, strip: fc.egressStrip}
	}
	return sides
}

// parseBlackholeAgreements resolves and re-keys every session's blackhole
// container. A malformed value is refused, as blackholecfg.Parse refuses it.
func parseBlackholeAgreements(bgpCfg map[string]any) (*blackholeAgreements, error) {
	rules, err := blackholecfg.Parse(bgpCfg)
	if err != nil {
		return nil, fmt.Errorf("blackhole: %w", err)
	}
	return newBlackholeAgreements(rules)
}

// runFilterCommunity runs the community filter plugin using the SDK RPC
// protocol. This is the in-process entry point called via
// InternalPluginRunner.
func runFilterCommunity(conn net.Conn) int {
	p := sdk.NewWithConn("bgp-filter-community", conn)
	defer p.Close() //nolint:errcheck // best-effort cleanup

	issues := issuequeue.Start(p)
	communityIssues.Store(issues)
	defer func() {
		communityIssues.Store(nil)
		issues.Stop()
	}()

	newCommunityConfigTx(p).Register(p)
	p.OnFilter(evaluateCommunityFilter)

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig: []string{configRootBGP},
		// The same declarations register.go makes (communityFilterDecls,
		// communityInsertions), so Stage 1 and the compiled registry agree.
		Filters:          communityFilterDecls(),
		FilterInsertions: communityInsertions(),
		Sends:            filterapi.DefinitionSends(),
	}); err != nil {
		logger().Error("filter-community plugin failed", "error", err)
		return 1
	}

	return 0
}

// parseCommunityConfig parses community definitions and per-peer filter
// configs from the raw BGP config subtree, accumulating filter tag/strip
// lists across bgp-level, group-level. Peer-level (same inheritance as
// ResolveBGPTree). It changes no state: a refused verify runs it too.
func parseCommunityConfig(bgpCfg map[string]any) (communityConfig, error) {
	defs, err := parseCommunityDefinitions(bgpCfg)
	if err != nil {
		return communityConfig{}, fmt.Errorf("community definitions: %w", err)
	}

	// BGP-level filter config (applies to all peers as base).
	bgpFilter := parseFilterConfig(bgpCfg)

	// Parse per-peer filter configs, accumulating bgp + group + peer levels.
	configs := make(map[string]filterConfig)
	var memberErr error
	configjson.ForEachPeer(bgpCfg, func(peerName string, peerMap, groupMap map[string]any, origin configjson.PeerOrigin) {
		// Layer 1: BGP-level defaults.
		fc := bgpFilter

		// Layer 2: Group-level (if peer is in a group).
		if groupMap != nil {
			groupFilter := parseFilterConfig(groupMap)
			fc = mergeFilterConfigs(fc, groupFilter)
		}

		// Layer 3: Peer-level (highest precedence).
		if peerMap != nil {
			peerFilter := parseFilterConfig(peerMap)
			fc = mergeFilterConfigs(fc, peerFilter)
		}

		if !fc.hasAnyRule() {
			return
		}
		subject := configjson.CapabilitySelector(peerName, origin)
		if memberErr == nil {
			memberErr = checkCommunityMembers(subject, fc, collectCommunityChains(bgpCfg, groupMap, peerMap))
		}

		// A dynamic group's template is keyed by configjson.CapabilitySelector
		// rather than by its bare name. This map is keyed by peer NAME and read
		// by src.Name / dest.Name below, and a group name and a peer name share no
		// uniqueness check: config.ResolveBGPTree refuses a duplicate PEER name and
		// never compares a group's against it, so `bgp { peer ix {...} group ix
		// {...} }` loads. Under the bare name the group's template would overwrite
		// that peer's entry -- groups are visited after standalone peers -- and the
		// peer would silently get another object's community policy. The "group:"
		// prefix cannot collide: naming.ValidateNodeName accepts no ":".
		//
		// lookupPeerConfigLocked reads the entry back for a peer the reactor built
		// from that template, which carries the group's name and nothing else the
		// config document holds.
		configs[subject] = fc
	})
	if memberErr != nil {
		return communityConfig{}, memberErr
	}

	// Validate all referenced community names exist.
	for subject, fc := range configs {
		for _, refs := range [][]string{fc.ingressTag, fc.ingressStrip, fc.egressTag, fc.egressStrip} {
			if err := validateCommunityRefs(defs, refs); err != nil {
				return communityConfig{}, fmt.Errorf("%s: %w", configLabel(subject), err)
			}
		}
		if err := validateScrubKeepList(fc); err != nil {
			return communityConfig{}, fmt.Errorf("%s: %w", configLabel(subject), err)
		}
	}

	agreed, err := parseBlackholeAgreements(bgpCfg)
	if err != nil {
		return communityConfig{}, err
	}
	return communityConfig{definitions: defs, peerConfigs: configs, agreements: agreed}, nil
}

// configLabel names the config object an error is about, reading the key back.
// A template's key carries the "group:" prefix configjson.CapabilitySelector
// added, and "peer group:ix" would tell the operator to look at a peer that does
// not exist.
func configLabel(key string) string {
	var tb textbuf.Buffer
	if group, found := strings.CutPrefix(key, configjson.GroupKeyPrefix); found {
		return tb.Str("group ").Str(group).String()
	}
	return tb.Str("peer ").Str(key).String()
}

// lookupPeerConfigLocked resolves one peer's community filter config: the peer's
// own entry first, then the template of the dynamic group it was created from.
//
// A peer built from a listen-range group appears nowhere in the config document,
// so the group's name is the only identity it shares with what the operator
// wrote. The order is the config's own precedence: what a peer states beats what
// its group states. A named peer keeps its own entry, which already carries the
// group's leaves merged in at parse time.
//
// The caller MUST branch on the second value rather than on the zero
// filterConfig. That value reads as "this peer has no community policy", which
// is the permissive answer, so a miss nothing can tell from a deliberate absence
// is the trap ai/rules/evidence.md names.
//
// The caller holds mu.
func lookupPeerConfigLocked(name, group string) (filterConfig, bool) {
	if name != "" {
		if fc, ok := peerConfigs[name]; ok {
			return fc, true
		}
	}
	if group != "" {
		if fc, ok := peerConfigs[configjson.CapabilityGroupKey(group)]; ok {
			return fc, true
		}
	}
	return filterConfig{}, false
}

// ingressFilter returns the ingress member's rewritten payload, or nil when
// unchanged. evaluateCommunityFilter accepts the route and derives its edits.
// It looks up the source peer's filter config and applies strip, RFC 7454
// Section 11 scrub, RFC 7999 propagation guard, then tag.
func ingressFilter(src filterapi.PeerFilterInfo, payload []byte, _ map[string]any) []byte {
	mu.RLock()
	defs := definitions
	fc, hasCfg := lookupPeerConfigLocked(src.Name, src.GroupName)
	mu.RUnlock()

	if !hasCfg {
		return nil
	}

	modified := applyIngressFilter(payload, defs, fc, src.LocalAS, src.PeerAS, src.RouteServerAS)
	if modified != nil {
		logger().Info("community ingress applied",
			"peer", src.Name,
			"tag", fc.ingressTag,
			"strip", fc.ingressStrip,
			"scrub-own-ga", fc.scrubEnabled(),
			"blackhole-propagation", fc.blackholeGuardToken(),
		)
	}
	return modified
}

// relationIngressFilter returns the relation member's rewritten payload, or
// nil when unchanged. evaluateCommunityFilter accepts the route and derives its edits.
//
// It is a SECOND member rather than a step inside ingressFilter above, and
// the reason is ordering rather than tidiness. The relation parameter derives
// from what the source peer IS to us, which only the role plugin can answer.
// That plugin publishes the answer (src-peer-role) from its OTC procedure, a
// member it inserts; the config loader places every inserted member ahead of
// the operator's, so the relation member always reads the answer written.
// The operator orders ingress and relation against each other by their
// position in the chain.
func relationIngressFilter(src filterapi.PeerFilterInfo, payload []byte, meta map[string]any) []byte {
	mu.RLock()
	fc, hasCfg := lookupPeerConfigLocked(src.Name, src.GroupName)
	mu.RUnlock()

	if !hasCfg || !fc.relationTagEnabled() {
		return nil
	}

	// iBGP carries no customer/peer/provider relation: the source is inside
	// the local AS, so RFC 8195 Section 3.2 has nothing to state about it. A
	// tag written here would be a claim about a relationship that does not
	// exist. IsIBGP is the one rule (PeerSettings.IsIBGP): comparing PeerAS
	// with LocalAS reads an RFC 7705 migration session as EBGP and tags it.
	if src.IsIBGP {
		return nil
	}

	peerRole := relationPeerRoleFromMeta(meta)
	modified := applyRelationTag(payload, fc, src.LocalAS, peerRole)
	if modified != nil {
		logger().Info("community relation tag applied",
			"peer", src.Name,
			"peer-role", peerRole,
			"function", fc.relationFunctionNumber(),
			"parameter", relationParameterFor(peerRole),
		)
	}
	return modified
}

// egressFilter is the decision the egress member answers
// (evaluateCommunityFilter). It withholds a
// BLACKHOLE-tagged route from a bilateral eBGP destination that did not agree
// to the community, then looks up the destination peer's filter config and
// accumulates ops.
//
// The agreement gate runs before the filterConfig lookup's early return,
// because a destination with no community policy still owes the agreement.
func egressFilter(_, dest filterapi.PeerFilterInfo, payload []byte, _ map[string]any, mods *filterapi.ModAccumulator) bool {
	mu.RLock()
	defs := definitions
	agreed := agreements
	fc, hasCfg := lookupPeerConfigLocked(dest.Name, dest.GroupName)
	mu.RUnlock()

	// RFC 7999 Section 3.1.
	if blackholeReadvertiseRefused(agreed, dest, payload) {
		logger().Debug("blackhole route withheld: destination did not agree to the BLACKHOLE community",
			"code", codeDoctorBGPBlackholeWithheld,
			"dest", dest.Address, "dest-name", dest.Name)
		return false
	}

	if !hasCfg {
		return true
	}

	applyEgressFilter(defs, fc, mods)
	return true
}
