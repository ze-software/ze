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
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/blackholecfg"
	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

var errFilterCommunityInvalidBgpConfigJson = errors.New("filter-community: invalid bgp config JSON")

var logger = slogutil.LazyLogger("bgp.filter.community")

const configRootBGP = "bgp"

// communityState holds one network instance's runtime community rules and
// blackhole agreements. Guarded by mu.
type communityState struct {
	definitions communityDefs
	peerConfigs map[string]filterConfig
	agreements  *blackholeAgreements
}

// state holds the plugin's runtime state, the fields of the installed
// communityConfig. Protected by mu for concurrent access from filter closures.
var (
	mu          sync.RWMutex
	definitions communityDefs
	// peerConfigs is keyed by peer name, and by configjson.CapabilityGroupKey for
	// a dynamic group's template in the default network instance.
	peerConfigs map[string]filterConfig
	// agreements is the RFC 7999 Section 3.1 agreement of every default-instance
	// session, read by the egress gate.
	agreements *blackholeAgreements
	// instances holds per-VRF runtime state keyed by canonical network instance
	// ("" for default, VRF name for named instances).
	instances map[string]*communityState
	// communityIssues carries internal-defect events raised by the community
	// attribute handlers to the daemon report bus (AC-80).
	communityIssues atomic.Pointer[issuequeue.Queue]
)

func normalizeCommunityInstance(instance string) string {
	if instance == "" {
		return ""
	}
	if instance == ni.DefaultName {
		return ""
	}
	return instance
}

// bgpBlackholeConfig records the bgp-level blackhole block so a global edit
// emits an unscoped commit notice rather than a per-peer one.
type bgpBlackholeConfig struct {
	communities []attribute.Community
	authorized  []netip.Prefix
}

// communityInstanceConfig holds one network instance's parsed community config.
type communityInstanceConfig struct {
	definitions  communityDefs
	peerConfigs  map[string]filterConfig
	peerAddrs    map[string]string
	agreements   *blackholeAgreements
	bgpEgress    egressSide
	bgpBlackhole bgpBlackholeConfig
	rawBlackhole *blackholecfg.Raw
}

// communityConfig is everything the filter reads from the bgp,
// network/instance/*/bgp, and policy subtrees: one value, installed whole
// under mu, so a filter call sees the definitions, the per-peer configs and
// the agreements of one config and never a mix.
type communityConfig struct {
	definitions   communityDefs
	peerConfigs   map[string]filterConfig
	peerAddrs     map[string]string
	agreements    *blackholeAgreements
	bgpEgress     egressSide
	bgpBlackhole  bgpBlackholeConfig
	rawBlackhole  *blackholecfg.Raw
	instances     map[string]*communityInstanceConfig
	addressGroups map[string]any
}

// newCommunityConfigTx is the plugin's side of the config transaction: Stage 2
// installs the parsed config, a reload's verify parses the candidate, apply
// installs it and keeps the replaced one, rollback installs that back, and
// committed emits the scoped commit-phase definition notice. Before any
// install no community is defined and no session agreed. notifier tells the
// reactor which export members an apply, rollback, or commit changed
// (bgp:filter-definition-changed, changedCommunityExports).
func newCommunityConfigTx(notifier filterapi.DefinitionNotifier) *filterapi.DefinitionTx[communityConfig] {
	var running atomic.Pointer[communityConfig]
	parse := func(sections []sdk.ConfigSection) (communityConfig, bool, error) {
		var base communityConfig
		if current := running.Load(); current != nil {
			base = *current
		}
		return parseCommunitySections(base, sections)
	}
	published := filterapi.NewScopedDefinitionPublisher(notifier, "bgp-filter-community",
		changedCommunityExports, publishCommunityConfig)
	install := func(cfg communityConfig) error {
		if err := published.Publish(context.Background(), cfg); err != nil {
			return err
		}
		running.Store(&cfg)
		logger().Debug("configured",
			"definitions", len(cfg.definitions),
			"peers-with-filters", len(cfg.peerConfigs),
		)
		return nil
	}
	return filterapi.NewDefinitionTx(communityConfig{}, parse, published, install)
}

