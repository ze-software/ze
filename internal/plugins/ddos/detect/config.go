// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- detector configuration
// Related: policy.go -- longest-prefix policy evaluation
// Related: register.go -- section delivery, scoped startup validation, and transaction lifecycle

package detect

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	Name = "ddos-detect"
	// configRoot is the nested YANG config path this plugin owns (ddos/detect).
	// detect owns the shared `ddos` container, so the delivered section is wrapped
	// as {"ddos":{"detect":{...}}}.
	configRoot = "ddos/detect"

	policyRuleList = "ddos detect policy rule"
	policyNobody   = "none"

	cfgRootDDoS   = "ddos"
	cfgSubDetect  = "detect"
	cfgKeyEnabled = "enabled"
	cfgKeyScope   = "scope"
	cfgValTrue    = "true"
	cfgValFalse   = "false"
)

type Config struct {
	Enabled             bool    `json:"enabled"`
	CheckInterval       int     `json:"check-interval"`
	ConfirmDuration     int     `json:"confirm-duration"`
	ClearConsecutive    int     `json:"clear-consecutive-checks"`
	BaselineWindow      int     `json:"baseline-window"`
	ThresholdMultiplier float64 `json:"threshold-multiplier"`
	AbsoluteFloor       float64 `json:"absolute-floor"`
	StartupGrace        int     `json:"startup-grace"`

	// Bandwidth (BPS) trigger: catches low-PPS/high-bandwidth amplification
	// (NTP/memcached/CLDAP) that the PPS threshold misses. BpsFloor is in bits/sec
	// (operator-facing unit); the detector's internal rate is bytes/sec and converts.
	BpsTriggerEnable       bool    `json:"bps-trigger-enable"`
	BpsThresholdMultiplier float64 `json:"bps-threshold-multiplier"`
	BpsFloor               float64 `json:"bps-floor"` // bits/sec; below this the BPS trigger is inert

	// Stage-2 characterization tuning.
	CharacterizeEnable  bool    `json:"characterize-enable"`  // run flow-based classification -> AttackCharacterized
	TopNSources         int     `json:"top-n-sources"`        // max attacker addresses ranked into TopSources
	CharacterizeWindow  int     `json:"characterize-window"`  // seconds of recent flows to consider (0-ts flows always kept)
	CharacterizeTimeout int     `json:"characterize-timeout"` // ms budget for the on-trigger source queries
	EntropyThreshold    float64 `json:"entropy-threshold"`    // source-entropy (bits) at/above which an attack is logged as distributed

	// Policy is the operator's allow/deny traffic policy (prefix-indexed, longest-prefix
	// match). nil = no policy = defend everything (default-action deny). See policy.go.
	Policy *Policy `json:"policy,omitempty"`
}

type ruleEntryInput struct {
	key    string
	action string
	match  string
	scope  string
}

type expandedPolicyRule struct {
	rule     PolicyRule
	key      string
	inverted bool
}

func DefaultConfig() *Config {
	return &Config{
		Enabled:             false,
		CheckInterval:       1,
		ConfirmDuration:     3,
		ClearConsecutive:    10,
		BaselineWindow:      300,
		ThresholdMultiplier: 3.0,
		AbsoluteFloor:       5000,
		StartupGrace:        90,

		BpsTriggerEnable:       true,
		BpsThresholdMultiplier: 3.0,
		BpsFloor:               50_000_000, // 50 Mbps (bits/sec)
		CharacterizeEnable:     true,
		TopNSources:            10,
		CharacterizeWindow:     10,
		CharacterizeTimeout:    2000,
		EntropyThreshold:       2.0,
	}
}

// ParseConfig parses a single delivered ddos/detect JSON section without policy
// group definitions. Literal prefixes and bare hosts resolve normally; @group
// keys fail closed because no policy section was delivered.
func ParseConfig(data string) (*Config, error) {
	return ParseConfigWithGroups(data, policygroup.Lookup{})
}

