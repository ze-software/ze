// Design: docs/architecture/config/transaction-protocol.md -- a plugin's verify, apply and rollback of one parsed config
// RFC: standards/rfc/short/rfc7999.md -- the honoring rules a reload reselects under
// Related: rib_multipath_config.go -- maximum-paths and relax-as-path
// Related: rib_blackhole_config.go -- the RFC 7999 honoring rules
// Related: rib_srv6_resolvability_config.go -- RFC 9252 SRv6 Service SID resolvability bypass rules
// Related: rib_asn_notation.go -- the AS notation, recorded only by an external rib
// Related: rib_aigp.go -- reselectAIGPRoutes, the walk a selection-rule change runs

package rib

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"reflect"
	"slices"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/blackholecfg"
	"github.com/ze-software/ze/internal/component/bgp/configjson"
	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/policygroup"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// ribConfig holds the BGP settings and the system distance table the RIB reads.
type ribConfig struct {
	maximumPaths      uint32
	relaxASPath       bool
	acceptOwn         bool
	blackhole         map[configjson.PeerConfigKey]blackholeConfig
	rawBlackhole      *blackholecfg.Raw
	srv6Resolvability srv6ResolvabilityConfig
	notation          asn.Notation
	redirect          flowSpecRedirectConfig
	distances         map[string]uint8
	configured        bool // the instance has a bgp block: a removed one arrives as an empty section
	expectedPeers     []netip.Addr
	metricPeers       []string // refused_route_metric.go
	aggregates        aggregateConfig
	inspectionPolicy  *policy.Registry
}

// instanceRIBConfig holds the parsed RIB settings and routing table ID for one
// named network instance (`network/instance/<name>/bgp`).
type instanceRIBConfig struct {
	instance string
	tableID  uint32
	cfg      ribConfig
}

// ribPluginConfig holds the complete parsed configuration of the single-process
// multi-VRF bgp-rib plugin across the default instance and every configured
// named network instance.
type ribPluginConfig struct {
	distances        map[string]uint8
	inspectionPolicy *policy.Registry
	policyCfg        map[string]any
	rawNetwork       map[string]any
	defaultCfg       ribConfig
	instances        map[string]instanceRIBConfig
	imports          []configredist.InstanceImportRule
	l3vpn            map[string]l3vpnVRFConfig
	isRouteReflector bool
}

// unconfiguredRIB is what the rib runs before any config: one best path, no
// relaxed AS_PATH, no blackhole honoring, asplain.
func unconfiguredRIB() ribConfig {
	return ribConfig{maximumPaths: defaultMultipathPaths, notation: asn.NotationPlain, redirect: flowSpecRedirectConfig{base: true}, distances: originDefaultDistances()}
}

// unconfiguredPluginRIB is what the single-process bgp-rib plugin runs before
// any config: unconfigured default RIB and no named network instances.
func unconfiguredPluginRIB() ribPluginConfig {
	return ribPluginConfig{
		distances:  originDefaultDistances(),
		defaultCfg: unconfiguredRIB(),
	}
}

// newConfigTx returns the rib's config transaction: Stage 2 installs at once,
// a reload installs at apply and restores at rollback, and an edit that
// leaves every leaf the rib reads as it was installs nothing.
//
// recordsNotation MUST be true only when the rib runs in a process of its
// own. In the daemon the reactor records the notation when a reload commits
// (SetConfigTree), and a second writer could leave a rolled-back candidate's
// notation in force.
func (r *RIBManager) newConfigTx(recordsNotation bool) *sdk.ConfigTx[ribConfig] {
	initial := unconfiguredRIB()
	var running atomic.Pointer[ribConfig]
	parse := func(sections []sdk.ConfigSection) (ribConfig, bool, error) {
		if current := running.Load(); current != nil {
			return parseRIBConfigSections(*current, sections)
		}
		return parseRIBConfig(sections)
	}
	install := func(cfg ribConfig) error {
		if err := r.installConfig(cfg, recordsNotation); err != nil {
			return err
		}
		// Publish one immutable base for the next changed-root delivery.
		running.Store(&cfg)
		return nil
	}
	return sdk.NewConfigTx(initial, parse, install)
}