func parseCommunityInstanceBGPSection(section sdk.ConfigSection) (map[string]any, string, error) {
	if section.NetworkInstance == "" {
		return nil, "", errors.New("filter-community: network instance bgp section: missing network-instance name")
	}
	if section.NetworkInstance == ni.DefaultName {
		return nil, "", fmt.Errorf("filter-community: network instance %s bgp section: default instance belongs at top-level bgp", section.NetworkInstance)
	}
	inst, err := rpc.NormalizeWireNetworkInstance(section.NetworkInstance)
	if err != nil {
		return nil, "", fmt.Errorf("filter-community: %w", err)
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(section.Data), &root); err != nil {
		return nil, inst, errFilterCommunityInvalidBgpConfigJson
	}
	if root == nil {
		return nil, inst, errFilterCommunityInvalidBgpConfigJson
	}
	if len(root) == 0 {
		return nil, inst, nil
	}
	networkMap := configvalue.Section(ni.ConfigRoot, root)
	if networkMap == nil {
		return nil, inst, fmt.Errorf("filter-community: network instance %s bgp section: missing %s container", inst, ni.ConfigRoot)
	}
	entries := configvalue.ListEntries(networkMap[ni.InstanceListKey])
	if len(entries) == 0 {
		return nil, inst, nil
	}
	if len(entries) > 1 {
		return nil, inst, fmt.Errorf("filter-community: network instance %s bgp section: holds %d instances, want 1", inst, len(entries))
	}
	if entries[0].Key != inst {
		return nil, inst, fmt.Errorf("filter-community: network instance %s bgp section: holds instance %q", inst, entries[0].Key)
	}
	rawBGP, present := entries[0].Fields[configRootBGP]
	// refuse-by-default: guards parseCommunitySections -- an instance entry with no bgp container removes that instance's community state
	if !present {
		return nil, inst, nil
	}
	subtree, ok := rawBGP.(map[string]any)
	if !ok {
		return nil, inst, fmt.Errorf("filter-community: network instance %s bgp section: bgp value holds %T, not an object", inst, rawBGP)
	}
	return subtree, inst, nil
}

