// Design: docs/architecture/plugin/rib-storage-design.md -- opt-in pre-import routes.
package adj_rib_in

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"reflect"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/importobserve"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	prePolicyConfigKey    = "pre-policy-rib"
	prePolicyConfigRoot   = "bgp/" + prePolicyConfigKey
	prePolicyDefaultPaths = 32768
	prePolicyDefaultBytes = 33554432
)

var (
	errPrePolicyMaxPaths = errors.New("bgp pre-policy-rib maximum-paths must be 1..262144")
	errPrePolicyMaxBytes = errors.New("bgp pre-policy-rib maximum-wire-bytes must be 1024..268435456")
	errPrePolicyPeer     = errors.New("bgp pre-policy-rib peer requires a name and at least one family")
)

type prePolicyConfig struct {
	peers    map[string]map[family.Family]bool
	maxPaths int
	maxBytes int
}

// adjRIBInConfig holds the plugin's own bgp/pre-policy-rib and
// network/instance/*/bgp/pre-policy-rib roots beside the read-only policy
// registry used by `| limit community-list` and `| limit as-path-list` on both
// views. bgpInstances holds the named instances that have a `bgp` block, which
// are the ones that keep a receive store.
type adjRIBInConfig struct {
	prePolicy        prePolicyConfig
	instances        map[string]prePolicyConfig
	bgpInstances     map[string]bool
	inspectionPolicy *policy.Registry
	// metricPeers comes from every `bgp` block, which this plugin only reads.
	metricPeers metricPeers
}

func samePrePolicyConfig(a, b prePolicyConfig) bool {
	if a.maxPaths != b.maxPaths {
		return false
	}
	if a.maxBytes != b.maxBytes {
		return false
	}
	if len(a.peers) == 0 && len(b.peers) == 0 {
		return true
	}
	return reflect.DeepEqual(a.peers, b.peers)
}

func samePrePolicyInstances(a, b map[string]prePolicyConfig) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok {
			return false
		}
		if !samePrePolicyConfig(va, vb) {
			return false
		}
	}
	return true
}

func parseInstancePrePolicySection(section sdk.ConfigSection) (instance string, root map[string]any, present bool, err error) {
	inst := normalizeAdjRIBInInstance(section.NetworkInstance)
	if inst == "" {
		return "", nil, false, fmt.Errorf("read %s: missing network instance name", instancePrePolicyConfigRoot)
	}
	var wrapper map[string]any
	if err := json.Unmarshal([]byte(section.Data), &wrapper); err != nil {
		return "", nil, false, fmt.Errorf("read network instance %s bgp pre-policy-rib: %w", inst, err)
	}
	if len(wrapper) == 0 {
		return inst, nil, false, nil
	}
	netMap, ok := wrapper[ni.ConfigRoot].(map[string]any)
	if !ok {
		return "", nil, false, fmt.Errorf("read network instance %s bgp pre-policy-rib: unexpected wrapper shape", inst)
	}
	instList, ok := netMap[ni.InstanceListKey].(map[string]any)
	if !ok {
		return "", nil, false, fmt.Errorf("read network instance %s bgp pre-policy-rib: missing instance list", inst)
	}
	instMap, ok := instList[inst].(map[string]any)
	if !ok {
		return inst, nil, false, nil
	}
	bgpMap, ok := instMap["bgp"].(map[string]any)
	if !ok {
		return inst, nil, false, nil
	}
	preMap, ok := bgpMap[prePolicyConfigKey].(map[string]any)
	if !ok {
		return inst, nil, false, nil
	}
	return inst, preMap, true, nil
}

// instanceBGPBlock returns the `bgp` block that an instanceRootBGP section holds.
// A section without one is the removal of that block, and gives an empty one.
func instanceBGPBlock(section sdk.ConfigSection) (instance, block string, err error) {
	inst := normalizeAdjRIBInInstance(section.NetworkInstance)
	if inst == "" {
		return "", "", fmt.Errorf("read %s: missing network instance name", instanceRootBGP)
	}
	var root map[string]map[string]map[string]struct {
		BGP json.RawMessage `json:"bgp"`
	}
	if err := json.Unmarshal([]byte(section.Data), &root); err != nil {
		return "", "", fmt.Errorf("read network instance %s bgp: %w", inst, err)
	}
	return inst, string(root[ni.ConfigRoot][ni.InstanceListKey][inst].BGP), nil
}