// parseRIBConfig reads the first delivery over the default BGP and RIB settings.
// It changes no state, so a refused verify and a CLI validate leave the
// running rib as it was.
//
// A section the rib cannot parse is refused rather than leaving the previous
// rules in place: the blackhole rules decide whether a peer can make Ze
// discard traffic, and a rejected edit that silently keeps running with the
// old answer is the worst of the three outcomes.
func parseRIBConfig(sections []sdk.ConfigSection) (ribConfig, bool, error) {
	return parseRIBConfigSections(unconfiguredRIB(), sections)
}

// verifyRIBConfig runs the side-effect-free RIB parser for offline config
// validation (`ze config validate`) and commit verification so offline and
// daemon reload verdicts agree on every RIB-owned BGP setting across both the
// default instance and every named network instance.
func verifyRIBConfig(sections []sdk.ConfigSection) error {
	_, _, err := parseRIBPluginConfig(sections)
	return err
}

// parseRIBPluginConfig parses the initial multi-VRF config delivery for the
// single-process bgp-rib plugin.
func parseRIBPluginConfig(sections []sdk.ConfigSection) (ribPluginConfig, bool, error) {
	return parseRIBPluginConfigSections(unconfiguredPluginRIB(), sections)
}

// parseRIBPluginConfigSections applies each delivered root (`rib`, `policy`,
// `bgp`, `network/instance/*/bgp`) to base without mutating base.
// Omitted roots keep their installed settings; an empty delivered root resets
// or removes its settings.
func parseRIBPluginConfigSections(base ribPluginConfig, sections []sdk.ConfigSection) (ribPluginConfig, bool, error) {
	next := base
	if base.instances != nil {
		next.instances = make(map[string]instanceRIBConfig, len(base.instances))
		maps.Copy(next.instances, base.instances)
	}

	distances, readDistances, distanceError := parseOriginPreferences(sections)
	if distanceError != nil {
		return ribPluginConfig{}, false, distanceError
	}
	if readDistances {
		next.distances = distances
		next.defaultCfg.distances = distances
	}

	readPolicy := false
	for _, section := range sections {
		if section.Root != policy.RootName {
			continue
		}
		definitions, err := policy.RegistryFromSection(section)
		if err != nil {
			return ribPluginConfig{}, false, err
		}
		policyCfg, _, err := parseConfigSubtree(section.Data, policy.RootName, "policy")
		if err != nil {
			return ribPluginConfig{}, false, err
		}
		next.inspectionPolicy = definitions
		next.defaultCfg.inspectionPolicy = definitions
		next.policyCfg = policyCfg
		readPolicy = true
	}
	groups := policyLookupFromRegistry(next.inspectionPolicy)

	readNetwork := false
	for _, section := range sections {
		if section.Root != ni.ConfigRoot {
			continue
		}
		networkMap, hasNetwork, err := parseConfigSubtree(section.Data, ni.ConfigRoot, "network")
		if err != nil {
			return ribPluginConfig{}, false, err
		}
		if hasNetwork {
			next.rawNetwork = networkMap
		} else {
			next.rawNetwork = nil
		}
		readNetwork = true
	}

	readDefaultBGP := false
	hasInstanceBGP := false
	for _, section := range sections {
		switch section.Root {
		case configRootBGP:
			readDefaultBGP = true
			bgpCfg, ok := configjson.ParseBGPSubtree(section.Data)
			if !ok {
				return ribPluginConfig{}, false, errRibInvalidBgpConfigJson
			}
			parsed, err := parseBGPConfigFields(next.defaultCfg, bgpCfg, groups)
			if err != nil {
				return ribPluginConfig{}, false, err
			}
			next.defaultCfg = parsed
			next.defaultCfg.expectedPeers = configuredPeers(bgpCfg, peersHeldByPlugins(section))
			next.isRouteReflector = parseDefaultRouteReflector(bgpCfg)
		case instanceRootBGP:
			hasInstanceBGP = true
		}
	}

	if readPolicy && !readDefaultBGP && next.defaultCfg.rawBlackhole != nil {
		var err error
		next.defaultCfg.blackhole, err = resolveBlackholeConfig(next.defaultCfg.rawBlackhole, groups)
		if err != nil {
			return ribPluginConfig{}, false, err
		}
	}

	if hasInstanceBGP {
		instances, err := parseInstanceRIBSections(sections, next.distances, next.inspectionPolicy, groups)
		if err != nil {
			return ribPluginConfig{}, false, err
		}
		next.instances = instances
	} else if len(next.instances) > 0 && (readDistances || readPolicy) {
		for name := range next.instances {
			inst := next.instances[name]
			if readDistances {
				inst.cfg.distances = next.distances
			}
			if readPolicy {
				inst.cfg.inspectionPolicy = next.inspectionPolicy
				if inst.cfg.rawBlackhole != nil {
					var err error
					inst.cfg.blackhole, err = resolveBlackholeConfig(inst.cfg.rawBlackhole, groups)
					if err != nil {
						return ribPluginConfig{}, false, err
					}
				}
			}
			next.instances[name] = inst
		}
	}

	if readNetwork || readPolicy || hasInstanceBGP {
		if next.rawNetwork == nil {
			next.imports = nil
		} else {
			imports, err := parsePluginInstanceImports(next.rawNetwork, next.instances, next.policyCfg)
			if err != nil {
				return ribPluginConfig{}, false, err
			}
			next.imports = imports
		}
	}
	if readNetwork || hasInstanceBGP {
		if next.rawNetwork == nil {
			next.l3vpn = nil
		} else {
			l3vpnCfg, hasL3VPN, err := parseL3VPNPluginConfig(next.rawNetwork, next.instances)
			if err != nil {
				return ribPluginConfig{}, false, err
			}
			if hasL3VPN {
				next.l3vpn = l3vpnCfg
			} else {
				next.l3vpn = nil
			}
		}
	}

	if readDefaultBGP {
		return next, true, nil
	}
	if hasInstanceBGP {
		return next, true, nil
	}
	if readDistances {
		return next, true, nil
	}
	if readPolicy {
		return next, true, nil
	}
	if readNetwork {
		return next, true, nil
	}
	return ribPluginConfig{}, false, nil
}