// parseCommunitySections applies delivered bgp, network/instance/*/bgp, and
// policy roots over base in either section order. An omitted root retains
// base's state; an empty policy root clears address groups.
func parseCommunitySections(base communityConfig, sections []sdk.ConfigSection) (communityConfig, bool, error) {
	var bgpCfg map[string]any
	hasBGP := false
	instanceTrees := make(map[string]map[string]any)
	hasInstanceBGP := false
	addressGroups := base.addressGroups
	hasPolicy := false
	for _, section := range sections {
		switch section.Root {
		case policy.RootName:
			decoded, err := decodeCommunityAddressGroups(section.Data)
			if err != nil {
				return communityConfig{}, false, err
			}
			addressGroups = decoded
			hasPolicy = true
		case configRootBGP:
			parsed, ok := configjson.ParseBGPSubtree(section.Data)
			if !ok {
				return communityConfig{}, false, errFilterCommunityInvalidBgpConfigJson
			}
			bgpCfg = parsed
			hasBGP = true
		case instanceRootBGP:
			parsed, inst, err := parseCommunityInstanceBGPSection(section)
			if err != nil {
				return communityConfig{}, false, err
			}
			instanceTrees[inst] = parsed
			hasInstanceBGP = true
		}
	}
	if !hasBGP && !hasInstanceBGP && !hasPolicy {
		return communityConfig{}, false, nil
	}
	groups := lookupFromAddressGroups(addressGroups)
	cfg := base
	cfg.addressGroups = addressGroups
	if hasBGP {
		parsed, err := parseCommunityConfig(bgpCfg, groups)
		if err != nil {
			return communityConfig{}, false, fmt.Errorf("filter-community: %w", err)
		}
		cfg.definitions = parsed.definitions
		cfg.peerConfigs = parsed.peerConfigs
		cfg.peerAddrs = parsed.peerAddrs
		cfg.agreements = parsed.agreements
		cfg.bgpEgress = parsed.bgpEgress
		cfg.bgpBlackhole = parsed.bgpBlackhole
		cfg.rawBlackhole = parsed.rawBlackhole
	} else if hasPolicy && cfg.rawBlackhole != nil {
		agreed, err := resolveBlackholeAgreements(cfg.rawBlackhole, groups)
		if err != nil {
			return communityConfig{}, false, fmt.Errorf("filter-community: %w", err)
		}
		bgpBlackhole, err := resolveBGPBlackhole(cfg.rawBlackhole, groups)
		if err != nil {
			return communityConfig{}, false, fmt.Errorf("filter-community: %w", err)
		}
		cfg.agreements = agreed
		cfg.bgpBlackhole = bgpBlackhole
	}

	nextInstances := make(map[string]*communityInstanceConfig, len(base.instances)+len(instanceTrees))
	if hasInstanceBGP {
		for inst, prev := range base.instances {
			if _, delivered := instanceTrees[inst]; delivered {
				continue
			}
			if prev == nil {
				continue
			}
			copied := *prev
			if hasPolicy && copied.rawBlackhole != nil {
				agreed, err := resolveBlackholeAgreements(copied.rawBlackhole, groups)
				if err != nil {
					return communityConfig{}, false, fmt.Errorf("filter-community: network instance %s: %w", inst, err)
				}
				bgpBlackhole, err := resolveBGPBlackhole(copied.rawBlackhole, groups)
				if err != nil {
					return communityConfig{}, false, fmt.Errorf("filter-community: network instance %s: %w", inst, err)
				}
				copied.agreements = agreed
				copied.bgpBlackhole = bgpBlackhole
			}
			nextInstances[inst] = &copied
		}
		for _, inst := range slices.Sorted(maps.Keys(instanceTrees)) {
			tree := instanceTrees[inst]
			if len(tree) == 0 {
				continue
			}
			parsed, err := parseCommunityConfig(tree, groups)
			if err != nil {
				return communityConfig{}, false, fmt.Errorf("filter-community: network instance %s: %w", inst, err)
			}
			nextInstances[inst] = &communityInstanceConfig{
				definitions:  parsed.definitions,
				peerConfigs:  parsed.peerConfigs,
				peerAddrs:    parsed.peerAddrs,
				agreements:   parsed.agreements,
				bgpEgress:    parsed.bgpEgress,
				bgpBlackhole: parsed.bgpBlackhole,
				rawBlackhole: parsed.rawBlackhole,
			}
		}
	} else {
		for inst, prev := range base.instances {
			if prev == nil {
				continue
			}
			copied := *prev
			if hasPolicy && copied.rawBlackhole != nil {
				agreed, err := resolveBlackholeAgreements(copied.rawBlackhole, groups)
				if err != nil {
					return communityConfig{}, false, fmt.Errorf("filter-community: network instance %s: %w", inst, err)
				}
				bgpBlackhole, err := resolveBGPBlackhole(copied.rawBlackhole, groups)
				if err != nil {
					return communityConfig{}, false, fmt.Errorf("filter-community: network instance %s: %w", inst, err)
				}
				copied.agreements = agreed
				copied.bgpBlackhole = bgpBlackhole
			}
			nextInstances[inst] = &copied
		}
	}
	if len(nextInstances) > 0 {
		cfg.instances = nextInstances
	} else {
		cfg.instances = nil
	}
	return cfg, true, nil
}

