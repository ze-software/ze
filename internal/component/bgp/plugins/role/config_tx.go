// Design: docs/architecture/config/transaction-protocol.md -- a plugin's verify, apply and rollback of one parsed config
// RFC: standards/rfc/short/rfc9234.md -- the per-peer role config the Section 5 filters read
// Related: config.go -- extractPeerRoleConfigs, the parse of the role leaves
// Related: role.go -- the filter state this installs, and the learned-role prune

package role

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/policy"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// errRoleInvalidBGPConfigJSON refuses a bgp section the role plugin cannot
// parse. Reading it as "no peer has a role" would drop every peer's export
// rules while the commit reports success.
var errRoleInvalidBGPConfigJSON = errors.New("bgp-role: the bgp config section it was handed is not valid JSON, " +
	"so no peer's role, strict mode or export set can be read and the commit is refused with the running role config kept; " +
	"fix: check the candidate with `ze config validate <file>`, and report the config if it validates")

// roleInstanceConfig holds one network instance's parsed role configuration.
type roleInstanceConfig struct {
	peers    map[string]*peerRoleConfig
	nameToIP map[string]string
	peerKeys map[string]struct{}
	upstream upstreamSet
}

// roleConfig is every leaf the role plugin reads beyond its capability: each
// peer's or group's role config (strict, export, and the role the OTC filters
// gate by), the peer name-to-address map, and the key of every configured peer
// and group, with or without a role block, for the default network instance
// plus any named network instances. It is one value, so the Section 5 filters
// and OnValidateOpen always read one snapshot of it.
//
// The role value itself also reaches the OPEN: the config-verify answer carries
// the candidate's role declaration (sdk.Plugin.DeclareCapabilitiesFrom), and the
// engine installs it and restarts a session whose OPEN it changes, so the role
// this transaction applies and the role in the next OPEN are the same.
type roleConfig struct {
	peers    map[string]*peerRoleConfig
	nameToIP map[string]string
	// peerKeys is every key a learned role can be stored under for a peer the
	// config names (configuredPeerKeys). pruneLearnedRoles diffs it against
	// the set of the last prune, so only a commit that removes a peer drops
	// its learned role.
	peerKeys map[string]struct{}
	// upstream is the RFC 7454 Section 9 upstream set (deriveUpstreamSet).
	upstream upstreamSet
	// instances holds per-VRF role configs keyed by canonical non-empty instance name.
	instances map[string]roleInstanceConfig
	// roleless names the peers and dynamic groups that declare no role
	// (rolelessPeers), for the one warning installRoleConfig logs. No filter
	// reads it.
	roleless []string
	// rolelessByInstance retains each instance's roleless list so a partial
	// reload that touches only one VRF rebuilds cfg.roleless accurately.
	rolelessByInstance map[string][]string
}

// roleConfigTx is the role plugin's config transaction. Beyond the
// filterapi.DefinitionTx apply/rollback/commit notification lifecycle, it
// prunes roles learned from OPENs for peers the config no longer names. That
// state is not part of any config snapshot, so a rollback could not restore
// it; the prune therefore runs only at Stage 2, where no transaction follows,
// and at config-committed.
type roleConfigTx struct {
	run *roleRun
	tx  *filterapi.DefinitionTx[roleConfig]
}

// newRoleConfigTx returns the transaction over the run's filter state.
// notifier tells the reactor which of the two export members an apply,
// rollback, or commit changed (bgp:filter-definition-changed,
// changedRoleExports).
func (r *roleRun) newRoleConfigTx(notifier filterapi.DefinitionNotifier) *roleConfigTx {
	var current atomic.Pointer[roleConfig]
	published := filterapi.NewDefinitionPublisher(notifier, rolePluginName, changedRoleExports, func(cfg roleConfig) {
		r.publishRoleConfig(cfg)
		installed := cfg
		current.Store(&installed)
	})
	parse := func(sections []sdk.ConfigSection) (roleConfig, bool, error) {
		if base := current.Load(); base != nil {
			return r.parseRoleConfigWithBase(*base, sections)
		}
		return r.parseRoleConfigWithBase(roleConfig{}, sections)
	}
	install := func(cfg roleConfig) error { return r.installRoleConfig(published, cfg) }
	return &roleConfigTx{run: r, tx: filterapi.NewDefinitionTx(roleConfig{}, parse, published, install)}
}

