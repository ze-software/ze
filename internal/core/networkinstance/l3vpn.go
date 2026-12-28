// Design: docs/architecture/cli/command-namespacing.md -- network instance L3VPN parameters
// RFC: standards/rfc/short/rfc4364.md -- Route Distinguisher and Route Target policies
// Related: config.go -- ParseMap and network instance map layout

package networkinstance

import (
	"fmt"
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// RouteDistinguisherLeaf holds the RFC 4364 RD string on a network instance.
	RouteDistinguisherLeaf = "route-distinguisher"
	// RouteTargetContainer holds the import, export, both, and allow-ce RT lists.
	RouteTargetContainer = "route-target"
	// RouteTargetImportLeaf lists Route Targets imported into the instance.
	RouteTargetImportLeaf = "import"
	// RouteTargetExportLeaf lists Route Targets attached to exported VPN routes.
	RouteTargetExportLeaf = "export"
	// RouteTargetBothLeaf is the ephemeral shorthand expanded into import and export.
	RouteTargetBothLeaf = "both"
	// RouteTargetAllowCELeaf lists CE Route Targets preserved on VPN export.
	RouteTargetAllowCELeaf = "allow-ce"
)

// RouteTargetPolicy holds the canonical parsed RFC 4360 / RFC 5668 Route Target
// policy configured for one network instance.
type RouteTargetPolicy struct {
	Import      []string
	Export      []string
	AllowCE     []string
	ImportWire  []attribute.ExtendedCommunity
	ExportWire  []attribute.ExtendedCommunity
	AllowCEWire []attribute.ExtendedCommunity
}

// HasAny reports whether any Route Target policy list is non-empty.
func (p RouteTargetPolicy) HasAny() bool {
	if len(p.Import) > 0 {
		return true
	}
	if len(p.Export) > 0 {
		return true
	}
	return len(p.AllowCE) > 0
}

// InstanceL3VPN captures the optional L3VPN PE configuration of a named network
// instance parsed from the `network` configuration section.
type InstanceL3VPN struct {
	Name               string
	RouteDistinguisher string
	HasRD              bool
	RD                 nlri.RouteDistinguisher
	RouteTargets       RouteTargetPolicy
}

// Configured reports whether the instance carries an RD or any Route Target policy.
func (c InstanceL3VPN) Configured() bool {
	if c.HasRD {
		return true
	}
	return c.RouteTargets.HasAny()
}

// ExportEnabled reports whether VPN export is enabled for this instance.
func (c InstanceL3VPN) ExportEnabled() bool {
	if !c.HasRD {
		return false
	}
	return len(c.RouteTargets.Export) > 0
}

// ParseL3VPNMap reads optional L3VPN PE settings across all named network
// instances in Tree.ToPluginMap form, keyed by canonical instance name.
// It validates Route Distinguisher syntax, Route Target syntax, `export` RD
// prerequisites, and Route Distinguisher uniqueness across instances.
func ParseL3VPNMap(root map[string]any) (map[string]InstanceL3VPN, error) {
	network, err := childMap(root, ConfigRoot, ConfigRoot)
	if err != nil {
		return nil, err
	}
	entries, err := childMap(network, InstanceListKey, ConfigRoot+" "+InstanceListKey)
	if err != nil {
		return nil, err
	}

	out := make(map[string]InstanceL3VPN)
	seenRDs := make(map[nlri.RouteDistinguisher]string)
	for _, storageKey := range slices.Sorted(maps.Keys(entries)) {
		entry, ok := entries[storageKey].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("network instance %q config: expected object, got %T", storageKey, entries[storageKey])
		}
		name, err := configvalue.EntryKey(storageKey, entry)
		if err != nil {
			return nil, fmt.Errorf("network instance: %w", err)
		}
		cfg, err := ParseInstanceL3VPN(name, entry)
		if err != nil {
			return nil, err
		}
		if cfg.HasRD {
			if prev, dup := seenRDs[cfg.RD]; dup {
				return nil, duplicateRDRefusal(name, prev, cfg.RouteDistinguisher)
			}
			seenRDs[cfg.RD] = name
		}
		if cfg.Configured() {
			out[name] = cfg
		}
	}
	return out, nil
}

