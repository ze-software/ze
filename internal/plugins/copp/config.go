// Design: docs/architecture/traffic/cp-survival-2-copp-port179.md -- config parsing

package copp

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	policycomp "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	defaultPort       = 179
	trustedSourceLeaf = "control-plane-protection bgp trusted-source"
)

// policyLookupFromSections decodes the delivered policy section from one
// transaction's sections. An absent policy section returns an undelivered
// Lookup{} so @group references fail closed; a delivered "{}" returns an empty
// delivered lookup so unknown groups report unknown-group errors.
func policyLookupFromSections(sections []sdk.ConfigSection) (policygroup.Lookup, error) {
	for _, section := range sections {
		if section.Root != policycomp.RootName {
			continue
		}
		if strings.TrimSpace(section.Data) == "" {
			return policygroup.FromSection(map[string]any{}), nil
		}
		var root map[string]any
		if err := json.Unmarshal([]byte(section.Data), &root); err != nil {
			return policygroup.Lookup{}, fmt.Errorf("copp: unmarshal policy config: %w", err)
		}
		if root == nil {
			return policygroup.Lookup{}, errors.New("copp: policy section: null is not an object")
		}
		inner, present := root[policycomp.RootName]
		if !present {
			if len(root) == 0 {
				return policygroup.FromSection(map[string]any{}), nil
			}
			return policygroup.Lookup{}, fmt.Errorf("copp: policy section: delivered object has no policy key (%d other keys)", len(root))
		}
		policyMap, ok := inner.(map[string]any)
		if !ok {
			return policygroup.Lookup{}, fmt.Errorf("copp: policy section: policy value holds %T, not an object", inner)
		}
		return policygroup.FromSection(policyMap), nil
	}
	return policygroup.Lookup{}, nil
}

// parseCoppSections parses the control-plane-protection body coppData and
// attaches the BGP neighbor sources read from the `bgp` section of the same
// delivery, resolving policy address-group references against the delivered
// `policy` section regardless of section order.
//
// A delivery with no bgp section names no neighbor: the configuration holds
// no bgp root. A bgp section that does not parse refuses the policy, because
// a set built from part of it would drop a configured neighbor's SYN.
//
// RFC 7454 Section 4: the ACL discards traffic to port 179 "sourced from an
// address not known or permitted to become a BGP neighbor".
func parseCoppSections(sections []sdk.ConfigSection, coppData string) (coppPolicy, bool, error) {
	groups, err := policyLookupFromSections(sections)
	if err != nil {
		return coppPolicy{}, false, err
	}
	return parseCoppSectionsWithLookup(sections, coppData, groups)
}

// parseCoppSectionsWithLookup parses coppData and any delivered bgp section
// using an explicit candidate policy lookup. Callers holding a full config tree
// (buildCoppTablesFromTree, expectedTable) supply the tree's policy lookup so
// an absent policy block reports unknown-group errors rather than missing
// delivery.
func parseCoppSectionsWithLookup(sections []sdk.ConfigSection, coppData string, groups policygroup.Lookup) (coppPolicy, bool, error) {
	policy, found, err := parseCoppConfigWithLookup(coppData, groups)
	if err != nil {
		return coppPolicy{}, false, err
	}
	if !found {
		return coppPolicy{}, false, nil
	}
	byInstance := make(map[string]instanceNeighbors)
	for _, section := range sections {
		switch section.Root {
		case bgpConfigRoot:
			neighbors, err := parseNeighborSources(section.Data, groups)
			if err != nil {
				return coppPolicy{}, false, err
			}
			policy.Neighbors = neighbors
		case instanceBGPConfigRoot:
			inst, present, err := parseInstanceNeighborSources(section, groups)
			if err != nil {
				return coppPolicy{}, false, err
			}
			if !present {
				delete(byInstance, section.NetworkInstance)
				continue
			}
			byInstance[inst.Instance] = inst
		}
	}
	if len(byInstance) > 0 {
		instList := make([]instanceNeighbors, 0, len(byInstance))
		for _, inst := range byInstance {
			instList = append(instList, inst)
		}
		slices.SortFunc(instList, func(a, b instanceNeighbors) int {
			return cmp.Compare(a.Instance, b.Instance)
		})
		policy.InstanceNeighbors = instList
	}
	return policy, true, nil
}