// ParseConfigWithGroups parses a delivered ddos/detect JSON section using
// groups to resolve @group policy rule keys.
func ParseConfigWithGroups(data string, groups policygroup.Lookup) (*Config, error) {
	cfg := DefaultConfig()
	if strings.TrimSpace(data) == "" {
		return cfg, nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return nil, fmt.Errorf("unmarshal: %w", err)
	}
	// Section is wrapped by ExtractConfigSubtree as {"ddos":{"detect":{...}}}.
	m := configvalue.Section(configRoot, root)
	if m == nil {
		return cfg, nil
	}
	return parseDetectMap(m, groups)
}

// parseDetectSections reads the complete candidate delivery (ddos/detect and
// policy) in either order. present is false when the delivery carries no
// ddos/detect section at all (such as a policy-only config). A delivered empty
// object "{}" for ddos/detect represents root deletion and returns
// (nil, true, nil) so active state is cleared.
func parseDetectSections(sections []sdk.ConfigSection) (*Config, bool, error) {
	var detectRoot map[string]any
	var groups policygroup.Lookup
	var present bool

	for _, s := range sections {
		if s.Root != configRoot && s.Root != policy.RootName {
			continue
		}
		var root map[string]any
		if strings.TrimSpace(s.Data) != "" {
			if err := json.Unmarshal([]byte(s.Data), &root); err != nil {
				return nil, true, fmt.Errorf("ddos-detect: decode %s: %w", s.Root, err)
			}
		}
		if s.Root == configRoot {
			detectRoot = root
			present = true
			continue
		}
		section := configvalue.Section(policy.RootName, root)
		if section == nil {
			// The engine delivers {} when the last policy block was removed.
			section = map[string]any{}
		}
		groups = policygroup.FromSection(section)
	}
	if !present {
		return nil, false, nil
	}
	m := configvalue.Section(configRoot, detectRoot)
	if m == nil {
		return nil, true, nil
	}
	cfg, err := parseDetectMap(m, groups)
	if err != nil {
		return nil, true, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, true, fmt.Errorf("ddos-detect config: %w", err)
	}
	return cfg, true, nil
}

func parseDetectMap(m map[string]any, groups policygroup.Lookup) (*Config, error) {
	cfg := DefaultConfig()
	if v, ok := m[cfgKeyEnabled]; ok {
		if b, ok := cfgBool(v); ok {
			cfg.Enabled = b
		}
	}
	if v, ok := m["check-interval"]; ok {
		if n, ok := toInt(v); ok {
			cfg.CheckInterval = n
		}
	}
	if v, ok := m["confirm-duration"]; ok {
		if n, ok := toInt(v); ok {
			cfg.ConfirmDuration = n
		}
	}
	if v, ok := m["clear-consecutive-checks"]; ok {
		if n, ok := toInt(v); ok {
			cfg.ClearConsecutive = n
		}
	}
	if v, ok := m["baseline-window"]; ok {
		if n, ok := toInt(v); ok {
			cfg.BaselineWindow = n
		}
	}
	if v, ok := m["threshold-multiplier"]; ok {
		if f, ok := toFloat(v); ok {
			cfg.ThresholdMultiplier = f
		}
	}
	if v, ok := m["absolute-floor"]; ok {
		if f, ok := toFloat(v); ok {
			cfg.AbsoluteFloor = f
		}
	}
	if v, ok := m["startup-grace"]; ok {
		if n, ok := toInt(v); ok {
			cfg.StartupGrace = n
		}
	}
	if v, ok := m["bps-trigger-enable"]; ok {
		if b, ok := cfgBool(v); ok {
			cfg.BpsTriggerEnable = b
		}
	}
	if v, ok := m["bps-threshold-multiplier"]; ok {
		if f, ok := toFloat(v); ok {
			cfg.BpsThresholdMultiplier = f
		}
	}
	if v, ok := m["bps-floor"]; ok {
		if f, ok := toFloat(v); ok {
			cfg.BpsFloor = f
		}
	}
	if v, ok := m["characterize-enable"]; ok {
		if b, ok := cfgBool(v); ok {
			cfg.CharacterizeEnable = b
		}
	}
	if v, ok := m["top-n-sources"]; ok {
		if n, ok := toInt(v); ok {
			cfg.TopNSources = n
		}
	}
	if v, ok := m["characterize-window"]; ok {
		if n, ok := toInt(v); ok {
			cfg.CharacterizeWindow = n
		}
	}
	if v, ok := m["characterize-timeout"]; ok {
		if n, ok := toInt(v); ok {
			cfg.CharacterizeTimeout = n
		}
	}
	if v, ok := m["entropy-threshold"]; ok {
		if f, ok := toFloat(v); ok {
			cfg.EntropyThreshold = f
		}
	}
	if pv, ok := m["policy"].(map[string]any); ok {
		p, err := parsePolicyWithGroups(pv, groups)
		if err != nil {
			return nil, err
		}
		cfg.Policy = p
	}
	return cfg, nil
}