// peersHeldByPlugins answers the peers of the default instance that BGP leaves
// out of its start because a plugin cannot run them. The BGP configuration asks
// the same registry (peersHeldInTree), so both leave out the same peers.
func peersHeldByPlugins(section sdk.ConfigSection) map[string]configjson.PeerHold {
	held, err := configjson.PeerHolds([]sdk.ConfigSection{section})
	if err != nil {
		// The plugin refuses the same section itself. Route selection can wait
		// for the peers it keeps down until the bound.
		logger().Warn("a plugin could not read which peers it keeps down",
			"code", diagnostic.CodeConfigPluginVerify, "error", err, "fix", "ze config validate")
	}
	return held
}

func parseConfigSubtree(data, root, label string) (map[string]any, bool, error) {
	if data == "" {
		return nil, false, nil
	}
	if data == "{}" {
		return nil, false, nil
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(data), &raw); err != nil {
		return nil, false, fmt.Errorf("bgp-rib: invalid %s config JSON: %w", label, err)
	}
	m, _ := raw[root].(map[string]any)
	return m, true, nil
}

func parsePluginInstanceImports(networkMap map[string]any, instances map[string]instanceRIBConfig, policyCfg map[string]any) ([]configredist.InstanceImportRule, error) {
	instanceTables := make(map[string]uint32, len(instances)+1)
	instanceTables[ni.DefaultName] = ni.DefaultTableID
	for inst := range instances {
		tableID := instances[inst].tableID
		if inst != "" && tableID != 0 {
			instanceTables[inst] = tableID
		}
	}
	for _, entry := range configvalue.ListEntries(networkMap[ni.InstanceListKey]) {
		tableVal, ok := configvalue.Int(entry.Fields[ni.TableLeaf])
		if !ok {
			continue
		}
		if tableVal <= 0 {
			continue
		}
		tableID := uint32(tableVal)
		if ni.ValidateTableID(entry.Key, tableID) != nil {
			continue
		}
		instanceTables[entry.Key] = tableID
	}

	var all []configredist.InstanceImportRule
	if importMap, ok := networkMap["import"].(map[string]any); ok {
		rules, err := configredist.ExtractInstanceImportRules(ni.DefaultName, ni.DefaultTableID, importMap, instanceTables)
		if err != nil {
			return nil, err
		}
		all = append(all, rules...)
	}
	for _, entry := range configvalue.ListEntries(networkMap[ni.InstanceListKey]) {
		importMap, ok := entry.Fields["import"].(map[string]any)
		if !ok {
			continue
		}
		if importMap == nil {
			continue
		}
		targetInst := entry.Key
		targetTable := instanceTables[targetInst]
		if err := ni.ValidateTableID(targetInst, targetTable); err != nil {
			return nil, err
		}
		rules, err := configredist.ExtractInstanceImportRules(targetInst, targetTable, importMap, instanceTables)
		if err != nil {
			return nil, err
		}
		all = append(all, rules...)
	}

	for i := range all {
		r := &all[i]
		pathPrefix := "network import from " + configtext.QuoteCommandWord(r.SourceInstance)
		if r.TargetInstance != ni.DefaultName {
			pathPrefix = "network instance " + configtext.QuoteCommandWord(r.TargetInstance) + " import from " + configtext.QuoteCommandWord(r.SourceInstance)
		}
		if err := compileInstanceImportFamilyChain(pathPrefix+" ipv4", &r.IPv4, policyCfg); err != nil {
			return nil, err
		}
		if err := compileInstanceImportFamilyChain(pathPrefix+" ipv6", &r.IPv6, policyCfg); err != nil {
			return nil, err
		}
	}

	slices.SortFunc(all, func(a, b configredist.InstanceImportRule) int {
		if a.TargetInstance != b.TargetInstance {
			if a.TargetInstance < b.TargetInstance {
				return -1
			}
			return 1
		}
		if a.SourceInstance < b.SourceInstance {
			return -1
		}
		if a.SourceInstance > b.SourceInstance {
			return 1
		}
		return 0
	})
	return all, nil
}