// ParseInstanceL3VPN parses and validates the optional `route-distinguisher`
// and `route-target` fields inside one instance entry map.
func ParseInstanceL3VPN(name string, entry map[string]any) (InstanceL3VPN, error) {
	cfg := InstanceL3VPN{Name: name}
	if err := ValidateName(name); err != nil {
		return InstanceL3VPN{}, err
	}

	if rawRD, present := entry[RouteDistinguisherLeaf]; present {
		rdStr, ok := rawRD.(string)
		if !ok {
			return InstanceL3VPN{}, invalidRDRefusal(name, "", fmt.Errorf("expected string, got %T", rawRD))
		}
		if rdStr != "" {
			rd, err := nlri.ParseRDString(rdStr)
			if err != nil {
				return InstanceL3VPN{}, invalidRDRefusal(name, rdStr, err)
			}
			cfg.HasRD = true
			cfg.RD = rd
			cfg.RouteDistinguisher = rd.String()
		}
	}

	rtRaw, present := entry[RouteTargetContainer]
	if present {
		rtMap, ok := rtRaw.(map[string]any)
		if !ok {
			return InstanceL3VPN{}, fmt.Errorf("%s route-target: expected object, got %T", instanceSubject(name), rtRaw)
		}
		policy, err := parseRouteTargetPolicy(name, rtMap)
		if err != nil {
			return InstanceL3VPN{}, err
		}
		cfg.RouteTargets = policy
	}

	if len(cfg.RouteTargets.Export) > 0 {
		if !cfg.HasRD {
			return InstanceL3VPN{}, exportWithoutRDRefusal(name)
		}
	}
	return cfg, nil
}

func parseRouteTargetPolicy(instanceName string, rtMap map[string]any) (RouteTargetPolicy, error) {
	var policy RouteTargetPolicy
	var importWire, exportWire, allowWire []attribute.ExtendedCommunity
	var err error

	policy.Import, importWire, err = parseRouteTargetList(instanceName, RouteTargetImportLeaf, rtMap[RouteTargetImportLeaf])
	if err != nil {
		return RouteTargetPolicy{}, err
	}
	policy.Export, exportWire, err = parseRouteTargetList(instanceName, RouteTargetExportLeaf, rtMap[RouteTargetExportLeaf])
	if err != nil {
		return RouteTargetPolicy{}, err
	}
	policy.AllowCE, allowWire, err = parseRouteTargetList(instanceName, RouteTargetAllowCELeaf, rtMap[RouteTargetAllowCELeaf])
	if err != nil {
		return RouteTargetPolicy{}, err
	}

	// Defense in depth: if an un-expanded `both` list reaches a consumer map,
	// fold it identically into import and export using 8-octet deduplication.
	bothText, bothWire, err := parseRouteTargetList(instanceName, RouteTargetBothLeaf, rtMap[RouteTargetBothLeaf])
	if err != nil {
		return RouteTargetPolicy{}, err
	}
	policy.Import, importWire = mergeRouteTargetLists(policy.Import, importWire, bothText, bothWire)
	policy.Export, exportWire = mergeRouteTargetLists(policy.Export, exportWire, bothText, bothWire)

	policy.ImportWire = importWire
	policy.ExportWire = exportWire
	policy.AllowCEWire = allowWire
	return policy, nil
}