func parseAdjRIBInConfigSections(base adjRIBInConfig, sections []sdk.ConfigSection) (adjRIBInConfig, bool, error) {
	cfg := adjRIBInConfig{
		prePolicy:        base.prePolicy,
		inspectionPolicy: base.inspectionPolicy,
	}
	readPrePolicy := false
	readOtherRoot := false
	bgpInstances := maps.Clone(base.bgpInstances)
	nextInstances := maps.Clone(base.instances)
	peers := maps.Clone(base.metricPeers)
	for _, section := range sections {
		switch section.Root {
		case protocolNameBGP:
			var err error
			if peers, err = peers.with("", section.Data); err != nil {
				return adjRIBInConfig{}, false, fmt.Errorf("read bgp: %w", err)
			}
			readOtherRoot = true
		case policy.RootName:
			definitions, err := policy.RegistryFromSection(section)
			if err != nil {
				return adjRIBInConfig{}, false, err
			}
			cfg.inspectionPolicy = definitions
			readOtherRoot = true
		case instanceRootBGP:
			inst, block, err := instanceBGPBlock(section)
			if err != nil {
				return adjRIBInConfig{}, false, err
			}
			readOtherRoot = true
			if peers, err = peers.with(inst, block); err != nil {
				return adjRIBInConfig{}, false, fmt.Errorf("read network instance %s bgp: %w", inst, err)
			}
			if block == "" {
				delete(bgpInstances, inst)
				continue
			}
			if bgpInstances == nil {
				bgpInstances = make(map[string]bool)
			}
			bgpInstances[inst] = true
		case prePolicyConfigRoot:
			var wrapper map[string]any
			if err := json.Unmarshal([]byte(section.Data), &wrapper); err != nil {
				return adjRIBInConfig{}, false, fmt.Errorf("read bgp pre-policy-rib: %w", err)
			}
			root := configvalue.Section(prePolicyConfigRoot, wrapper)
			if root != nil {
				parsed, err := readPrePolicyConfig(root)
				if err != nil {
					return adjRIBInConfig{}, false, err
				}
				cfg.prePolicy = parsed
			} else {
				cfg.prePolicy = prePolicyConfig{}
			}
			readPrePolicy = true
		case instancePrePolicyConfigRoot:
			inst, root, present, err := parseInstancePrePolicySection(section)
			if err != nil {
				return adjRIBInConfig{}, false, err
			}
			readPrePolicy = true
			if !present {
				delete(nextInstances, inst)
				continue
			}
			if root == nil {
				delete(nextInstances, inst)
				continue
			}
			parsed, err := readPrePolicyConfig(root)
			if err != nil {
				return adjRIBInConfig{}, false, fmt.Errorf("network instance %s: %w", inst, err)
			}
			if nextInstances == nil {
				nextInstances = make(map[string]prePolicyConfig)
			}
			nextInstances[inst] = parsed
		}
	}
	cfg.bgpInstances = bgpInstances
	cfg.metricPeers = peers
	if readPrePolicy {
		if len(nextInstances) > 0 {
			cfg.instances = nextInstances
		}
		return cfg, true, nil
	}
	if readOtherRoot {
		cfg.instances = base.instances
		return cfg, true, nil
	}
	// Missing on a transaction that removes the owned root installs the disabled
	// pre-policy state while keeping the last read-only policy registry.
	cfg.prePolicy = prePolicyConfig{}
	cfg.instances = nil
	return cfg, true, nil
}

func newAdjRIBInConfigTx(r *AdjRIBInManager, inputs *prePolicyRuntime) *sdk.ConfigTx[adjRIBInConfig] {
	return newAdjRIBInHostConfigTx(nil, r, inputs)
}

func newAdjRIBInHostConfigTx(host *adjRIBHost, r *AdjRIBInManager, inputs *prePolicyRuntime) *sdk.ConfigTx[adjRIBInConfig] {
	var running atomic.Pointer[adjRIBInConfig]
	parse := func(sections []sdk.ConfigSection) (adjRIBInConfig, bool, error) {
		if current := running.Load(); current != nil {
			return parseAdjRIBInConfigSections(*current, sections)
		}
		return parseAdjRIBInConfigSections(adjRIBInConfig{}, sections)
	}
	install := func(cfg adjRIBInConfig) error {
		prev := running.Load()
		if prev == nil || !samePrePolicyConfig(prev.prePolicy, cfg.prePolicy) || !samePrePolicyInstances(prev.instances, cfg.instances) {
			if err := inputs.installAll(cfg.prePolicy, cfg.instances); err != nil {
				return err
			}
		}
		if host != nil {
			host.setInspectionPolicy(cfg.inspectionPolicy)
			host.setConfigured(cfg.bgpInstances)
			host.extendMetricPeers(cfg.metricPeers)
		} else if r != nil {
			r.inspectionPolicy.Store(cfg.inspectionPolicy)
		}
		if inputs != nil {
			inputs.setInspectionPolicy(cfg.inspectionPolicy)
		}
		installed := cfg
		running.Store(&installed)
		return nil
	}
	return sdk.NewConfigTx(adjRIBInConfig{}, parse, install)
}