func compileInstanceImportFamilyChain(path string, fam *configredist.InstanceImportFamily, policyCfg map[string]any) error {
	if !fam.Enabled {
		return nil
	}
	// refuse-by-default: guards configredist.InstanceImportFamily.Chain -- empty family has no Final and admits every route of that family.
	if fam.Final == "" {
		return nil
	}
	var final policy.Final
	switch fam.Final {
	case "accept":
		final = policy.FinalAccept
	case "deny":
		final = policy.FinalReject
	default:
		return fmt.Errorf("%s: invalid final %q; write final accept or final deny", path, fam.Final)
	}
	chain, err := policy.CompileRouteChain(instanceImportAttachment, fam.Filters, final, policyCfg)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	fam.Chain = chain
	return nil
}

// parseInstanceRIBSections parses every `network/instance/*/bgp` section in
// sections. An empty section ("", "{}" or empty instance list) represents a
// removed instance BGP block and is omitted from the returned map.
func parseInstanceRIBSections(sections []sdk.ConfigSection, distances map[string]uint8, inspectionPolicy *policy.Registry, groups policygroup.Lookup) (map[string]instanceRIBConfig, error) {
	instances := make(map[string]instanceRIBConfig)
	for _, section := range sections {
		if section.Root != instanceRootBGP {
			continue
		}
		instCfg, present, err := parseInstanceRIBSection(section, distances, inspectionPolicy, groups)
		if err != nil {
			return nil, err
		}
		if !present {
			continue
		}
		if _, dup := instances[instCfg.instance]; dup {
			return nil, fmt.Errorf("bgp-rib: duplicate configuration section for network instance %q", instCfg.instance)
		}
		instances[instCfg.instance] = instCfg
	}
	return instances, nil
}