// decodeCommunityAddressGroups extracts the address-group map from a delivered
// policy section JSON payload. An empty delivery or a policy section with no
// address-group container yields a non-nil empty map so lookupFromAddressGroups
// treats the section as delivered with zero groups.
func decodeCommunityAddressGroups(data string) (map[string]any, error) {
	if strings.TrimSpace(data) == "" {
		return map[string]any{}, nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return nil, fmt.Errorf("filter-community: invalid policy config JSON: %w", err)
	}
	if root == nil {
		return nil, errors.New("filter-community: policy config JSON: null is not an object")
	}
	sec := configvalue.Section(policy.RootName, root)
	if sec == nil {
		return map[string]any{}, nil
	}
	raw, present := sec["address-group"]
	// refuse-by-default: guards parseCommunitySections -- a policy section with no address-group container defines zero address groups
	if !present {
		return map[string]any{}, nil
	}
	groups, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("filter-community: policy address-group is not an object")
	}
	return groups, nil
}

func lookupFromAddressGroups(addressGroups map[string]any) policygroup.Lookup {
	if addressGroups == nil {
		return policygroup.Lookup{}
	}
	return policygroup.FromSection(map[string]any{"address-group": addressGroups})
}

// publishCommunityConfig makes cfg what every later filter call reads. It
// cannot fail.
func publishCommunityConfig(cfg communityConfig) {
	next := make(map[string]*communityState, 1+len(cfg.instances))
	next[""] = &communityState{
		definitions: cfg.definitions,
		peerConfigs: cfg.peerConfigs,
		agreements:  cfg.agreements,
	}
	for inst, instCfg := range cfg.instances {
		if instCfg == nil {
			continue
		}
		next[inst] = &communityState{
			definitions: instCfg.definitions,
			peerConfigs: instCfg.peerConfigs,
			agreements:  instCfg.agreements,
		}
	}
	mu.Lock()
	definitions = cfg.definitions
	peerConfigs = cfg.peerConfigs
	agreements = cfg.agreements
	instances = next
	mu.Unlock()
}

// stateForInstanceLocked returns the communityState for instance ("" for
// default, VRF name for named instances). Caller MUST hold mu.
func stateForInstanceLocked(instance string) *communityState {
	inst := normalizeCommunityInstance(instance)
	if inst == "" {
		return &communityState{
			definitions: definitions,
			peerConfigs: peerConfigs,
			agreements:  agreements,
		}
	}
	return instances[inst]
}

func changedInstanceCommunityExports(before, after *communityInstanceConfig) (agreementsChanged, egressChanged bool) {
	var b, a communityInstanceConfig
	if before != nil {
		b = *before
	}
	if after != nil {
		a = *after
	}
	bgpBlackholeChanged := !reflect.DeepEqual(b.bgpBlackhole, a.bgpBlackhole)
	agrChanged, _, _ := changedBlackholeAgreements(b.agreements, a.agreements)
	agreementsChanged = bgpBlackholeChanged || agrChanged
	defsChanged := !reflect.DeepEqual(b.definitions, a.definitions)
	bgpEgressChanged := !reflect.DeepEqual(b.bgpEgress, a.bgpEgress)
	sidePeers, sideGroups := changedEgressSideScopes(
		egressSides(b.peerConfigs), egressSides(a.peerConfigs),
		b.peerAddrs, a.peerAddrs,
	)
	egressChanged = agreementsChanged || defsChanged || bgpEgressChanged || len(sidePeers) > 0 || len(sideGroups) > 0
	return agreementsChanged, egressChanged
}