// installRoleConfig is the transaction's install: it reports which peers have
// no locally configured role, then publishes cfg and tells the reactor which
// export members changed (filterapi.DefinitionPublisher).
func (r *roleRun) installRoleConfig(published *filterapi.DefinitionPublisher[roleConfig], cfg roleConfig) error {
	warnPeersWithoutRole(r.log, cfg.roleless)
	return published.Publish(context.Background(), cfg)
}

// changedRoleExports answers the export members whose decisions differ between
// two configs, both in one notice when both changed. otc-egress
// (OTCEgressFilter) reads, per configured peer or group key, the role and the
// resolved export set, and the name-to-address map that keys learned roles;
// the export set is compared as membership, so a reordering changes nothing,
// and strict, which only the OPEN check reads, is not compared. upstream-asn
// (evaluateUpstream) reads the upstream set, which deriveUpstreamSet sorts and
// deduplicates.
func changedRoleExports(before, after roleConfig) []string {
	var changed []string
	otcChanged := !maps.Equal(before.nameToIP, after.nameToIP) ||
		!reflect.DeepEqual(otcEgressDecisions(before.peers), otcEgressDecisions(after.peers))
	upstreamChanged := !slices.Equal(before.upstream, after.upstream)

	if !otcChanged || !upstreamChanged {
		seen := make(map[string]struct{}, len(before.instances)+len(after.instances))
		for inst := range before.instances {
			seen[inst] = struct{}{}
		}
		for inst := range after.instances {
			seen[inst] = struct{}{}
		}
		for inst := range seen {
			b := before.instances[inst]
			a := after.instances[inst]
			if !otcChanged && (!maps.Equal(b.nameToIP, a.nameToIP) ||
				!reflect.DeepEqual(otcEgressDecisions(b.peers), otcEgressDecisions(a.peers))) {
				otcChanged = true
			}
			if !upstreamChanged && !slices.Equal(b.upstream, a.upstream) {
				upstreamChanged = true
			}
		}
	}

	if otcChanged {
		changed = append(changed, otcEgressFilterName)
	}
	if upstreamChanged {
		changed = append(changed, upstreamFilterName)
	}
	return changed
}

// otcEgressDecision is what OTCEgressFilter reads of one peer's role config.
type otcEgressDecision struct {
	role   string
	export []string
}

// otcEgressDecisions projects each configured key to its role and its sorted,
// deduplicated export set. The answer is never nil, so an unconfigured
// transaction and an empty config compare equal.
func otcEgressDecisions(peers map[string]*peerRoleConfig) map[string]otcEgressDecision {
	decisions := make(map[string]otcEgressDecision, len(peers))
	for key, peer := range peers {
		export := slices.Clone(peer.resolvedExport)
		slices.Sort(export)
		decisions[key] = otcEgressDecision{role: peer.role, export: slices.Compact(export)}
	}
	return decisions
}

// register binds the transaction to the plugin's Stage 2 configure and its
// reload verify, apply, rollback and committed callbacks. It MUST be called
// before Run.
func (t *roleConfigTx) register(p *sdk.Plugin) {
	p.OnConfigure(t.configure)
	p.OnConfigVerify(t.tx.Verify)
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error { return t.tx.Apply() })
	p.OnConfigRollback(func(_ string) error { return t.tx.Rollback() })
	p.OnConfigCommitted(t.committed)
}

// configure is the Stage 2 delivery: install, then prune at once, because no
// rollback can follow a boot delivery.
func (t *roleConfigTx) configure(sections []sdk.ConfigSection) error {
	if err := t.tx.Configure(sections); err != nil {
		return err
	}
	t.run.pruneLearnedRoles()
	return nil
}

// committed prunes the learned roles once the reload that may have removed
// their peers is permanent, and emits the commit-phase definition notice so
// affected destination peers reconcile their advertised routes.
func (t *roleConfigTx) committed(_ string) error {
	t.run.pruneLearnedRoles()
	return t.tx.Committed(context.Background())
}

// parseRoleConfig reads the role config from the bgp and network/instance/*/bgp
// sections of one delivery. It changes no state, so a refused verify and a CLI
// validate leave the running filters as they were.
func (r *roleRun) parseRoleConfig(sections []sdk.ConfigSection) (roleConfig, bool, error) {
	return r.parseRoleConfigWithBase(roleConfig{}, sections)
}