func readPrePolicyConfig(root map[string]any) (prePolicyConfig, error) {
	cfg := prePolicyConfig{
		peers:    make(map[string]map[family.Family]bool),
		maxPaths: prePolicyDefaultPaths,
		maxBytes: prePolicyDefaultBytes,
	}
	if value, set := root["maximum-paths"]; set {
		paths, okay := configvalue.Int(value)
		if !okay {
			return prePolicyConfig{}, errPrePolicyMaxPaths
		}
		if paths < 1 {
			return prePolicyConfig{}, errPrePolicyMaxPaths
		}
		if paths > 262144 {
			return prePolicyConfig{}, errPrePolicyMaxPaths
		}
		cfg.maxPaths = int(paths)
	}
	if value, set := root["maximum-wire-bytes"]; set {
		bytes, okay := configvalue.Int(value)
		if !okay {
			return prePolicyConfig{}, errPrePolicyMaxBytes
		}
		if bytes < 1024 {
			return prePolicyConfig{}, errPrePolicyMaxBytes
		}
		if bytes > 268435456 {
			return prePolicyConfig{}, errPrePolicyMaxBytes
		}
		cfg.maxBytes = int(bytes)
	}
	for _, entry := range configvalue.ListEntries(root["peer"]) {
		name := entry.Key
		if addr, err := netip.ParseAddr(name); err == nil {
			name = addr.String()
		}
		watched := make(map[family.Family]bool)
		for _, familyName := range configvalue.LeafList(entry.Fields["family"]) {
			fam, ok := family.LookupFamily(familyName)
			if !ok {
				return prePolicyConfig{}, unsupportedPrePolicyFamily(familyName)
			}
			if nlrisplit.Get(fam) == nil {
				return prePolicyConfig{}, unsupportedPrePolicyFamily(familyName)
			}
			if nlrisplit.GetPrefixKey(fam) == nil {
				return prePolicyConfig{}, unsupportedPrePolicyFamily(familyName)
			}
			watched[fam] = true
		}
		if name == "" {
			return prePolicyConfig{}, errPrePolicyPeer
		}
		if len(watched) == 0 {
			return prePolicyConfig{}, errPrePolicyPeer
		}
		cfg.peers[name] = watched
	}
	if len(cfg.peers) == 0 {
		return prePolicyConfig{}, errors.New("bgp pre-policy-rib requires at least one peer and family")
	}
	return cfg, nil
}

func unsupportedPrePolicyFamily(name string) error {
	return fmt.Errorf("bgp pre-policy-rib cannot retain unsupported family %q", name)
}

type prePolicyRuntime struct {
	mu               sync.RWMutex
	store            prePolicyStore
	instances        map[string]*prePolicyStore
	inspectionPolicy atomic.Pointer[policy.Registry]
	bus              ze.EventBus
	stop             func()
}

func (r *prePolicyRuntime) observe(event importobserve.Message) {
	inst := normalizeAdjRIBInInstance(event.Session.NetworkInstance)
	if inst == "" {
		r.store.observe(event)
		return
	}
	r.mu.RLock()
	st := r.instances[inst]
	r.mu.RUnlock()
	if st == nil {
		return
	}
	st.observe(event)
}

func (r *prePolicyRuntime) storeForInstance(inst string) *prePolicyStore {
	inst = normalizeAdjRIBInInstance(inst)
	if inst == "" {
		return &r.store
	}
	r.mu.RLock()
	st := r.instances[inst]
	r.mu.RUnlock()
	if st != nil {
		return st
	}
	// Return an empty store carrying the inspection policy rather than falling
	// back to the default instance's pre-policy routes.
	empty := &prePolicyStore{}
	empty.inspectionPolicy.Store(r.inspectionPolicy.Load())
	return empty
}

func (r *prePolicyRuntime) setInspectionPolicy(reg *policy.Registry) {
	r.inspectionPolicy.Store(reg)
	r.store.inspectionPolicy.Store(reg)
	r.mu.RLock()
	for _, st := range r.instances {
		st.inspectionPolicy.Store(reg)
	}
	r.mu.RUnlock()
}

func (r *prePolicyRuntime) installAll(def prePolicyConfig, instances map[string]prePolicyConfig) error {
	anyActive := len(def.peers) != 0
	for _, cfg := range instances {
		if len(cfg.peers) != 0 {
			anyActive = true
			break
		}
	}
	if anyActive {
		if r.stop == nil {
			if r.bus == nil {
				return errors.New("bgp pre-policy-rib requires bgp-adj-rib-in to run in the daemon process")
			}
			stop, err := importobserve.Subscribe(r.bus, r.observe)
			if err != nil {
				return err
			}
			r.stop = stop
		}
	} else if r.stop != nil {
		r.stop()
		r.stop = nil
	}
	r.store.installConfig(def)
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(instances) == 0 {
		for _, st := range r.instances {
			st.installConfig(prePolicyConfig{})
		}
		r.instances = nil
		return nil
	}
	if r.instances == nil {
		r.instances = make(map[string]*prePolicyStore, len(instances))
	}
	for inst, st := range r.instances {
		if _, exists := instances[inst]; !exists {
			st.installConfig(prePolicyConfig{})
			delete(r.instances, inst)
		}
	}
	pol := r.inspectionPolicy.Load()
	for inst, cfg := range instances {
		st, ok := r.instances[inst]
		if !ok {
			st = &prePolicyStore{}
			st.inspectionPolicy.Store(pol)
			r.instances[inst] = st
		}
		st.installConfig(cfg)
	}
	return nil
}

func verifyPrePolicyConfig(sections []rpc.ConfigSection) error {
	_, _, err := parseAdjRIBInConfigSections(adjRIBInConfig{}, sections)
	return err
}