// changedCommunityExports answers the export members whose decisions differ
// between two configs, together with the affected peer or dynamic-group scopes
// when the edit is scoped rather than global.
func changedCommunityExports(before, after communityConfig) filterapi.DefinitionChange {
	var filters []string
	var peers []string
	var groups []string
	unscoped := false

	bgpBlackholeChanged := !reflect.DeepEqual(before.bgpBlackhole, after.bgpBlackhole)
	agrChanged, agrPeers, agrGroups := changedBlackholeAgreements(before.agreements, after.agreements)
	agreementsChanged := bgpBlackholeChanged || agrChanged

	defsChanged := !reflect.DeepEqual(before.definitions, after.definitions)
	bgpEgressChanged := !reflect.DeepEqual(before.bgpEgress, after.bgpEgress)
	sidePeers, sideGroups := changedEgressSideScopes(
		egressSides(before.peerConfigs), egressSides(after.peerConfigs),
		before.peerAddrs, after.peerAddrs,
	)
	egressChanged := agreementsChanged || defsChanged || bgpEgressChanged ||
		len(sidePeers) > 0 || len(sideGroups) > 0

	// Check named network instances as well.
	namedKeys := make(map[string]struct{}, len(before.instances)+len(after.instances))
	for k := range before.instances {
		namedKeys[k] = struct{}{}
	}
	for k := range after.instances {
		namedKeys[k] = struct{}{}
	}
	for inst := range namedKeys {
		instAgr, instEgress := changedInstanceCommunityExports(before.instances[inst], after.instances[inst])
		if instAgr {
			agreementsChanged = true
			unscoped = true
		}
		if instEgress {
			egressChanged = true
			unscoped = true
		}
	}

	if agreementsChanged {
		filters = append(filters, blackholeFilterName)
		if bgpBlackholeChanged {
			unscoped = true
		} else {
			peers = append(peers, agrPeers...)
			groups = append(groups, agrGroups...)
		}
	}
	if egressChanged {
		filters = append(filters, egressFilterName)
		if defsChanged || bgpEgressChanged {
			unscoped = true
		} else {
			peers = append(peers, sidePeers...)
			groups = append(groups, sideGroups...)
		}
	}

	if len(filters) == 0 {
		return filterapi.DefinitionChange{}
	}
	if unscoped {
		return filterapi.DefinitionChange{Filters: filters}
	}
	return filterapi.DefinitionChange{Filters: filters, Peers: peers, Groups: groups}
}

// changedEgressSideScopes reports the peers and dynamic groups whose projected
// egressSide changed between before and after.
func changedEgressSideScopes(before, after map[string]egressSide,
	beforeAddrs, afterAddrs map[string]string,
) (peers, groups []string) {
	addScope := func(key string) {
		if group, isGroup := strings.CutPrefix(key, configjson.GroupKeyPrefix); isGroup {
			groups = append(groups, group)
			return
		}
		peers = append(peers, peerScopeID(key, afterAddrs, beforeAddrs))
	}
	for key, was := range before {
		now, kept := after[key]
		if !kept {
			addScope(key)
			continue
		}
		if !reflect.DeepEqual(was, now) {
			addScope(key)
		}
	}
	for key := range after {
		if _, had := before[key]; !had {
			addScope(key)
		}
	}
	return peers, groups
}

// peerScopeID returns the peer's canonical remote IP when known, falling back
// to its config name.
func peerScopeID(key string, afterAddrs, beforeAddrs map[string]string) string {
	if addr := afterAddrs[key]; addr != "" {
		return addr
	}
	if addr := beforeAddrs[key]; addr != "" {
		return addr
	}
	return key
}

// changedBlackholeAgreements reports whether any peer or dynamic-group
// blackhole agreement changed, and which peer addresses or group names
// differed.
func changedBlackholeAgreements(before, after *blackholeAgreements) (changed bool, peers, groups []string) {
	var beforeAddr, afterAddr map[netip.Addr]blackholecfg.Rule
	var beforeTmpl, afterTmpl map[configjson.PeerConfigKey]blackholecfg.Rule
	if before != nil {
		beforeAddr = before.byAddress
		beforeTmpl = before.byTemplate
	}
	if after != nil {
		afterAddr = after.byAddress
		afterTmpl = after.byTemplate
	}
	for addr, was := range beforeAddr {
		now, kept := afterAddr[addr]
		if !kept {
			peers = append(peers, addr.String())
			changed = true
			continue
		}
		if !reflect.DeepEqual(was, now) {
			peers = append(peers, addr.String())
			changed = true
		}
	}
	for addr := range afterAddr {
		if _, had := beforeAddr[addr]; !had {
			peers = append(peers, addr.String())
			changed = true
		}
	}
	addTemplate := func(key configjson.PeerConfigKey) {
		if key.Template {
			groups = append(groups, key.ID)
			return
		}
		peers = append(peers, key.ID)
	}
	for key, was := range beforeTmpl {
		now, kept := afterTmpl[key]
		if !kept {
			addTemplate(key)
			changed = true
			continue
		}
		if !reflect.DeepEqual(was, now) {
			addTemplate(key)
			changed = true
		}
	}
	for key := range afterTmpl {
		if _, had := beforeTmpl[key]; !had {
			addTemplate(key)
			changed = true
		}
	}
	return changed, peers, groups
}

