// Design: docs/architecture/wire/ospf.md -- OSPF Segment Routing config resolve.
// The `segment-routing` container resolves into an sr.SRConfig for one address
// family; the IPv4 block sits at the ospf top level and the IPv6 block under
// `address-family ipv6`. SR config is NOT stored in ospfConfig (whose by-value
// copy budget is fixed): it is parsed from the raw config sections and applied to
// the process-global srWire keyed by Router ID, which the RI/Extended TLV builders
// consult. Validation runs in the config verify/configure hooks.
// RFC: standards/rfc/short/rfc8665.md (§3 SRGB/SRLB/SRMS); standards/rfc/short/rfc8666.md (§4 shared caps)

package ospf

import (
	"encoding/json"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/plugins/ospf/sr"
)

// parseSegmentRouting resolves a `segment-routing` container into sr.SRConfig.
// It returns present=false when nothing is configured so an empty block is
// inert (AC-20).
func parseSegmentRouting(m map[string]any) (sr.SRConfig, bool, error) {
	if len(m) == 0 {
		return sr.SRConfig{}, false, nil
	}
	cfg := sr.SRConfig{Enabled: configBool(m["enabled"], false)}
	if g, ok := m["srgb"].(map[string]any); ok {
		if r, ok := parseLabelRange(g); ok {
			cfg.SRGB = append(cfg.SRGB, r)
		}
	}
	if b, ok := m["srlb"].(map[string]any); ok {
		if r, ok := parseLabelRange(b); ok {
			cfg.SRLB = append(cfg.SRLB, r)
		}
	}
	prefixEntries, err := keyedList("prefix-sid", m["prefix-sid"], false)
	if err != nil {
		return sr.SRConfig{}, false, err
	}
	for _, entry := range prefixEntries {
		if p, ok := parsePrefixSID(entry); ok {
			cfg.Prefixes = append(cfg.Prefixes, p)
		}
	}
	if v, ok := configUint8(m["srms-preference"]); ok {
		cfg.HasSRMS = true
		cfg.SRMSPreference = v
	}
	if !cfg.Enabled && len(cfg.SRGB) == 0 && len(cfg.SRLB) == 0 && len(cfg.Prefixes) == 0 {
		return sr.SRConfig{}, false, nil
	}
	return cfg, true, nil
}

// parseLabelRange resolves a `{ lower-bound; upper-bound }` container into a
// LabelRange (inclusive bounds; the FRR-style operator spelling).
func parseLabelRange(m map[string]any) (sr.LabelRange, bool) {
	lower, lok := configNumber(m["lower-bound"])
	upper, uok := configNumber(m["upper-bound"])
	if !lok || !uok || upper < lower {
		return sr.LabelRange{}, false
	}
	return sr.LabelRange{Base: uint32(lower), Size: uint32(upper-lower) + 1}, true
}

// parsePrefixSID resolves one `prefix-sid` list entry (keyed by prefix).
func parsePrefixSID(entry listEntry) (sr.PrefixSIDConfig, bool) {
	text := entry.key
	if s := configString(entry.data["prefix"]); s != "" {
		text = s
	}
	prefix, err := netip.ParsePrefix(text)
	if err != nil {
		return sr.PrefixSIDConfig{}, false
	}
	p := sr.PrefixSIDConfig{Prefix: prefix, NodeSID: configBool(entry.data["node-sid"], false)}
	if v, ok := configUint32(entry.data["index"]); ok {
		p.Index = v
	}
	p.NoPHP = configBool(entry.data["no-php"], false)
	p.ExplicitNull = configBool(entry.data["explicit-null"], false)
	return p, true
}

// extractSRConfigs pulls the IPv4 (top-level) and IPv6 (address-family) SR blocks
// from the raw config sections.
func extractSRConfigs(sections []configSection) (v4, v6 *sr.SRConfig, err error) {
	for _, s := range sections {
		if s.Root != Namespace || s.Data == "" {
			continue
		}
		var wrapper map[string]any
		if err := json.Unmarshal([]byte(s.Data), &wrapper); err != nil {
			return nil, nil, fmt.Errorf("ospf: invalid segment-routing config JSON: %w", err)
		}
		tree, _ := wrapper[Namespace].(map[string]any)
		if tree == nil {
			continue
		}
		if m, ok := tree["segment-routing"].(map[string]any); ok {
			r, present, err := parseSegmentRouting(m)
			if err != nil {
				return nil, nil, err
			}
			if present {
				v4 = &r
			}
		}
		if af, ok := tree["address-family"].(map[string]any); ok {
			for _, name := range []string{afNameIPv6, afNameIPv6Unicast} {
				sub, ok := af[name].(map[string]any)
				if !ok {
					continue
				}
				if m, ok := sub["segment-routing"].(map[string]any); ok {
					r, present, err := parseSegmentRouting(m)
					if err != nil {
						return nil, nil, err
					}
					if present {
						v6 = &r
					}
				}
			}
		}
	}
	return v4, v6, nil
}