func (r *roleRun) parseRoleConfigWithBase(base roleConfig, sections []sdk.ConfigSection) (roleConfig, bool, error) {
	policyRoot, delivered, err := policySection(sections)
	if err != nil {
		return roleConfig{}, false, err
	}
	if !delivered {
		// No policy section: the policy root states no asn-set, so a
		// transit-asns name finds nothing and transitSetASNs refuses it.
		policyRoot = map[string]any{}
	}

	cfg := roleConfig{
		peers:              base.peers,
		nameToIP:           base.nameToIP,
		peerKeys:           base.peerKeys,
		upstream:           base.upstream,
		instances:          maps.Clone(base.instances),
		rolelessByInstance: maps.Clone(base.rolelessByInstance),
	}
	if cfg.rolelessByInstance == nil {
		cfg.rolelessByInstance = make(map[string][]string)
	}
	anyBGPDelivered := false

	for _, section := range sections {
		switch section.Root {
		case configRootBGP:
			anyBGPDelivered = true
			bgpSubtree, ok := configjson.ParseBGPSubtree(section.Data)
			if !ok {
				return roleConfig{}, false, errRoleInvalidBGPConfigJSON
			}
			instCfg, roleless, err := r.parseRoleSubtree("", bgpSubtree, policyRoot)
			if err != nil {
				return roleConfig{}, false, err
			}
			cfg.peers = instCfg.peers
			cfg.nameToIP = instCfg.nameToIP
			cfg.peerKeys = instCfg.peerKeys
			cfg.upstream = instCfg.upstream
			if len(roleless) > 0 {
				cfg.rolelessByInstance[""] = roleless
			} else {
				delete(cfg.rolelessByInstance, "")
			}
		case instanceRootBGP:
			anyBGPDelivered = true
			inst, bgpSubtree, present, err := parseRoleInstanceBGPSection(section)
			if err != nil {
				return roleConfig{}, false, err
			}
			if !present {
				delete(cfg.instances, inst)
				delete(cfg.rolelessByInstance, inst)
				continue
			}
			if bgpSubtree == nil {
				delete(cfg.instances, inst)
				delete(cfg.rolelessByInstance, inst)
				continue
			}
			instCfg, roleless, err := r.parseRoleSubtree(inst, bgpSubtree, policyRoot)
			if err != nil {
				return roleConfig{}, false, err
			}
			if cfg.instances == nil {
				cfg.instances = make(map[string]roleInstanceConfig)
			}
			cfg.instances[inst] = instCfg
			if len(roleless) > 0 {
				cfg.rolelessByInstance[inst] = roleless
			} else {
				delete(cfg.rolelessByInstance, inst)
			}
		}
	}
	if !anyBGPDelivered {
		return roleConfig{}, false, nil
	}
	if len(cfg.instances) == 0 {
		cfg.instances = nil
	}
	if defRoleless := cfg.rolelessByInstance[""]; len(defRoleless) > 0 {
		cfg.roleless = append(cfg.roleless, defRoleless...)
	}
	var instanceOrder []string
	for inst := range cfg.rolelessByInstance {
		if inst != "" {
			instanceOrder = append(instanceOrder, inst)
		}
	}
	slices.Sort(instanceOrder)
	for _, inst := range instanceOrder {
		prefix := roleSubjectPrefix(inst)
		for _, name := range cfg.rolelessByInstance[inst] {
			cfg.roleless = append(cfg.roleless, prefix+name)
		}
	}
	if len(cfg.rolelessByInstance) == 0 {
		cfg.rolelessByInstance = nil
	}
	return cfg, true, nil
}

func (r *roleRun) parseRoleSubtree(instance string, bgpSubtree, policyRoot map[string]any) (roleInstanceConfig, []string, error) {
	if err := validateRoleConfigValuesInInstance(instance, bgpSubtree); err != nil {
		return roleInstanceConfig{}, nil, err
	}
	upstream, err := r.deriveUpstreamSetInInstance(instance, bgpSubtree, policyRoot)
	if err != nil {
		return roleInstanceConfig{}, nil, err
	}
	roleless, err := r.rolelessPeers(bgpSubtree)
	if err != nil {
		if instance != "" {
			return roleInstanceConfig{}, nil, fmt.Errorf("network instance %s: %w", instance, err)
		}
		return roleInstanceConfig{}, nil, err
	}
	peers, nameToIP := r.extractPeerRoleConfigsFromSubtree(bgpSubtree)
	return roleInstanceConfig{
		peers:    peers,
		nameToIP: nameToIP,
		peerKeys: configuredPeerKeys(bgpSubtree),
		upstream: upstream,
	}, roleless, nil
}

