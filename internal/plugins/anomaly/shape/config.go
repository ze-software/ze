// Design: docs/architecture/anomaly/anomaly-2-shape.md -- shadow-first anomaly responder config
// Related: register.go -- section delivery, scoped startup validation, and transaction lifecycle

package shape

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	Name = "anomaly-shape"
	// configRoot is the nested YANG config path this plugin owns (anomaly/shape).
	// The plugin augments the shared `anomaly` container with `shape`, so the
	// delivered section is wrapped as {"anomaly":{"shape":{...}}}. This must match
	// the augment target in yang/ze-anomaly-shape-conf.yang and the
	// ConfigRoots/WantsConfig entries.
	configRoot = "anomaly/shape"

	allowlistLeaf = "anomaly shape allowlist"

	// ModeShadow logs the would-be action and installs nothing (the default).
	ModeShadow = "shadow"
	// ModeArmed installs live per-entity firewall actions.
	ModeArmed = "armed"

	// ActionLimit rate-limits an armed source (the surgical default).
	ActionLimit = "limit"
	// ActionDrop drops an armed source (the fallback).
	ActionDrop = "drop"
)

type Config struct {
	Mode           string         `json:"mode"`             // shadow (default) | armed
	Action         string         `json:"action"`           // limit (default) | drop
	LimitRate      uint64         `json:"limit-rate"`       // rate for the Limit action
	LimitUnit      string         `json:"limit-unit"`       // second | minute | hour | day
	LimitBurst     uint32         `json:"limit-burst"`      // burst allowance
	AutoRevertTTL  int            `json:"auto-revert-ttl"`  // seconds; safety ceiling from last signal
	BlastRadiusCap int            `json:"blast-radius-cap"` // max concurrently-armed live actions
	KillSwitch     bool           `json:"kill-switch"`      // revert all + force shadow
	Allowlist      []netip.Prefix `json:"allowlist"`        // protected sources never armed
}

func DefaultConfig() *Config {
	return &Config{
		Mode:           ModeShadow,
		Action:         ActionLimit,
		LimitRate:      1000,
		LimitUnit:      "second",
		LimitBurst:     0,
		AutoRevertTTL:  300,
		BlastRadiusCap: 16,
		KillSwitch:     false,
	}
}

// ParseConfig parses a single delivered anomaly/shape JSON section without
// policy group definitions. Literal prefixes, bare hosts, and none resolve
// normally; @group references fail closed because no policy section was
// delivered.
func ParseConfig(data string) (*Config, error) {
	return ParseConfigWithGroups(data, policygroup.Lookup{})
}

// ParseConfigWithGroups parses a delivered anomaly/shape JSON section using
// groups to resolve @group allowlist references.
func ParseConfigWithGroups(data string, groups policygroup.Lookup) (*Config, error) {
	cfg := DefaultConfig()
	if strings.TrimSpace(data) == "" {
		return cfg, nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return nil, fmt.Errorf("unmarshal: %w", err)
	}
	// Section is wrapped by ExtractConfigSubtree as {"anomaly":{"shape":{...}}}.
	m := configvalue.Section(configRoot, root)
	if m == nil {
		return cfg, nil
	}
	return parseShapeMap(m, groups)
}

