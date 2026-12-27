// Design: docs/guide/rpki.md -- candidate PKI isolation and partial-root reloads
package rpki

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/policygroup"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// parseRPKISections resolves candidate credentials, policy address groups, and
// per-instance BGP peer/group RPKI overrides without modifying the live PKI store.
// A runtime delivery replaces only the roots and network instances it contains;
// an explicit empty section removes that root or instance, whereas omission retains
// its committed value. Policy is decoded before BGP regardless of section order,
// and a policy-only or global-RPKI reload re-parses retained BGP sections so
// inherited global actions and blackhole @group agreements reflect the updated
// definitions. Startup and the stateless verifier pass nil for previous.
func parseRPKISections(sections []sdk.ConfigSection, previous *rpkiConfig) (*rpkiConfig, error) {
	var store *pki.PKIConfig
	var policySection map[string]any
	var bgpData string
	var rawInstances map[string]string
	hasBGP := false
	hasPolicy := false
	hasInstanceBGP := false
	if previous != nil {
		store = previous.pkiConfig
		policySection = previous.policySection
		bgpData = previous.rawBGPData
		if len(previous.rawInstanceBGPData) > 0 {
			rawInstances = maps.Clone(previous.rawInstanceBGPData)
		}
	}
	for _, section := range sections {
		var err error
		switch section.Root {
		case configRootBGP:
			bgpData = section.Data
			hasBGP = true
		case instanceRootBGP:
			hasInstanceBGP = true
			_, present, parseErr := parseInstanceBGPSection(section)
			if parseErr != nil {
				return nil, parseErr
			}
			if present {
				if rawInstances == nil {
					rawInstances = make(map[string]string)
				}
				rawInstances[section.NetworkInstance] = section.Data
			} else {
				delete(rawInstances, section.NetworkInstance)
			}
		case configRootPKI:
			store, err = pki.ParseJSON(section.Data)
		case policy.RootName:
			policySection, err = decodeRPKIPolicySection(section.Data)
			hasPolicy = true
		}
		if err != nil {
			return nil, err
		}
	}

	groups := policygroup.FromSection(policySection)
	var cfg *rpkiConfig
	if hasBGP || (hasPolicy && bgpData != "") {
		var err error
		cfg, err = parseRPKIConfigWithGroups(bgpData, groups)
		if err != nil {
			return nil, err
		}
		cfg.rawBGPData = bgpData
		cfg.policySection = policySection
	} else {
		cfg = &rpkiConfig{
			OriginNotFoundAction: ASPAPolicyAccept,
			ASPAUnknownAction:    ASPAPolicyAccept,
			ASPAInvalidAction:    ASPAPolicyReject,
			OriginInvalidAction:  ASPAPolicyAccept,
		}
		if previous != nil {
			*cfg = *previous
			// startSessions sorts this slice; the rollback generation must
			// remain independent of the candidate being applied.
			cfg.CacheServers = slices.Clone(previous.CacheServers)
			cfg.InstancePeerActions = cloneInstancePeerActions(previous.InstancePeerActions)
			cfg.ConfiguredInstances = maps.Clone(previous.ConfiguredInstances)
		}
		cfg.policySection = policySection
	}

	if hasBGP || hasPolicy || hasInstanceBGP {
		if len(rawInstances) == 0 {
			cfg.rawInstanceBGPData = nil
			cfg.ConfiguredInstances = nil
			cfg.InstancePeerActions = nil
		} else {
			cfg.rawInstanceBGPData = maps.Clone(rawInstances)
			cfg.ConfiguredInstances = make(map[string]struct{}, len(rawInstances))
			instActions := make(map[string]map[configjson.PeerConfigKey]peerActionSet, len(rawInstances))
			for inst, data := range rawInstances {
				bgpTree, present, err := parseInstanceBGPSection(sdk.ConfigSection{
					Root:            instanceRootBGP,
					NetworkInstance: inst,
					Data:            data,
				})
				if err != nil {
					return nil, err
				}
				if !present {
					continue
				}
				cfg.ConfiguredInstances[inst] = struct{}{}
				peerActions, err := parsePeerActions(bgpTree, cfg, groups)
				if err != nil {
					return nil, fmt.Errorf("rpki: network instance %s: %w", inst, err)
				}
				if len(peerActions) > 0 {
					instActions[inst] = peerActions
				}
			}
			if len(instActions) > 0 {
				cfg.InstancePeerActions = instActions
			} else {
				cfg.InstancePeerActions = nil
			}
		}
	} else {
		cfg.rawInstanceBGPData = maps.Clone(rawInstances)
	}

	if store == nil {
		store = &pki.PKIConfig{}
	}
	if err := pki.Validate(store); err != nil {
		return nil, fmt.Errorf("rpki: candidate PKI: %w", err)
	}
	for _, server := range cfg.CacheServers {
		if server.TLS == nil {
			continue
		}
		if _, err := buildRTRTLSConfig(server.TLS, store); err != nil {
			return nil, fmt.Errorf("rpki: cache %q: %w", server.Address, err)
		}
	}
	cfg.pkiConfig = store
	return cfg, nil
}

func cloneInstancePeerActions(src map[string]map[configjson.PeerConfigKey]peerActionSet) map[string]map[configjson.PeerConfigKey]peerActionSet {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]map[configjson.PeerConfigKey]peerActionSet, len(src))
	for inst, actions := range src {
		dst[inst] = maps.Clone(actions)
	}
	return dst
}

// decodeRPKIPolicySection decodes one delivered policy config section into its
// policy subtree map. An empty delivery ("{}") yields an empty non-nil map so
// policygroup.FromSection marks the section delivered with zero groups.
func decodeRPKIPolicySection(data string) (map[string]any, error) {
	if strings.TrimSpace(data) == "" {
		return map[string]any{}, nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return nil, fmt.Errorf("rpki: invalid policy config JSON: %w", err)
	}
	sec := configvalue.Section(policy.RootName, root)
	if sec == nil {
		return map[string]any{}, nil
	}
	return sec, nil
}

func validateRPKISections(sections []sdk.ConfigSection) error {
	_, err := parseRPKISections(sections, nil)
	return err
}
