// Design: docs/architecture/plugin/rib-storage-design.md -- opt-in pre-import routes.
package adj_rib_in

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/importobserve"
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

func parsePrePolicyConfig(sections []sdk.ConfigSection) (prePolicyConfig, bool, error) {
	for _, section := range sections {
		if section.Root != prePolicyConfigRoot {
			continue
		}
		var wrapper map[string]any
		if err := json.Unmarshal([]byte(section.Data), &wrapper); err != nil {
			return prePolicyConfig{}, false, fmt.Errorf("read bgp pre-policy-rib: %w", err)
		}
		root := configvalue.Section(prePolicyConfigRoot, wrapper)
		if root != nil {
			cfg, err := readPrePolicyConfig(root)
			return cfg, true, err
		}
	}
	// The owner receives the selected section as a whole. Missing on a
	// transaction that removes the root means install the disabled state.
	return prePolicyConfig{}, true, nil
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
	_, _, err := parsePrePolicyConfig(sections)
	return err
}
