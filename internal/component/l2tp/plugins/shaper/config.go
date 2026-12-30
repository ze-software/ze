// Design: docs/research/l2tpv2-ze-integration.md -- l2tp-shaper config

package l2tpshaper

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/opererr"
	coreshaper "github.com/ze-software/ze/internal/core/shaper"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	configRootPolicyShaper = "policy/shaper"
	configRootL2TP         = "l2tp"
	configRootPPPoE        = "pppoe"
)

// shaperConfig holds parsed policy shaper definitions and transport/interface
// policy references from the YANG candidate configuration.
type shaperConfig struct {
	Policies       map[string]coreshaper.Policy
	L2TPRef        string
	PPPoERef       string
	PPPoEIfaceRefs map[string]string
}

func (c *shaperConfig) clone() *shaperConfig {
	if c == nil {
		return &shaperConfig{Policies: map[string]coreshaper.Policy{}}
	}
	out := &shaperConfig{
		Policies: make(map[string]coreshaper.Policy, len(c.Policies)),
		L2TPRef:  c.L2TPRef,
		PPPoERef: c.PPPoERef,
	}
	maps.Copy(out.Policies, c.Policies)
	if len(c.PPPoEIfaceRefs) > 0 {
		out.PPPoEIfaceRefs = make(map[string]string, len(c.PPPoEIfaceRefs))
		maps.Copy(out.PPPoEIfaceRefs, c.PPPoEIfaceRefs)
	}
	return out
}

func (c *shaperConfig) configuredAny() bool {
	if len(c.Policies) > 0 {
		return true
	}
	if c.L2TPRef != "" {
		return true
	}
	if c.PPPoERef != "" {
		return true
	}
	return len(c.PPPoEIfaceRefs) > 0
}

// policyFor resolves the configured default shaper policy for accessType and
// accessIface, returning false when shaping is unconfigured or opted out.
func (c *shaperConfig) policyFor(accessType subscriber.AccessType, accessIface string) (coreshaper.Policy, bool) {
	// refuse-by-default: guards shaperPlugin.onSessionUp -- unconfigured shaper leaves subscriber traffic unlimited
	if c == nil {
		return coreshaper.Policy{}, false
	}
	if accessType == subscriber.AccessPPPoE {
		var ifaceRef string
		if len(c.PPPoEIfaceRefs) > 0 {
			ifaceRef = c.PPPoEIfaceRefs[accessIface]
		}
		_, pol, configured, err := coreshaper.ResolveReference(c.Policies, c.PPPoERef, ifaceRef)
		if err != nil {
			return coreshaper.Policy{}, false
		}
		return pol, configured
	}
	if c.L2TPRef == "" {
		return coreshaper.Policy{}, false
	}
	pol, ok := c.Policies[c.L2TPRef]
	return pol, ok
}

// parseShaperSections merges sections into base (or an empty shaperConfig) and
// validates every policy definition and consumer reference across policy/shaper,
// l2tp, and pppoe.
func parseShaperSections(base *shaperConfig, sections []sdk.ConfigSection) (*shaperConfig, bool, error) {
	cfg := base.clone()
	for _, sec := range sections {
		switch sec.Root {
		case configRootPolicyShaper:
			if err := parsePolicyShaperSection(cfg, sec.Data); err != nil {
				return nil, false, err
			}
		case configRootL2TP:
			if err := parseL2TPShaperSection(cfg, sec.Data); err != nil {
				return nil, false, err
			}
		case configRootPPPoE:
			if err := parsePPPoEShaperSection(cfg, sec.Data); err != nil {
				return nil, false, err
			}
		}
	}
	if err := validateShaperConfig(cfg); err != nil {
		return nil, false, err
	}
	if !cfg.configuredAny() {
		return nil, false, nil
	}
	return cfg, true, nil
}

func parsePolicyShaperSection(cfg *shaperConfig, data string) error {
	cfg.Policies = map[string]coreshaper.Policy{}
	if data == "" {
		return nil
	}
	var tree map[string]any
	if err := json.Unmarshal([]byte(data), &tree); err != nil {
		return fmt.Errorf("%s: invalid policy shaper config JSON: %w", Name, err)
	}
	policyBlock, ok := tree["policy"].(map[string]any)
	// refuse-by-default: guards parseShaperSections -- an empty policy section clears policy definitions without failing
	if !ok {
		return nil
	}
	policies, err := coreshaper.ParsePoliciesMap(policyBlock, traffic.ParseRateBps)
	if err != nil {
		return fmt.Errorf("%s: %w", Name, err)
	}
	for name, pol := range policies {
		if err := traffic.ValidateRate(pol.DownloadRate); err != nil {
			return fmt.Errorf("%s: policy shaper %q download-rate: %w", Name, name, err)
		}
		if err := traffic.ValidateRate(pol.UploadRateOrDefault()); err != nil {
			return fmt.Errorf("%s: policy shaper %q upload-rate: %w", Name, name, err)
		}
	}
	cfg.Policies = policies
	return nil
}

