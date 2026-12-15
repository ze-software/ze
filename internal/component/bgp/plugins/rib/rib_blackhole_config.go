// Design: docs/architecture/plugin/rib-storage-design.md -- RIB plugin config extraction
// RFC: standards/rfc/short/rfc7999.md -- Section 3.3, the per-session agreement and the coverage condition
// Related: rib_admin_distance_config.go -- sibling extractor pattern
// Related: yang/ze-rib.yang -- blackhole-honor-fields, the leaves the shared reader parses

package rib

import (
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/blackholecfg"
	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/policygroup"
)

// blackholeConfig is one peer's resolved RFC 7999 configuration, in the shape
// the honoring path reads it.
//
// communities are the values this session agreed to honor. A listed community IS
// the agreement RFC 7999 Section 3.3 requires on that particular BGP session,
// which is why no separate boolean records it. authorized is the set of prefixes
// the neighbor may advertise, which the same section uses for its coverage
// condition. Neither alone lets a route be honored.
//
// These are RESOLVED values, so communities is never empty here for a peer that
// stated authorized prefixes: blackholecfg fills in the well-known value for
// that case, because stating the prefixes IS RFC 7999 Section 4's explicit
// configuration directive. A peer that stated neither never reaches this map.
type blackholeConfig struct {
	communities []attribute.Community
	authorized  []netip.Prefix
}

// hasAnyRule reports whether this peer stated anything at all. A peer that
// stated nothing is left out of the map, so the honoring path on an
// unconfigured deployment costs one map miss and no wire scan.
func (c blackholeConfig) hasAnyRule() bool {
	return len(c.communities) > 0 || len(c.authorized) > 0
}

// parseBlackholeConfig resolves the RFC 7999 leaves for every configured peer
// and every dynamic group's template, under the key blackholecfg stored each
// one: a peer's remote IP, or the group for a template.
//
// The walk itself lives in blackholecfg, because two other deciders read the
// same container: origin validation keeps a route RFC 6811 would drop, and the
// origination path decides whether BLACKHOLE may go on a peer's wire. This is
// the one place the shared shape becomes the honoring path's own, so the
// coverage test below it can stay where the honoring decision is made.
//
// A template entry is resolved by blackholeRouteTypeForBest through the group
// name the winning session carries, after its address misses. The group is the
// one identity a dynamic member shares with the operator's document.
func parseBlackholeConfig(bgpCfg map[string]any, groups policygroup.Lookup) (*blackholecfg.Raw, map[configjson.PeerConfigKey]blackholeConfig, error) {
	raw, err := blackholecfg.Extract(bgpCfg)
	if err != nil {
		return nil, nil, err
	}
	cfgs, err := resolveBlackholeConfig(raw, groups)
	if err != nil {
		return nil, nil, err
	}
	return raw, cfgs, nil
}

func resolveBlackholeConfig(raw *blackholecfg.Raw, groups policygroup.Lookup) (map[configjson.PeerConfigKey]blackholeConfig, error) {
	if raw == nil {
		return map[configjson.PeerConfigKey]blackholeConfig{}, nil
	}
	rules, err := raw.Resolve(groups)
	if err != nil {
		return nil, err
	}
	return blackholeConfigsFromRules(rules), nil
}

func blackholeConfigsFromRules(rules map[configjson.PeerConfigKey]blackholecfg.Rule) map[configjson.PeerConfigKey]blackholeConfig {
	out := make(map[configjson.PeerConfigKey]blackholeConfig, len(rules))
	for key, rule := range rules {
		out[key] = blackholeConfig{communities: rule.Communities, authorized: rule.Authorized}
	}
	return out
}