// policySection answers the policy root's body, the asn-sets transit-asns
// names; delivered is false when no policy section was delivered, so the
// caller decides what absence means rather than reading a nil map. The policy
// root is a ConfigReads root, delivered whole beside bgp whenever either
// changes (docs/architecture/config/transaction-protocol.md).
func policySection(sections []sdk.ConfigSection) (body map[string]any, delivered bool, err error) {
	for _, section := range sections {
		if section.Root != policy.RootName {
			continue
		}
		var root map[string]any
		if err := json.Unmarshal([]byte(section.Data), &root); err != nil {
			return nil, false, fmt.Errorf("bgp-role: the policy config section is not valid JSON: %w; "+
				"fix: check the candidate with `ze config validate <file>`", err)
		}
		// The section carries the root keyed by its name, as the bgp one does.
		if inner, wrapped := root[policy.RootName].(map[string]any); wrapped {
			return inner, true, nil
		}
		return root, true, nil
	}
	return nil, false, nil
}

// publishRoleConfig makes cfg the config the filters and OnValidateOpen read.
// It prunes nothing and cannot fail; the notice that follows it runs outside
// filterMu (installRoleConfig).
func (r *roleRun) publishRoleConfig(cfg roleConfig) {
	r.filterMu.Lock()
	r.filterPeerConfigs = cfg.peers
	r.filterNameToIP = cfg.nameToIP
	r.filterPeerKeys = cfg.peerKeys
	// Update or clear existing named instances; keep their learned roles until
	// pruneLearnedRoles runs on commit so a rollback can restore prior config.
	for inst, st := range r.instances {
		if next, ok := cfg.instances[inst]; ok {
			st.filterPeerConfigs = next.peers
			st.filterNameToIP = next.nameToIP
			st.filterPeerKeys = next.peerKeys
			set := next.upstream
			st.upstreamASNs.Store(&set)
			continue
		}
		st.filterPeerConfigs = nil
		st.filterNameToIP = nil
		st.filterPeerKeys = nil
		var empty upstreamSet
		st.upstreamASNs.Store(&empty)
	}
	for inst, next := range cfg.instances {
		if _, exists := r.instances[inst]; exists {
			continue
		}
		st := r.ensureStateForInstanceLocked(inst)
		st.filterPeerConfigs = next.peers
		st.filterNameToIP = next.nameToIP
		st.filterPeerKeys = next.peerKeys
		set := next.upstream
		st.upstreamASNs.Store(&set)
	}
	r.filterMu.Unlock()
	// The upstream set swaps whole: a reload that adds or removes a provider
	// peer, or edits an asn-set, changes what the next route compares, with
	// no chain rebuilt and no session reset.
	r.installUpstreamSet(cfg.upstream)
}

// installedRoleConfig returns the default-instance snapshot publishRoleConfig
// last installed. The maps are replaced whole and never written after, so the
// caller reads them without the lock.
func (r *roleRun) installedRoleConfig() roleConfig {
	r.filterMu.RLock()
	defer r.filterMu.RUnlock()
	cfg := roleConfig{peers: r.filterPeerConfigs, nameToIP: r.filterNameToIP, peerKeys: r.filterPeerKeys}
	if set := r.upstreamASNs.Load(); set != nil {
		cfg.upstream = *set
	}
	return cfg
}

// installedRoleConfigInInstance returns the config snapshot for network
// instance inst. Never falls back to default for a named instance.
func (r *roleRun) installedRoleConfigInInstance(inst string) roleInstanceConfig {
	r.filterMu.RLock()
	defer r.filterMu.RUnlock()
	st := r.stateForInstanceLocked(inst)
	if st == nil {
		return roleInstanceConfig{}
	}
	cfg := roleInstanceConfig{
		peers:    st.filterPeerConfigs,
		nameToIP: st.filterNameToIP,
		peerKeys: st.filterPeerKeys,
	}
	if set := st.upstreamASNs.Load(); set != nil {
		cfg.upstream = *set
	}
	return cfg
}

// verifyRoleConfig is the plugin's in-process config verifier, which `ze
// config validate` and the editor run without starting the plugin. It parses
// with the same parseRoleConfig the transaction installs from, so what it
// refuses is what Stage 2 refuses, and it logs the roleless warning the
// install logs: an operator validating a config learns which peers no role
// check covers before the daemon runs it.
func verifyRoleConfig(sections []sdk.ConfigSection) error {
	cfg, _, err := detachedRun().parseRoleConfig(sections)
	if err != nil {
		return err
	}
	warnPeersWithoutRole(verifyLogger(), cfg.roleless)
	return nil
}