func parseL2TPShaperSection(cfg *shaperConfig, data string) error {
	cfg.L2TPRef = ""
	if data == "" {
		return nil
	}
	var tree map[string]any
	if err := json.Unmarshal([]byte(data), &tree); err != nil {
		return fmt.Errorf("%s: invalid l2tp config JSON: %w", Name, err)
	}
	l2tpBlock, ok := tree[configRootL2TP].(map[string]any)
	// refuse-by-default: guards parseShaperSections -- an empty l2tp section clears the l2tp shaper reference
	if !ok {
		return nil
	}
	rawRef, present := l2tpBlock["shaper"]
	// refuse-by-default: guards parseShaperSections -- l2tp without a shaper leaf clears the l2tp shaper reference
	if !present {
		return nil
	}
	ref, ok := rawRef.(string)
	if !ok {
		return fmt.Errorf("%s: l2tp shaper must be a policy name string, got %T", Name, rawRef)
	}
	if ref == coreshaper.NoneRef {
		return opererr.New(
			`/l2tp/shaper cannot be "none"`,
			`"none" is only valid under pppoe interface <name> to opt out of a transport default; delete l2tp shaper instead`,
			"delete l2tp shaper",
		)
	}
	cfg.L2TPRef = ref
	return nil
}

func parsePPPoEShaperSection(cfg *shaperConfig, data string) error {
	cfg.PPPoERef = ""
	cfg.PPPoEIfaceRefs = nil
	if data == "" {
		return nil
	}
	var tree map[string]any
	if err := json.Unmarshal([]byte(data), &tree); err != nil {
		return fmt.Errorf("%s: invalid pppoe config JSON: %w", Name, err)
	}
	pppoeBlock, ok := tree[configRootPPPoE].(map[string]any)
	// refuse-by-default: guards parseShaperSections -- an empty pppoe section clears pppoe shaper references
	if !ok {
		return nil
	}
	if rawRef, present := pppoeBlock["shaper"]; present {
		ref, ok := rawRef.(string)
		if !ok {
			return fmt.Errorf("%s: pppoe shaper must be a policy name string, got %T", Name, rawRef)
		}
		if ref == coreshaper.NoneRef {
			return opererr.New(
				`/pppoe/shaper cannot be "none"`,
				`"none" is only valid under pppoe interface <name> to opt out of a transport default; delete pppoe shaper instead`,
				"delete pppoe shaper",
			)
		}
		cfg.PPPoERef = ref
	}
	ifEntries, ok := pppoeBlock["interface"].(map[string]any)
	// refuse-by-default: guards parseShaperSections -- pppoe without an interface block clears per-interface overrides
	if !ok {
		return nil
	}
	if len(ifEntries) == 0 {
		return nil
	}
	refs := make(map[string]string, len(ifEntries))
	for ifName, rawBody := range ifEntries {
		body, ok := rawBody.(map[string]any)
		if !ok {
			continue
		}
		rawRef, present := body["shaper"]
		if !present {
			continue
		}
		ref, ok := rawRef.(string)
		if !ok {
			return fmt.Errorf("%s: pppoe interface %q shaper must be a policy name string, got %T", Name, ifName, rawRef)
		}
		if ref != "" {
			refs[ifName] = ref
		}
	}
	if len(refs) > 0 {
		cfg.PPPoEIfaceRefs = refs
	}
	return nil
}

func validateShaperConfig(cfg *shaperConfig) error {
	if cfg.L2TPRef != "" {
		if _, ok := cfg.Policies[cfg.L2TPRef]; !ok {
			return opererr.New(
				"/l2tp/shaper references unknown policy shaper "+`"`+cfg.L2TPRef+`"`,
				"Referenced subscriber shaper policy does not exist under policy shaper",
				"set policy shaper "+cfg.L2TPRef+" download-rate 10mbit",
			)
		}
	}
	if _, _, _, err := coreshaper.ResolveReference(cfg.Policies, cfg.PPPoERef, ""); err != nil {
		return err
	}
	if len(cfg.PPPoEIfaceRefs) == 0 {
		return nil
	}
	ifNames := make([]string, 0, len(cfg.PPPoEIfaceRefs))
	for name := range cfg.PPPoEIfaceRefs {
		ifNames = append(ifNames, name)
	}
	slices.Sort(ifNames)
	for _, ifName := range ifNames {
		if _, _, _, err := coreshaper.ResolveReference(cfg.Policies, cfg.PPPoERef, cfg.PPPoEIfaceRefs[ifName]); err != nil {
			return fmt.Errorf("pppoe interface %s: %w", ifName, err)
		}
	}
	return nil
}