// parsePolicy reads the ddos/detect policy container without policy group
// definitions. Literal prefixes and bare hosts resolve normally; @group keys
// fail closed.
func parsePolicy(m map[string]any) (*Policy, error) {
	return parsePolicyWithGroups(m, policygroup.Lookup{})
}

// parsePolicyWithGroups reads the ddos/detect policy container, resolving the
// entire rule key set together through policygroup.ResolveStatic so an empty
// standby group beside a real key succeeds while an all-empty key set is
// refused. Each @group key expands to one PolicyRule per member carrying the
// entry's action, match, and scope; exact duplicates with identical settings
// collapse and colliding prefixes with different settings are refused.
func parsePolicyWithGroups(m map[string]any, groups policygroup.Lookup) (*Policy, error) {
	p := &Policy{DefaultAction: actionDeny}
	if v, ok := m["default-action"].(string); ok && v != "" {
		p.DefaultAction = v
	}
	ruleMap, ok := m["rule"].(map[string]any)
	if !ok {
		return p, nil
	}
	if len(ruleMap) == 0 {
		return p, nil
	}

	storageKeys := make([]string, 0, len(ruleMap))
	for k := range ruleMap {
		storageKeys = append(storageKeys, k)
	}
	slices.Sort(storageKeys)

	entries := make([]ruleEntryInput, 0, len(storageKeys))
	writtenKeys := make([]string, 0, len(storageKeys))
	for _, sk := range storageKeys {
		rm, _ := ruleMap[sk].(map[string]any)
		key := sk
		if rm != nil {
			resolvedKey, err := configvalue.EntryKey(sk, rm)
			if err != nil {
				return nil, err
			}
			key = resolvedKey
		}
		entry := ruleEntryInput{
			key:    key,
			action: cfgStr(rm, "action", actionDeny),
			match:  cfgStr(rm, "match", matchAny),
			scope:  cfgStr(rm, cfgKeyScope, scopeMitigation),
		}
		entries = append(entries, entry)
		writtenKeys = append(writtenKeys, key)
	}

	for _, key := range writtenKeys {
		if key == policyNobody {
			return nil, policygroup.NoneKeyError(policyRuleList)
		}
		name, isRef := strings.CutPrefix(key, "@")
		if isRef && policygroup.ValidName(name) {
			continue
		}
		if err := policygroup.CheckLiteral(policyRuleList, key, writtenKeys, true); err != nil {
			return nil, err
		}
	}

	res, err := policygroup.ResolveStatic(policyRuleList, writtenKeys, groups)
	if err != nil {
		return nil, err
	}

	byPrefix := make(map[netip.Prefix]expandedPolicyRule, len(res.IPv4)+len(res.IPv6))
	for i, entry := range entries {
		// Validate the entry's other leaves even when the key expands to zero
		// prefixes (empty standby beside another key, @nobody, or empty complement).
		if err := validateRuleLeaves(entry.key, entry.action, entry.match, entry.scope); err != nil {
			return nil, err
		}
		contrib := res.Values[i]
		for _, pfx := range contrib.IPv4 {
			if err := mergeExpandedRule(byPrefix, pfx, entry, contrib.Inverted); err != nil {
				return nil, err
			}
		}
		for _, pfx := range contrib.IPv6 {
			if err := mergeExpandedRule(byPrefix, pfx, entry, contrib.Inverted); err != nil {
				return nil, err
			}
		}
	}

	if len(byPrefix) == 0 {
		return p, nil
	}
	p.Rules = make([]PolicyRule, 0, len(byPrefix))
	for _, expanded := range byPrefix {
		p.Rules = append(p.Rules, expanded.rule)
	}
	slices.SortFunc(p.Rules, func(a, b PolicyRule) int {
		if cmp := a.Prefix.Addr().Compare(b.Prefix.Addr()); cmp != 0 {
			return cmp
		}
		return a.Prefix.Bits() - b.Prefix.Bits()
	})
	return p, nil
}