// resolveBGPBlackhole resolves the bgp-level blackhole block so global edits
// are distinguished from peer- or group-scoped edits.
func resolveBGPBlackhole(raw *blackholecfg.Raw, groups policygroup.Lookup) (bgpBlackholeConfig, error) {
	rule, present, err := raw.ResolveGlobal(groups)
	if err != nil {
		return bgpBlackholeConfig{}, err
	}
	// refuse-by-default: guards parseCommunityConfig -- an absent bgp-level blackhole container has no global communities or prefixes
	if !present {
		return bgpBlackholeConfig{}, nil
	}
	return bgpBlackholeConfig{communities: rule.Communities, authorized: rule.Authorized}, nil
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
func parseBlackholeAgreements(bgpCfg map[string]any, groups policygroup.Lookup) (*blackholeAgreements, error) {
	rules, err := blackholecfg.Parse(bgpCfg, groups)
	if err != nil {
		return nil, fmt.Errorf("blackhole: %w", err)
	}
	return newBlackholeAgreements(rules)
}

func resolveBlackholeAgreements(raw *blackholecfg.Raw, groups policygroup.Lookup) (*blackholeAgreements, error) {
	rules, err := raw.Resolve(groups)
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

	var issues *issuequeue.Queue
	var issuesOnce sync.Once
	defer func() {
		if issues != nil {
			communityIssues.CompareAndSwap(issues, nil)
			issues.Stop()
		}
	}()

	cfgTx := newCommunityConfigTx(p)
	cfgTx.Register(p)
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		issuesOnce.Do(func() {
			issues = issuequeue.Start(p)
			communityIssues.Store(issues)
		})
		return cfgTx.Configure(sections)
	})
	p.OnFilter(evaluateCommunityFilter)

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig: []string{configRootBGP, instanceRootBGP, policy.RootName},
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
// lists across bgp-level, group-level and peer-level (same inheritance as
// ResolveBGPTree). It changes no state: a refused verify runs it too.
func parseCommunityConfig(bgpCfg map[string]any, groups policygroup.Lookup) (communityConfig, error) {
	defs, err := parseCommunityDefinitions(bgpCfg)
	if err != nil {
		return communityConfig{}, fmt.Errorf("community definitions: %w", err)
	}

	// BGP-level filter config (applies to all peers as base).
	bgpFilter := parseFilterConfig(bgpCfg)

	// Parse per-peer filter configs, accumulating bgp + group + peer levels.
	configs := make(map[string]filterConfig)
	peerAddrs := make(map[string]string)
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
		if !origin.Template {
			if ipStr := configjson.PeerRemoteIP(peerMap, groupMap); ipStr != "" {
				if addr, parseErr := netip.ParseAddr(ipStr); parseErr == nil {
					peerAddrs[subject] = addr.Unmap().String()
				}
			}
		}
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

	rawBlackhole, err := blackholecfg.Extract(bgpCfg)
	if err != nil {
		return communityConfig{}, err
	}
	agreed, err := resolveBlackholeAgreements(rawBlackhole, groups)
	if err != nil {
		return communityConfig{}, err
	}
	bgpBlackhole, err := resolveBGPBlackhole(rawBlackhole, groups)
	if err != nil {
		return communityConfig{}, err
	}
	return communityConfig{
		definitions:  defs,
		peerConfigs:  configs,
		peerAddrs:    peerAddrs,
		agreements:   agreed,
		bgpEgress:    egressSide{tag: bgpFilter.egressTag, strip: bgpFilter.egressStrip},
		bgpBlackhole: bgpBlackhole,
		rawBlackhole: rawBlackhole,
	}, nil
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
	return lookupPeerConfigInState(stateForInstanceLocked(""), name, group)
}