// parseInstanceRIBSection parses one `network/instance/*/bgp` ConfigSection.
// Empty sections ("", "{}") or sections with no bgp container answer
// present=false so the instance's RIBManager is torn down on apply.
func parseInstanceRIBSection(section sdk.ConfigSection, distances map[string]uint8, inspectionPolicy *policy.Registry, groups policygroup.Lookup) (instanceRIBConfig, bool, error) {
	if section.NetworkInstance == "" {
		return instanceRIBConfig{}, false, errors.New("bgp-rib: network instance bgp section is missing network-instance name")
	}
	if section.NetworkInstance == ni.DefaultName {
		return instanceRIBConfig{}, false, fmt.Errorf("bgp-rib: network instance %s belongs at top-level bgp", section.NetworkInstance)
	}
	if section.Data == "" {
		return instanceRIBConfig{}, false, nil
	}
	if section.Data == "{}" {
		return instanceRIBConfig{}, false, nil
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(section.Data), &raw); err != nil {
		return instanceRIBConfig{}, false, fmt.Errorf("bgp-rib: invalid config JSON for network instance %q: %w", section.NetworkInstance, err)
	}
	if len(raw) == 0 {
		return instanceRIBConfig{}, false, nil
	}
	networkMap := configvalue.Section(ni.ConfigRoot, raw)
	if networkMap == nil {
		return instanceRIBConfig{}, false, fmt.Errorf("bgp-rib: network instance %s bgp section is missing %s container", section.NetworkInstance, ni.ConfigRoot)
	}
	entries := configvalue.ListEntries(networkMap[ni.InstanceListKey])
	if len(entries) == 0 {
		return instanceRIBConfig{}, false, nil
	}
	if len(entries) > 1 {
		return instanceRIBConfig{}, false, fmt.Errorf("bgp-rib: network instance %s bgp section holds %d instances, want 1", section.NetworkInstance, len(entries))
	}
	entry := entries[0]
	if entry.Key != section.NetworkInstance {
		return instanceRIBConfig{}, false, fmt.Errorf("bgp-rib: section of network instance %q holds the bgp config of %q", section.NetworkInstance, entry.Key)
	}
	rawBGP, present := entry.Fields[configRootBGP]
	if !present {
		return instanceRIBConfig{}, false, nil
	}
	bgpCfg, ok := rawBGP.(map[string]any)
	if !ok {
		return instanceRIBConfig{}, false, fmt.Errorf("bgp-rib: network instance %s bgp value holds %T, not an object", section.NetworkInstance, rawBGP)
	}
	if err := ni.ValidateTableID(section.NetworkInstance, section.Table); err != nil {
		return instanceRIBConfig{}, false, err
	}
	base := unconfiguredRIB()
	base.distances = distances
	base.inspectionPolicy = inspectionPolicy
	parsed, err := parseBGPConfigFields(base, bgpCfg, groups)
	if err != nil {
		return instanceRIBConfig{}, false, err
	}
	return instanceRIBConfig{
		instance: section.NetworkInstance,
		tableID:  section.Table,
		cfg:      parsed,
	}, true, nil
}