func parseRouteTargetList(instanceName, leaf string, raw any) ([]string, []attribute.ExtendedCommunity, error) {
	values := configvalue.LeafList(raw)
	if len(values) == 0 {
		return nil, nil, nil
	}
	seen := make(map[attribute.ExtendedCommunity]struct{}, len(values))
	texts := make([]string, 0, len(values))
	wires := make([]attribute.ExtendedCommunity, 0, len(values))
	for _, value := range values {
		ec, err := attribute.ParseRouteTarget(value)
		if err != nil {
			return nil, nil, invalidRTRefusal(instanceName, leaf, value, err)
		}
		if _, dup := seen[ec]; dup {
			continue
		}
		seen[ec] = struct{}{}
		canonical, err := attribute.FormatRouteTarget(ec)
		if err != nil {
			return nil, nil, invalidRTRefusal(instanceName, leaf, value, err)
		}
		texts = append(texts, canonical)
		wires = append(wires, ec)
	}
	return texts, wires, nil
}

func mergeRouteTargetLists(baseText []string, baseWire []attribute.ExtendedCommunity, addText []string, addWire []attribute.ExtendedCommunity) ([]string, []attribute.ExtendedCommunity) {
	if len(addWire) == 0 {
		return baseText, baseWire
	}
	seen := make(map[attribute.ExtendedCommunity]struct{}, len(baseWire)+len(addWire))
	texts := make([]string, 0, len(baseText)+len(addText))
	wires := make([]attribute.ExtendedCommunity, 0, len(baseWire)+len(addWire))
	for i, ec := range baseWire {
		if _, dup := seen[ec]; dup {
			continue
		}
		seen[ec] = struct{}{}
		texts = append(texts, baseText[i])
		wires = append(wires, ec)
	}
	for i, ec := range addWire {
		if _, dup := seen[ec]; dup {
			continue
		}
		seen[ec] = struct{}{}
		texts = append(texts, addText[i])
		wires = append(wires, ec)
	}
	return texts, wires
}

func invalidRDRefusal(name, raw string, cause error) error {
	var problem, why, fix textbuf.Buffer
	problem.Str(instanceSubject(name)).Str(": invalid route-distinguisher")
	if raw != "" {
		problem.Byte(' ').Str(raw)
	}
	problem.Str(": ").Err(cause)
	why.Str("RFC 4364 requires a Type 0 (<asn16>:<u32>), Type 1 (<ipv4>:<u16>), or Type 2 (<asn32|asdot>:<u16>) Route Distinguisher")
	fix.Str("set network instance ").Str(name).Str(" route-distinguisher 65000:1")
	return opererr.New(problem.String(), why.String(), fix.String())
}

func invalidRTRefusal(name, leaf, raw string, cause error) error {
	var problem, why, fix textbuf.Buffer
	problem.Str(instanceSubject(name)).Str(": invalid route-target ").Str(leaf).Str(" ").Str(raw).Str(": ").Err(cause)
	why.Str("RFC 4360 and RFC 5668 require a transitive Route Target written as <asn>:<n>, <asdot>:<n>, or <ipv4>:<n>")
	fix.Str("set network instance ").Str(name).Str(" route-target ").Str(leaf).Str(" 65000:1")
	return opererr.New(problem.String(), why.String(), fix.String())
}

func exportWithoutRDRefusal(name string) error {
	var problem, why, fix textbuf.Buffer
	problem.Str(instanceSubject(name)).Str(": route-target export requires a route-distinguisher")
	why.Str("RFC 4364 requires each PE VRF originating VPN routes to prepend an 8-octet Route Distinguisher")
	fix.Str("set network instance ").Str(name).Str(" route-distinguisher 65000:1")
	return opererr.New(problem.String(), why.String(), fix.String())
}

func duplicateRDRefusal(name, other, rd string) error {
	var problem, why, fix textbuf.Buffer
	problem.Str(instanceSubject(name)).Str(": duplicate route-distinguisher ").Str(rd).Str(" already assigned to network instance ").Str(other)
	why.Str("RFC 4364 requires distinct Route Distinguishers across VRFs on the same PE so identical customer prefixes remain unambiguous")
	fix.Str("set network instance ").Str(name).Str(" route-distinguisher <unique-rd>")
	return opererr.New(problem.String(), why.String(), fix.String())
}