func mergeExpandedRule(byPrefix map[netip.Prefix]expandedPolicyRule, pfx netip.Prefix, entry ruleEntryInput, inverted bool) error {
	candidate := PolicyRule{
		Prefix: pfx,
		Action: entry.action,
		Match:  entry.match,
		Scope:  entry.scope,
	}
	existing, exists := byPrefix[pfx]
	if !exists {
		byPrefix[pfx] = expandedPolicyRule{
			rule:     candidate,
			key:      entry.key,
			inverted: inverted,
		}
		return nil
	}
	if existing.rule == candidate {
		return nil
	}
	return ruleCollisionError(pfx, existing.key, existing.inverted, existing.rule, entry.key, inverted, candidate)
}

func validateRuleLeaves(key, action, match, scope string) error {
	quotedKey := configtext.QuoteCommandWord(key)
	if !validAction(action) {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(policyRuleList).Byte(' ').Str(quotedKey).Str(" has invalid action ").Quoted(action).String(),
			"action must be allow or deny.",
			tb.Reset().Str("set ").Str(policyRuleList).Byte(' ').Str(quotedKey).Str(" action deny").String(),
		)
	}
	switch match {
	case matchSource, matchDestination, matchAny:
	default:
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(policyRuleList).Byte(' ').Str(quotedKey).Str(" has invalid match ").Quoted(match).String(),
			"match must be source, destination, or any.",
			tb.Reset().Str("set ").Str(policyRuleList).Byte(' ').Str(quotedKey).Str(" match any").String(),
		)
	}
	switch scope {
	case scopeDetection, scopeMitigation:
	default:
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str(policyRuleList).Byte(' ').Str(quotedKey).Str(" has invalid scope ").Quoted(scope).String(),
			"scope must be detection or mitigation.",
			tb.Reset().Str("set ").Str(policyRuleList).Byte(' ').Str(quotedKey).Str(" scope mitigation").String(),
		)
	}
	return nil
}

func ruleCollisionError(pfx netip.Prefix, firstKey string, firstInverted bool, first PolicyRule, secondKey string, secondInverted bool, second PolicyRule) error {
	quotedFirst := configtext.QuoteCommandWord(firstKey)
	quotedSecond := configtext.QuoteCommandWord(secondKey)
	var what, why, fix textbuf.Buffer
	what.Str(policyRuleList).Byte(' ').Str(quotedFirst).Str(" and ").Str(quotedSecond).
		Str(" both expand to ").Prefix(pfx).Str(" with different settings")
	why.Str(quotedFirst).Str(" sets action=").Str(first.Action).
		Str(" match=").Str(first.Match).Str(" scope=").Str(first.Scope).
		Str(", while ").Str(quotedSecond).Str(" sets action=").Str(second.Action).
		Str(" match=").Str(second.Match).Str(" scope=").Str(second.Scope).
		Str("; each prefix can carry only one rule.")
	fix.Str("delete ").Str(policyRuleList).Byte(' ').Str(quotedSecond)
	if groupName, isGroup := strings.CutPrefix(secondKey, "@"); isGroup && !secondInverted {
		fix.Str(", or delete policy address-group ").Str(configtext.QuoteCommandWord(groupName)).
			Str(" cidr ").Prefix(pfx)
	} else if groupName, isGroup := strings.CutPrefix(firstKey, "@"); isGroup && !firstInverted {
		fix.Str(", or delete policy address-group ").Str(configtext.QuoteCommandWord(groupName)).
			Str(" cidr ").Prefix(pfx)
	}
	return opererr.New(what.String(), why.String(), fix.String())
}