// parseBGPConfigFields populates all RIB-owned settings from one parsed BGP
// config subtree (either top-level `bgp` or `network/instance/<name>/bgp`).
func parseBGPConfigFields(cfg ribConfig, bgpCfg map[string]any, groups policygroup.Lookup) (ribConfig, error) {
	var err error
	cfg.configured = len(bgpCfg) > 0
	cfg.maximumPaths, cfg.relaxASPath, err = extractMultipathConfig(bgpCfg)
	if err != nil {
		return ribConfig{}, err
	}
	// RFC 7611 Section 2.3: ACCEPT_OWN config defaults to disabled (false).
	cfg.acceptOwn, err = extractAcceptOwnConfig(bgpCfg)
	if err != nil {
		return ribConfig{}, err
	}
	cfg.rawBlackhole, cfg.blackhole, err = parseBlackholeConfig(bgpCfg, groups)
	if err != nil {
		return ribConfig{}, err
	}
	// RFC 9252 Sections 5 and 6: SRv6 Service SID resolvability policy.
	cfg.srv6Resolvability, err = parseSRv6ResolvabilityConfig(bgpCfg)
	if err != nil {
		return ribConfig{}, err
	}
	cfg.notation, err = parseASNotation(bgpCfg)
	if err != nil {
		return ribConfig{}, err
	}
	cfg.redirect, err = parseFlowSpecRedirectConfig(bgpCfg)
	if err != nil {
		return ribConfig{}, err
	}
	cfg.expectedPeers = configuredPeers(bgpCfg, nil)
	cfg.metricPeers = metricPeerNames(bgpCfg)
	// RFC 4271 Section 9.2.2.2, Section 5.1.7; RFC 9774 Section 5.2
	cfg.aggregates, err = parseAggregateConfig(bgpCfg)
	if err != nil {
		return ribConfig{}, err
	}
	return cfg, nil
}

// parseRIBConfigSections applies each delivered root to the installed base.
// Omitted roots keep their settings. An empty delivered root resets its settings.
func parseRIBConfigSections(cfg ribConfig, sections []sdk.ConfigSection) (ribConfig, bool, error) {
	distances, readDistances, distanceError := parseOriginPreferences(sections)
	if distanceError != nil {
		return ribConfig{}, false, distanceError
	}
	if readDistances {
		cfg.distances = distances
	}
	readPolicy := false
	for _, section := range sections {
		if section.Root != policy.RootName {
			continue
		}
		definitions, err := policy.RegistryFromSection(section)
		if err != nil {
			return ribConfig{}, false, err
		}
		cfg.inspectionPolicy = definitions
		readPolicy = true
	}
	groups := policyLookupFromRegistry(cfg.inspectionPolicy)
	for _, section := range sections {
		if section.Root != configRootBGP {
			continue
		}
		bgpCfg, ok := configjson.ParseBGPSubtree(section.Data)
		if !ok {
			return ribConfig{}, false, errRibInvalidBgpConfigJson
		}
		parsed, err := parseBGPConfigFields(cfg, bgpCfg, groups)
		if err != nil {
			return ribConfig{}, false, err
		}
		return parsed, true, nil
	}
	if readPolicy && cfg.rawBlackhole != nil {
		var err error
		cfg.blackhole, err = resolveBlackholeConfig(cfg.rawBlackhole, groups)
		if err != nil {
			return ribConfig{}, false, err
		}
	}
	if readDistances {
		return cfg, true, nil
	}
	if readPolicy {
		return cfg, true, nil
	}
	return ribConfig{}, false, nil
}

// policyLookupFromRegistry exposes policy address-group definitions to
// blackholecfg without copying the policy registry. A nil registry signals an
// undelivered policy section so @group references fail closed.
func policyLookupFromRegistry(reg *policy.Registry) policygroup.Lookup {
	if reg == nil {
		return policygroup.Lookup{}
	}
	return policygroup.FromLookupData(reg.LookupData)
}