// parseShapeSections reads the complete candidate delivery (anomaly/shape and
// policy) in either order. present is false when the delivery carries no
// anomaly/shape section at all (such as a policy-only config). A delivered
// empty object "{}" for anomaly/shape represents root deletion and returns
// (nil, true, nil) so active state is cleared.
func parseShapeSections(sections []sdk.ConfigSection) (*Config, bool, error) {
	var shapeRoot map[string]any
	var groups policygroup.Lookup
	var present bool

	for _, s := range sections {
		if s.Root != configRoot && s.Root != policy.RootName {
			continue
		}
		var root map[string]any
		if strings.TrimSpace(s.Data) != "" {
			if err := json.Unmarshal([]byte(s.Data), &root); err != nil {
				return nil, true, fmt.Errorf("anomaly-shape: decode %s: %w", s.Root, err)
			}
		}
		if s.Root == configRoot {
			shapeRoot = root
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
	m := configvalue.Section(configRoot, shapeRoot)
	if m == nil {
		return nil, true, nil
	}
	cfg, err := parseShapeMap(m, groups)
	if err != nil {
		return nil, true, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, true, fmt.Errorf("anomaly-shape config: %w", err)
	}
	return cfg, true, nil
}

// Shared anomaly-shape configuration and status field names.
const (
	fieldMode       = "mode"
	fieldAction     = "action"
	fieldKillSwitch = "kill-switch"
)

func parseShapeMap(m map[string]any, groups policygroup.Lookup) (*Config, error) {
	cfg := DefaultConfig()
	if v, ok := m[fieldMode].(string); ok {
		cfg.Mode = v
	}
	if v, ok := m[fieldAction].(string); ok {
		cfg.Action = v
	}
	if n, ok := toUint64(m["limit-rate"]); ok {
		cfg.LimitRate = n
	}
	if v, ok := m["limit-unit"].(string); ok {
		cfg.LimitUnit = v
	}
	if n, ok := toUint64(m["limit-burst"]); ok {
		cfg.LimitBurst = uint32(n)
	}
	if n, ok := toInt(m["auto-revert-ttl"]); ok {
		cfg.AutoRevertTTL = n
	}
	if n, ok := toInt(m["blast-radius-cap"]); ok {
		cfg.BlastRadiusCap = n
	}
	if b, ok := cfgBool(m[fieldKillSwitch]); ok {
		cfg.KillSwitch = b
	}
	if raw, hasAllowlist := m["allowlist"]; hasAllowlist && raw != nil {
		members, err := allowlistMembers(raw)
		if err != nil {
			return nil, err
		}
		prefixes, err := resolveAllowlist(members, groups)
		if err != nil {
			return nil, err
		}
		cfg.Allowlist = prefixes
	}
	return cfg, nil
}

// allowlistMembers extracts raw allowlist tokens without silently dropping
// empty or non-string entries. Tree.ToMap collapses a one-member leaf-list to a
// bare string, so string, []string, and []any are all read.
func allowlistMembers(raw any) ([]string, error) {
	switch v := raw.(type) {
	case string:
		if v == "" {
			return []string{""}, nil
		}
		return []string{v}, nil
	case []string:
		out := make([]string, len(v))
		copy(out, v)
		return out, nil
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			s, ok := item.(string)
			if !ok {
				var tb textbuf.Buffer
				return nil, opererr.New(
					tb.Str(allowlistLeaf).Str(" contains a non-string member").String(),
					"Every allowlist entry must be a prefix, bare host address, @group, or none.",
					"delete "+allowlistLeaf,
				)
			}
			out = append(out, s)
		}
		return out, nil
	default:
		var tb textbuf.Buffer
		return nil, opererr.New(
			tb.Str(allowlistLeaf).Str(" has an invalid value").String(),
			"Every allowlist entry must be a prefix, bare host address, @group, or none.",
			"delete "+allowlistLeaf,
		)
	}
}

// resolveAllowlist expands the complete allowlist token set together via
// policygroup.ResolveStatic, collapsing exact duplicate prefixes while keeping
// written order. Explicit nobody (none, @quarantine) and empty complements
// resolve to nil (protects no source).
func resolveAllowlist(members []string, groups policygroup.Lookup) ([]netip.Prefix, error) {
	res, err := policygroup.ResolveStatic(allowlistLeaf, members, groups)
	if err != nil {
		return nil, err
	}
	total := len(res.IPv4) + len(res.IPv6)
	if total == 0 {
		return nil, nil
	}
	seen := make(map[netip.Prefix]bool, total)
	out := make([]netip.Prefix, 0, total)
	for i := range res.Values {
		for _, p := range res.Values[i].IPv4 {
			if seen[p] {
				continue
			}
			seen[p] = true
			out = append(out, p)
		}
		for _, p := range res.Values[i].IPv6 {
			if seen[p] {
				continue
			}
			seen[p] = true
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// validateShapeTree is the scoped original-tree validator for anomaly/shape.
// Shared member, host-bit, unknown-name, empty-only-list, and broken-definition
// failures are deferred to the whole-tree reference walk (referenceFailures) so
// startup exclusion excludes invalid policy/address-group[*] definitions first
// and preserves ExcludedBlock.LeftOut cause propagation. Live-source groups and
// shape-specific validation errors are enforced here under the anomaly/shape
// block scope.
func validateShapeTree(tree *config.Tree) error {
	if tree == nil {
		return nil
	}
	anomalyTree := tree.GetContainer("anomaly")
	if anomalyTree == nil {
		return nil
	}
	if anomalyTree.IsInactive() {
		return nil
	}
	shapeTree := anomalyTree.GetContainer("shape")
	if shapeTree == nil {
		return nil
	}
	if shapeTree.IsInactive() {
		return nil
	}
	shapeMap := shapeTree.ToPluginMap()
	lookup := policy.LookupFromPolicyTree(tree.GetContainer(policy.RootName))
	if raw, hasAllowlist := shapeMap["allowlist"]; hasAllowlist && raw != nil {
		members, err := allowlistMembers(raw)
		if err != nil {
			return err
		}
		// refuse-by-default: guards policy.DeferAddressValidationToReferenceWalk -- member, reference, and definition errors belong to the reference walk so LeftOut cause propagation runs first.
		if policy.DeferAddressValidationToReferenceWalk(allowlistLeaf, members, lookup, false) {
			return nil
		}
	}
	cfg, err := parseShapeMap(shapeMap, lookup)
	if err != nil {
		return err
	}
	return cfg.Validate()
}

func (c *Config) Validate() error {
	switch c.Mode {
	case ModeShadow, ModeArmed:
	default:
		return fmt.Errorf("mode %q must be shadow or armed", c.Mode)
	}
	switch c.Action {
	case ActionLimit, ActionDrop:
	default:
		return fmt.Errorf("action %q must be limit or drop", c.Action)
	}
	// The unit reaches the backends as a firewall.Limit, so the firewall's
	// rate-unit table is the one declaration of what a unit can be.
	if _, known := firewall.RateUnitSeconds(c.LimitUnit); !known {
		return fmt.Errorf("limit-unit %q must be one of %s", c.LimitUnit, strings.Join(firewall.RateUnitNames(), ", "))
	}
	if c.Action == ActionLimit && c.LimitRate < 1 {
		return fmt.Errorf("limit-rate must be >= 1 for the limit action")
	}
	if c.AutoRevertTTL < 5 {
		return fmt.Errorf("auto-revert-ttl %d out of range [5, 3600]", c.AutoRevertTTL)
	}
	if c.AutoRevertTTL > 3600 {
		return fmt.Errorf("auto-revert-ttl %d out of range [5, 3600]", c.AutoRevertTTL)
	}
	if c.BlastRadiusCap < 1 {
		return fmt.Errorf("blast-radius-cap %d out of range [1, 1024]", c.BlastRadiusCap)
	}
	if c.BlastRadiusCap > 1024 {
		return fmt.Errorf("blast-radius-cap %d out of range [1, 1024]", c.BlastRadiusCap)
	}
	return nil
}

// The config framework delivers YANG leaf values as JSON strings (e.g. "16",
// "true"), so every scalar coercion accepts a string form alongside the native
// JSON type -- matching the rest of ze's plugin config parsers. Without the
// string case, every leaf silently falls back to its default (which for
// `kill-switch` would ignore an operator's emergency revert request).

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

func toUint64(v any) (uint64, bool) {
	switch n := v.(type) {
	case float64:
		if n < 0 {
			return 0, false
		}
		return uint64(n), true
	case int:
		if n < 0 {
			return 0, false
		}
		return uint64(n), true
	case int64:
		if n < 0 {
			return 0, false
		}
		return uint64(n), true
	case string:
		if u, err := strconv.ParseUint(strings.TrimSpace(n), 10, 64); err == nil {
			return u, true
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