// validateDetectTree is the scoped original-tree validator for ddos/detect.
// Shared member, host-bit, literal none key, unknown-name, empty-only-list, and
// broken-definition failures are deferred to the whole-tree reference walk
// (referenceFailures) so startup exclusion excludes invalid
// policy/address-group[*] definitions first and preserves ExcludedBlock.LeftOut
// cause propagation. Live-source groups, rule collisions, and ddos/detect
// validation errors are enforced here under the ddos/detect block scope.
func validateDetectTree(tree *config.Tree) error {
	if tree == nil {
		return nil
	}
	ddosTree := tree.GetContainer(cfgRootDDoS)
	if ddosTree == nil {
		return nil
	}
	if ddosTree.IsInactive() {
		return nil
	}
	detectTree := ddosTree.GetContainer(cfgSubDetect)
	if detectTree == nil {
		return nil
	}
	if detectTree.IsInactive() {
		return nil
	}
	lookup := policy.LookupFromPolicyTree(tree.GetContainer(policy.RootName))
	if policyTree := detectTree.GetContainer("policy"); policyTree != nil && !policyTree.IsInactive() {
		rawRules := policyTree.GetListOrdered("rule")
		keys := make([]string, 0, len(rawRules))
		for _, entry := range rawRules {
			if entry.Value != nil {
				if entry.Value.IsInactive() {
					continue
				}
			}
			keys = append(keys, policyTree.ListEntryKey("rule", entry.Key))
		}
		if len(keys) > 0 {
			// refuse-by-default: guards policy.DeferAddressValidationToReferenceWalk -- member, reference, and definition errors belong to the reference walk so LeftOut cause propagation runs first.
			if policy.DeferAddressValidationToReferenceWalk(policyRuleList, keys, lookup, true) {
				return nil
			}
		}
	}
	cfg, err := parseDetectMap(detectTree.ToPluginMap(), lookup)
	if err != nil {
		return err
	}
	return cfg.Validate()
}

func cfgStr(m map[string]any, key, def string) string {
	if v, ok := m[key].(string); ok && v != "" {
		return v
	}
	return def
}