// installConfig makes cfg the rib's running config. When a selection rule
// changed it reselects every stored prefix, so a prefix that receives no
// further UPDATE still answers under the new rule: its multipath set, and its
// blackhole route type, which the reselect publishes even when the winner
// stays (checkBestPathChange compares the route type).
func (r *RIBManager) installConfig(cfg ribConfig, recordsNotation bool) error {
	if err := r.installOriginPreferenceConfig(cfg.distances); err != nil {
		return err
	}
	rulesChanged := r.maximumPaths.Load() != cfg.maximumPaths ||
		r.relaxASPath.Load() != cfg.relaxASPath ||
		r.acceptOwn.Load() != cfg.acceptOwn ||
		!r.sameBlackholeRules(cfg.blackhole) ||
		!r.sameSRv6ResolvabilityRules(cfg.srv6Resolvability)

	r.maximumPaths.Store(cfg.maximumPaths)
	r.relaxASPath.Store(cfg.relaxASPath)
	r.acceptOwn.Store(cfg.acceptOwn)
	blackhole := cfg.blackhole
	r.blackholeCfg.Store(&blackhole)
	srv6Resolvability := cfg.srv6Resolvability
	r.srv6ResolvabilityCfg.Store(&srv6Resolvability)
	previousRedirect := r.flowSpecRedirectCfg.Load()
	redirect := cfg.redirect
	r.flowSpecRedirectCfg.Store(&redirect)
	previousAggregates := r.aggregateCfg.Load()
	var nextAggregates *aggregateConfig
	if len(cfg.aggregates.Rules) > 0 {
		aggCopy := cfg.aggregates
		nextAggregates = &aggCopy
	}
	r.aggregateCfg.Store(nextAggregates)
	if !cfg.configured {
		r.resetSelectionDeferral()
	}
	// A configuration arms no hold. The next start of BGP waits for these peers
	// (ribPlugin.deferSelection), and a hold that runs reads them once the reload
	// is accepted (ribPlugin.settleHolds).
	expected := cfg.expectedPeers
	r.expectedPeers.Store(&expected)
	if recordsNotation {
		asn.Record(cfg.notation)
	}
	logger().Debug("rib configured",
		"as-notation", cfg.notation.String(),
		"maximum-paths", cfg.maximumPaths,
		"relax-as-path", cfg.relaxASPath,
		"blackhole-honor-rules", len(cfg.blackhole),
		"reselect", rulesChanged,
	)
	if rulesChanged {
		r.reselectAIGPRoutes()
	}
	// A switched redirect-to-IP check changes retained FlowSpec verdicts
	// without any UPDATE, so they are recomputed here.
	if previousRedirect == nil || !reflect.DeepEqual(*previousRedirect, redirect) {
		r.reconcileFlowSpecs()
	}
	// RFC 4271 Section 9.2.2.2: recompute synthesized aggregates when rules change.
	if !reflect.DeepEqual(previousAggregates, nextAggregates) {
		r.recomputeAllAggregates()
	}
	r.inspectionPolicy.Store(cfg.inspectionPolicy)
	return nil
}

// sameBlackholeRules reports whether the installed rules equal the candidate
// ones. No installed rules and an empty candidate are the same: neither
// honors anything.
func (r *RIBManager) sameBlackholeRules(candidate map[configjson.PeerConfigKey]blackholeConfig) bool {
	installed := r.blackholeCfg.Load()
	if installed == nil {
		return len(candidate) == 0
	}
	return reflect.DeepEqual(*installed, candidate)
}

// sameSRv6ResolvabilityRules reports whether the installed SRv6 Service SID
// resolvability rules equal the candidate ones. No installed rules and an empty
// candidate are the same: both enforce strict resolvability everywhere.
func (r *RIBManager) sameSRv6ResolvabilityRules(candidate srv6ResolvabilityConfig) bool {
	installed := r.srv6ResolvabilityCfg.Load()
	if installed == nil {
		return candidate.isEmpty()
	}
	return installed.equal(candidate)
}