func lookupPeerConfigInState(state *communityState, name, group string) (filterConfig, bool) {
	if state == nil {
		return filterConfig{}, false
	}
	if name != "" {
		if fc, ok := state.peerConfigs[name]; ok {
			return fc, true
		}
	}
	if group != "" {
		if fc, ok := state.peerConfigs[configjson.CapabilityGroupKey(group)]; ok {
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
	inst := normalizeCommunityInstance(src.NetworkInstance)
	mu.RLock()
	state := stateForInstanceLocked(inst)
	var defs communityDefs
	if state != nil {
		defs = state.definitions
	}
	fc, hasCfg := lookupPeerConfigInState(state, src.Name, src.GroupName)
	mu.RUnlock()

	if !hasCfg {
		return nil
	}

	modified := applyIngressFilterInInstance(inst, payload, defs, fc, src.LocalAS, src.PeerAS, src.RouteServerAS)
	if modified != nil {
		logger().Info("community ingress applied",
			"network-instance", inst,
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
// nil when unchanged.
func relationIngressFilter(src filterapi.PeerFilterInfo, payload []byte, meta map[string]any) []byte {
	inst := normalizeCommunityInstance(src.NetworkInstance)
	mu.RLock()
	state := stateForInstanceLocked(inst)
	fc, hasCfg := lookupPeerConfigInState(state, src.Name, src.GroupName)
	mu.RUnlock()

	if !hasCfg || !fc.relationTagEnabled() {
		return nil
	}

	if src.IsIBGP {
		return nil
	}

	peerRole := relationPeerRoleFromMeta(meta)
	modified := applyRelationTagInInstance(inst, payload, fc, src.LocalAS, peerRole)
	if modified != nil {
		logger().Info("community relation tag applied",
			"network-instance", inst,
			"peer", src.Name,
			"peer-role", peerRole,
			"function", fc.relationFunctionNumber(),
			"parameter", relationParameterFor(peerRole),
		)
	}
	return modified
}

// egressFilter is the decision the egress member answers
// (evaluateCommunityFilter).
func egressFilter(_, dest filterapi.PeerFilterInfo, payload []byte, _ map[string]any, mods *filterapi.ModAccumulator) bool {
	return egressFilterWithCommunities(dest, communityData(payload, attribute.AttrCommunity), mods)
}

// egressFilterWithCommunities applies dest's egress community rules into mods
// and evaluates RFC 7999 Section 3.1 against the resulting COMMUNITIES that Ze
// will transmit.
func egressFilterWithCommunities(dest filterapi.PeerFilterInfo, communities []byte, mods *filterapi.ModAccumulator) bool {
	inst := normalizeCommunityInstance(dest.NetworkInstance)
	mu.RLock()
	state := stateForInstanceLocked(inst)
	var defs communityDefs
	var agreed *blackholeAgreements
	if state != nil {
		defs = state.definitions
		agreed = state.agreements
	}
	fc, hasCfg := lookupPeerConfigInState(state, dest.Name, dest.GroupName)
	mu.RUnlock()

	if hasCfg {
		applyEgressFilter(defs, fc, mods)
	}

	// RFC 7999 Section 3.1: "In a bilateral peering relationship, use of the
	// BLACKHOLE community MUST be agreed upon by the two networks before
	// advertising it."
	if blackholeEgressRefused(agreed, dest, communities, mods) {
		logger().Debug("blackhole route withheld: destination did not agree to the BLACKHOLE community",
			"code", codeDoctorBGPBlackholeWithheld,
			"network-instance", inst,
			"dest", dest.Address, "dest-name", dest.Name)
		return false
	}

	return true
}