func (c *Config) Validate() error {
	if c.CheckInterval < 1 {
		return fmt.Errorf("check-interval %d out of range [1, 3600]", c.CheckInterval)
	}
	if c.CheckInterval > 3600 {
		return fmt.Errorf("check-interval %d out of range [1, 3600]", c.CheckInterval)
	}
	if c.ConfirmDuration < 0 {
		return fmt.Errorf("confirm-duration %d out of range [0, 3600]", c.ConfirmDuration)
	}
	if c.ConfirmDuration > 3600 {
		return fmt.Errorf("confirm-duration %d out of range [0, 3600]", c.ConfirmDuration)
	}
	if c.ClearConsecutive < 1 {
		return fmt.Errorf("clear-consecutive-checks %d out of range [1, 100]", c.ClearConsecutive)
	}
	if c.ClearConsecutive > 100 {
		return fmt.Errorf("clear-consecutive-checks %d out of range [1, 100]", c.ClearConsecutive)
	}
	if c.BaselineWindow < 10 {
		return fmt.Errorf("baseline-window %d out of range [10, 86400]", c.BaselineWindow)
	}
	if c.BaselineWindow > 86400 {
		return fmt.Errorf("baseline-window %d out of range [10, 86400]", c.BaselineWindow)
	}
	if c.ThresholdMultiplier < 1.0 {
		return fmt.Errorf("threshold-multiplier %f out of range [1.0, 100.0]", c.ThresholdMultiplier)
	}
	if c.ThresholdMultiplier > 100.0 {
		return fmt.Errorf("threshold-multiplier %f out of range [1.0, 100.0]", c.ThresholdMultiplier)
	}
	if c.AbsoluteFloor < 1 {
		return fmt.Errorf("absolute-floor %f must be >= 1", c.AbsoluteFloor)
	}
	if c.StartupGrace < 0 {
		return fmt.Errorf("startup-grace %d out of range [0, 3600]", c.StartupGrace)
	}
	if c.StartupGrace > 3600 {
		return fmt.Errorf("startup-grace %d out of range [0, 3600]", c.StartupGrace)
	}
	if c.BpsThresholdMultiplier < 1.0 {
		return fmt.Errorf("bps-threshold-multiplier %f out of range [1.0, 100.0]", c.BpsThresholdMultiplier)
	}
	if c.BpsThresholdMultiplier > 100.0 {
		return fmt.Errorf("bps-threshold-multiplier %f out of range [1.0, 100.0]", c.BpsThresholdMultiplier)
	}
	if c.BpsFloor < 1 {
		return fmt.Errorf("bps-floor %f must be >= 1", c.BpsFloor)
	}
	if c.TopNSources < 1 {
		return fmt.Errorf("top-n-sources %d out of range [1, 100]", c.TopNSources)
	}
	if c.TopNSources > 100 {
		return fmt.Errorf("top-n-sources %d out of range [1, 100]", c.TopNSources)
	}
	if c.CharacterizeWindow < 1 {
		return fmt.Errorf("characterize-window %d out of range [1, 60]", c.CharacterizeWindow)
	}
	if c.CharacterizeWindow > 60 {
		return fmt.Errorf("characterize-window %d out of range [1, 60]", c.CharacterizeWindow)
	}
	if c.CharacterizeTimeout < 50 {
		return fmt.Errorf("characterize-timeout %d out of range [50, 5000]", c.CharacterizeTimeout)
	}
	if c.CharacterizeTimeout > 5000 {
		return fmt.Errorf("characterize-timeout %d out of range [50, 5000]", c.CharacterizeTimeout)
	}
	if c.EntropyThreshold < 0 {
		return fmt.Errorf("entropy-threshold %f out of range [0, 16]", c.EntropyThreshold)
	}
	if c.EntropyThreshold > 16 {
		return fmt.Errorf("entropy-threshold %f out of range [0, 16]", c.EntropyThreshold)
	}
	if err := c.Policy.validate(); err != nil {
		return err
	}
	return nil
}

// The config framework delivers YANG leaf values as JSON strings (e.g. "5000",
// "true"), so every coercion accepts a string form alongside the native JSON
// type -- matching the rest of ze's plugin config parsers. Without the string
// case, every leaf silently falls back to its default (which for `enabled` left
// the detector permanently disabled).

func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	case string:
		if i, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
			return i, true
		}
		return 0, false
	default:
		return 0, false
	}
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(n), 64); err == nil {
			return f, true
		}
		return 0, false
	default:
		return 0, false
	}
}

// cfgBool coerces a config value (native JSON bool or the string form "true"/
// "false" the framework actually delivers) to bool.
func cfgBool(v any) (bool, bool) {
	switch b := v.(type) {
	case bool:
		return b, true
	case string:
		if pb, err := strconv.ParseBool(strings.TrimSpace(b)); err == nil {
			return pb, true
		}
		return false, false
	default:
		return false, false
	}
}
