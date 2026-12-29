// Design: docs/architecture/config/syntax.md -- BGP administrative distance key resolution
// Related: dissemination_config.go -- peerSettingsFromTree shared peer and dynamic-group parser

package bgpconfig

import (
	"fmt"
	"strings"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/bgp/asn"
)

const (
	bgpDistanceKeyEBGP = "ebgp"
	bgpDistanceKeyIBGP = "ibgp"
)

// ResolveBGPDistanceKey resolves the YANG `rib/distance` key that governs BGP's
// startup ordering for tree. It reuses peerSettingsFromTree and PeerSettings.IsEBGP
// so static peers, group inheritance, inactive pruning, fixed-ASN dynamic groups,
// and RFC 7705 AS migration follow the exact session rules the reactor applies.
//
// Returns "ebgp" if any active static peer or fixed-ASN dynamic group is eBGP;
// returns "ibgp" for iBGP-only configs, inactive-eBGP + active-iBGP configs,
// open-ASN dynamic groups (PeerAS == 0), or configs with no active peers.
// Fails closed with an error if the BGP tree cannot be parsed or validated.
func ResolveBGPDistanceKey(tree map[string]any) (string, error) {
	if len(tree) == 0 {
		return bgpDistanceKeyIBGP, nil
	}
	if bgpRaw, exists := tree[configRootBGP]; exists && bgpRaw != nil {
		if _, ok := bgpRaw.(map[string]any); !ok {
			return "", fmt.Errorf("bgp distance key: bgp section holds %T, not an object", bgpRaw)
		}
	}

	parsed, err := zeconfig.TreeFromPluginMap(tree)
	if err != nil {
		return "", fmt.Errorf("bgp distance key: rebuild config tree: %w", err)
	}
	if parsed.GetContainer(configRootBGP) == nil {
		return bgpDistanceKeyIBGP, nil
	}

	settings, err := peerSettingsFromTree(parsed, "")
	if err != nil {
		return "", fmt.Errorf("bgp distance key: %w", err)
	}

	for _, ps := range settings.peers {
		if ps != nil && ps.IsEBGP() {
			return bgpDistanceKeyEBGP, nil
		}
	}
	for _, group := range settings.groups {
		if group == nil {
			continue
		}
		if group.Settings == nil {
			continue
		}
		peerAS := group.Settings.PeerAS
		if peerAS == 0 {
			fixedAS, hasFixed, parseErr := dynamicGroupFixedRemoteAS(group.GroupName, group.Template)
			if parseErr != nil {
				return "", fmt.Errorf("bgp distance key: %w", parseErr)
			}
			if !hasFixed {
				continue
			}
			peerAS = fixedAS
		}
		// A dynamic group without a fixed remote AS (peerAS == 0) decides eBGP vs
		// iBGP from each member's OPEN; it does not claim eBGP startup priority.
		if peerAS == 0 {
			continue
		}
		ps := *group.Settings
		ps.PeerAS = peerAS
		if ps.IsEBGP() {
			return bgpDistanceKeyEBGP, nil
		}
	}

	return bgpDistanceKeyIBGP, nil
}

func dynamicGroupFixedRemoteAS(groupName string, tmpl map[string]any) (uint32, bool, error) {
	sessionMap, ok := tmpl["session"].(map[string]any)
	if !ok {
		return 0, false, nil
	}
	asnMap, ok := sessionMap["asn"].(map[string]any)
	if !ok {
		return 0, false, nil
	}
	raw, exists := asnMap["remote"]
	if !exists {
		return 0, false, nil
	}
	if raw == nil {
		return 0, false, nil
	}
	s, ok := raw.(string)
	if !ok {
		return 0, false, fmt.Errorf("bgp/group %s: session > asn > remote holds %T, not a string", groupName, raw)
	}
	s = strings.TrimSpace(s)
	switch s {
	case "", "auto", "any", "0":
		return 0, false, nil
	}
	parsed, err := asn.Parse(s)
	if err != nil {
		return 0, false, fmt.Errorf("bgp/group %s: invalid remote ASN %q: %w", groupName, s, err)
	}
	return parsed, true, nil
}