// sharedSRConfig returns the block whose SRGB and SRLB both address families advertise
// (the RI capability TLVs are shared, RFC 8666 §4): the IPv4 block when it enables SR, else
// the IPv6 block when that one does. It returns nil when neither enables SR.
func sharedSRConfig(v4, v6 *sr.SRConfig) *sr.SRConfig {
	for _, block := range []*sr.SRConfig{v4, v6} {
		if block == nil {
			continue
		}
		if block.Enabled {
			return block
		}
	}
	return nil
}

// applySRConfig parses the SR blocks and populates srWire keyed by the router ID, with
// the block sharedSRConfig picks. When BOTH families enable SR the IPv6 block is
// ALSO stored as a per-AF override, so the IPv6 origination advertises its own IPv6
// node Prefix-SIDs rather than the (IPv4-only) shared block's. Removing SR from the
// config clears the store entry (AC-20).
func applySRConfig(sections []configSection, cfg ospfConfig) {
	v4, v6, err := extractSRConfigs(sections)
	if err != nil {
		logger().Warn("ospf segment-routing configuration could not be parsed during apply; run `ze config validate` and correct the ospf segment-routing section",
			"code", codeOSPFSegmentRoutingOverlap, "error", err)
		return
	}
	eff := sharedSRConfig(v4, v6)
	if eff == nil {
		srWire.set(cfg.RouterID, sr.SRConfig{})
		srMetrics.Load().updateFromConfig("ipv4", sr.SRConfig{}, 0)
		srMetrics.Load().updateFromConfig("ipv6", sr.SRConfig{}, 0)
		return
	}
	srWire.set(cfg.RouterID, *eff)
	// When the shared/effective config is the IPv4 block (both families configured SR),
	// keep the IPv6 block as its own override so its IPv6 Prefix-SIDs still originate.
	// Otherwise the IPv6 family reads the shared block, so CLEAR any override left over
	// from a prior dual-stack config: removing the IPv6 SR block while IPv4 SR stays
	// enabled must not keep originating the withdrawn IPv6 node Prefix-SID (the enabled
	// path of srWireStore.set does not touch v6caps).
	if eff == v4 && v6 != nil {
		srWire.setV6(cfg.RouterID, *v6)
	} else {
		srWire.setV6(cfg.RouterID, sr.SRConfig{})
	}
	adjInUse := len(srWire.adjList(cfg.RouterID))
	if v4 != nil {
		srMetrics.Load().updateFromConfig("ipv4", *v4, adjInUse)
	}
	if v6 != nil {
		srMetrics.Load().updateFromConfig("ipv6", *v6, adjInUse)
	} else if v4 != nil {
		// The RI capabilities are shared, so the IPv6 family reflects the same enable
		// state when only IPv4 configured SR (RFC 8666 §4).
		srMetrics.Load().updateFromConfig("ipv6", *v4, adjInUse)
	}
}

// validateSRConfig validates the SR blocks in the config sections (SRGB/SRLB
// Range Size > 0, non-overlap, label bounds, prefix-SID index within the SRGB of its
// block and, for an IPv6 block, within the SRGB this router advertises).
func validateSRConfig(sections []configSection) error {
	v4, v6, err := extractSRConfigs(sections)
	if err != nil {
		return err
	}
	for _, c := range []*sr.SRConfig{v4, v6} {
		if c == nil {
			continue
		}
		if err := c.Validate(nil); err != nil {
			return err
		}
	}
	return validateSharedSRGB(v4, v6)
}

// validateSharedSRGB refuses an IPv6 Prefix-SID index beyond the advertised SRGB, which is
// the IPv4 block's when both families enable SR, and one an IPv4 Prefix-SID already has.
// Every router maps the index through that SRGB, so the first names no label anywhere, and
// the second names one label for two prefixes.
func validateSharedSRGB(v4, v6 *sr.SRConfig) error {
	if v6 == nil {
		return nil
	}
	if !v6.Enabled {
		return nil
	}
	shared := sharedSRConfig(v4, v6)
	if shared == v6 {
		return nil // Validate judged the index against this block
	}
	advertised := sr.NewSRGB(shared.SRGB)
	taken := make(map[uint32]netip.Prefix, len(shared.Prefixes))
	for _, p := range shared.Prefixes {
		taken[p.Index] = p.Prefix
	}
	for _, p := range v6.Prefixes {
		if owner, used := taken[p.Index]; used {
			return fmt.Errorf("ospf address-family ipv6 segment-routing prefix-sid %s has index %d, which `ospf segment-routing` prefix-sid %s already uses: both address families advertise one srgb, so one label would name two prefixes; give one of them another index",
				p.Prefix, p.Index, owner)
		}
		if _, ok := advertised.Label(p.Index); !ok {
			return fmt.Errorf("ospf address-family ipv6 segment-routing prefix-sid %s has index %d, but both address families advertise the srgb of `ospf segment-routing`, which holds %d labels: use an index below %d, or widen that srgb",
				p.Prefix, p.Index, advertised.TotalSize(), advertised.TotalSize())
		}
	}
	return nil
}