// parseInstanceNeighborSources reads BGP neighbor sources from one
// network/instance/*/bgp config section (wrapped as
// {"network":{"instance":{"<name>":{"bgp":{...}}}}}). An empty body ("", "{}")
// indicates the instance's BGP block was removed and answers present=false.
func parseInstanceNeighborSources(section sdk.ConfigSection, groups policygroup.Lookup) (instanceNeighbors, bool, error) {
	inst := section.NetworkInstance
	if inst == "" {
		return instanceNeighbors{}, false, errors.New("copp: network/instance/*/bgp section names no network instance")
	}
	if strings.TrimSpace(section.Data) == "" {
		return instanceNeighbors{}, false, nil
	}
	var tree map[string]any
	if err := json.Unmarshal([]byte(section.Data), &tree); err != nil {
		return instanceNeighbors{}, false, fmt.Errorf("copp: unmarshal network instance %s bgp config: %w", inst, err)
	}
	body := instanceBGPBody(tree, inst)
	// refuse-by-default: guards parseCoppSectionsWithLookup -- a removed instance bgp block arrives as {} and configures no neighbor
	if body == nil {
		return instanceNeighbors{}, false, nil
	}
	neighbors, err := config.BGPNeighborSources(body, groups)
	if err != nil {
		return instanceNeighbors{}, false, fmt.Errorf("copp: network instance %s bgp neighbors: %w", inst, err)
	}
	return instanceNeighbors{
		Instance:  inst,
		Device:    inst,
		Neighbors: neighbors,
	}, true, nil
}

// instanceBGPBody extracts the bgp map for instance from a wrapped
// network/instance/*/bgp section payload.
func instanceBGPBody(tree map[string]any, instance string) map[string]any {
	netSection := configvalue.Section(networkinstance.ConfigRoot, tree)
	if netSection == nil {
		return nil
	}
	for _, entry := range configvalue.ListEntries(netSection[networkinstance.InstanceListKey]) {
		if entry.Key != instance {
			continue
		}
		return configvalue.Section(bgpConfigRoot, entry.Fields)
	}
	return nil
}

// parseNeighborSources reads the neighbor sources from one bgp section body,
// in the wrapped shape the SDK delivers ({"bgp": {...}}). A body without the
// bgp key is the root removed, delivered as {}, and names no neighbor.
func parseNeighborSources(bgpData string, groups policygroup.Lookup) ([]netip.Prefix, error) {
	var tree map[string]any
	if err := json.Unmarshal([]byte(bgpData), &tree); err != nil {
		return nil, fmt.Errorf("copp: unmarshal bgp config: %w", err)
	}
	body, ok := tree[bgpConfigRoot].(map[string]any)
	// refuse-by-default: guards parseCoppSections -- a removed bgp root arrives as {} and configures no neighbor
	if !ok {
		return nil, nil
	}
	neighbors, err := config.BGPNeighborSources(body, groups)
	if err != nil {
		return nil, fmt.Errorf("copp: bgp neighbors: %w", err)
	}
	return neighbors, nil
}

func parseCoppConfig(jsonData string) (coppPolicy, bool, error) {
	return parseCoppConfigWithLookup(jsonData, policygroup.Lookup{})
}

func parseCoppConfigWithLookup(jsonData string, groups policygroup.Lookup) (coppPolicy, bool, error) {
	var tree map[string]any
	if err := json.Unmarshal([]byte(jsonData), &tree); err != nil {
		return coppPolicy{}, false, fmt.Errorf("unmarshal copp config: %w", err)
	}

	cppTree, ok := tree["control-plane-protection"].(map[string]any)
	if !ok {
		return coppPolicy{}, false, nil
	}

	bgpTree, ok := cppTree["bgp"].(map[string]any)
	if !ok {
		return coppPolicy{}, false, nil
	}

	var policy coppPolicy
	rateLimit, limited, err := parseRateLimit(bgpTree)
	if err != nil {
		return coppPolicy{}, false, err
	}
	if limited {
		policy.RateLimit = &rateLimit
	}

	ports, err := parsePorts(bgpTree)
	if err != nil {
		return coppPolicy{}, false, err
	}
	policy.ProtectedPorts = ports
	if len(policy.ProtectedPorts) == 0 {
		policy.ProtectedPorts = []uint16{defaultPort}
	}

	trusted, err := parseTrustedSources(bgpTree, groups)
	if err != nil {
		return coppPolicy{}, false, err
	}
	policy.TrustedSources = trusted

	return policy, true, nil
}

