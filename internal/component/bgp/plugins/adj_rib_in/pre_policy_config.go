// Design: docs/architecture/plugin/rib-storage-design.md -- opt-in pre-import routes.
package adj_rib_in

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/importobserve"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	prePolicyConfigRoot   = "bgp/pre-policy-rib"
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

// adjRIBInConfig holds the plugin's own bgp/pre-policy-rib root beside the
// read-only policy registry used by `| limit community-list` and
// `| limit as-path-list` on both views.
type adjRIBInConfig struct {
	prePolicy        prePolicyConfig
	inspectionPolicy *policy.Registry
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

func parseAdjRIBInConfigSections(base adjRIBInConfig, sections []sdk.ConfigSection) (adjRIBInConfig, bool, error) {
	cfg := base
	readPrePolicy := false
	readPolicy := false
	for _, section := range sections {
		switch section.Root {
		case policy.RootName:
			definitions, err := policy.RegistryFromSection(section)
			if err != nil {
				return adjRIBInConfig{}, false, err
			}
			cfg.inspectionPolicy = definitions
			readPolicy = true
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
		}
	}
	if readPrePolicy {
		return cfg, true, nil
	}
	if readPolicy {
		return cfg, true, nil
	}
	// Missing on a transaction that removes the owned root installs the disabled
	// pre-policy state while keeping the last read-only policy registry.
	cfg.prePolicy = prePolicyConfig{}
	return cfg, true, nil
}

func newAdjRIBInConfigTx(r *AdjRIBInManager, inputs *prePolicyRuntime) *sdk.ConfigTx[adjRIBInConfig] {
	var running atomic.Pointer[adjRIBInConfig]
	parse := func(sections []sdk.ConfigSection) (adjRIBInConfig, bool, error) {
		if current := running.Load(); current != nil {
			return parseAdjRIBInConfigSections(*current, sections)
		}
		return parseAdjRIBInConfigSections(adjRIBInConfig{}, sections)
	}
	install := func(cfg adjRIBInConfig) error {
		prev := running.Load()
		if prev == nil || !samePrePolicyConfig(prev.prePolicy, cfg.prePolicy) {
			if err := inputs.install(cfg.prePolicy); err != nil {
				return err
			}
		}
		if r != nil {
			r.inspectionPolicy.Store(cfg.inspectionPolicy)
		}
		if inputs != nil {
			inputs.store.inspectionPolicy.Store(cfg.inspectionPolicy)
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
	store prePolicyStore
	bus   ze.EventBus
	stop  func()
}

func (r *prePolicyRuntime) install(cfg prePolicyConfig) error {
	if len(cfg.peers) != 0 {
		if r.stop == nil {
			if r.bus == nil {
				return errors.New("bgp pre-policy-rib requires bgp-adj-rib-in to run in the daemon process")
			}
			stop, err := importobserve.Subscribe(r.bus, r.store.observe)
			if err != nil {
				return err
			}
			r.stop = stop
		}
	} else if r.stop != nil {
		r.stop()
		r.stop = nil
	}
	r.store.installConfig(cfg)
	return nil
}

func verifyPrePolicyConfig(sections []rpc.ConfigSection) error {
	_, _, err := parseAdjRIBInConfigSections(adjRIBInConfig{}, sections)
	return err
}