// parseRateLimit reads the `rate`, `burst` and `over-limit-policy` leaves. A
// container with no `rate` answers nil: the operator asked for the ACL alone.
//
// RFC 7454 Section 4: "In addition to strict filtering, rate-limiting MAY be
// configured for accepted BGP traffic."
//
// `over-limit-policy` defaults to drop. A limit whose over-limit packets are
// accepted stops nothing, so the setting that limits is the one an operator
// gets without writing it; `accept` stays available to observe load first.
//
// limited is false when the container holds no `rate`; the caller then
// builds the ACL with no limiter term.
func parseRateLimit(bgpTree map[string]any) (rateLimit coppRateLimit, limited bool, err error) {
	overPolicy := overPolicyDrop
	if op, ok := bgpTree["over-limit-policy"].(string); ok {
		switch op {
		case overPolicyDrop, overPolicyAccept:
			overPolicy = op
		default:
			return coppRateLimit{}, false, fmt.Errorf("copp: over-limit-policy: invalid value %q (want drop|accept)", op)
		}
	}

	burstStr, hasBurst := bgpTree["burst"].(string)
	rateStr, hasRate := bgpTree["rate"].(string)
	if !hasRate {
		if hasBurst {
			return coppRateLimit{}, false, errBurstWithoutRate
		}
		return coppRateLimit{}, false, nil
	}

	lim, err := firewall.ParseRateSpec(rateStr)
	if err != nil {
		return coppRateLimit{}, false, fmt.Errorf("copp: rate: %w", err)
	}
	rateLimit = coppRateLimit{
		Rate:       lim.Rate,
		RateUnit:   lim.Unit,
		Dimension:  lim.Dimension,
		OverPolicy: overPolicy,
	}
	if hasBurst {
		b, err := strconv.ParseUint(burstStr, 10, 32)
		if err != nil {
			return coppRateLimit{}, false, fmt.Errorf("copp: burst: invalid value %q: %w", burstStr, err)
		}
		rateLimit.Burst = uint32(b)
	}
	return rateLimit, true, nil
}

var errBurstWithoutRate = errors.New("copp: control-plane-protection bgp sets burst but no rate; " +
	"a burst sizes the rate limit, so it needs one. " +
	"Set the rate, or delete the burst: set control-plane-protection bgp rate 100/second")

func parsePorts(bgpTree map[string]any) ([]uint16, error) {
	var ports []uint16

	parseOne := func(v string) error {
		p, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			return fmt.Errorf("copp: protected-port: invalid value %q: %w", v, err)
		}
		if err := firewall.ValidatePort(uint16(p)); err != nil {
			return fmt.Errorf("copp: protected-port: %w", err)
		}
		ports = append(ports, uint16(p))
		return nil
	}

	if v, ok := bgpTree["protected-port"].(string); ok {
		if err := parseOne(v); err != nil {
			return nil, err
		}
	}
	if list, ok := bgpTree["protected-port"].([]any); ok {
		for _, item := range list {
			if s, ok := item.(string); ok {
				if err := parseOne(s); err != nil {
					return nil, err
				}
			}
		}
	}

	return ports, nil
}

func parseTrustedSources(bgpTree map[string]any, groups policygroup.Lookup) ([]netip.Prefix, error) {
	raw, present := bgpTree["trusted-source"]
	// refuse-by-default: guards parseCoppConfigWithLookup -- trusted-source is an optional leaf-list; omitting it installs no trusted-source terms.
	if !present {
		return nil, nil
	}
	members, err := extractTrustedSourceMembers(raw)
	if err != nil {
		return nil, err
	}
	resolved, err := policygroup.ResolveStatic(trustedSourceLeaf, members, groups)
	if err != nil {
		return nil, err
	}
	// Preserve written contribution order while deduplicating identical
	// prefixes (including complemented prefixes from invert yes) so every
	// generated trusted-<prefix> term name stays unique. Explicit nobody
	// (LiteralNone, NobodyGroups, EmptyComplements) contributes zero terms
	// while preserving independent neighbor rules.
	seen := make(map[netip.Prefix]bool, len(resolved.IPv4)+len(resolved.IPv6))
	var prefixes []netip.Prefix
	appendUnique := func(list []netip.Prefix) {
		for _, p := range list {
			if seen[p] {
				continue
			}
			seen[p] = true
			prefixes = append(prefixes, p)
		}
	}
	for i := range resolved.Values {
		appendUnique(resolved.Values[i].IPv4)
		appendUnique(resolved.Values[i].IPv6)
	}
	return prefixes, nil
}

func extractTrustedSourceMembers(raw any) ([]string, error) {
	switch v := raw.(type) {
	case string:
		return []string{v}, nil
	case []string:
		return v, nil
	case []any:
		members := make([]string, len(v))
		for i, item := range v {
			text, ok := item.(string)
			if !ok {
				return nil, invalidTrustedSourceTypeError()
			}
			members[i] = text
		}
		return members, nil
	default:
		return nil, invalidTrustedSourceTypeError()
	}
}

func invalidTrustedSourceTypeError() error {
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str(trustedSourceLeaf).Str(" has invalid address members").String(),
		"Every trusted-source member must be an IPv4 or IPv6 address or prefix, @group, or none.",
		tb.Reset().Str("delete ").Str(trustedSourceLeaf).Str(", then set ").Str(trustedSourceLeaf).Str(" <prefix>").String(),
	)
}
