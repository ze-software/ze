// Design: docs/architecture/bgp/filter-irr.md -- declaring BGP IRR and PeeringDB needs
// Related: register.go -- registers bgpIRRNeeds into resolve/irr at init
// Related: config.go -- parseIRRConfig reads peers, groups, and inherited chains

package filter_irr

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// bgpIRRNeeds inspects the default bgp subtree and every network instance's bgp
// subtree of tree and reports every active peer or listen range whose import
// chain or session irr block requires an IRR whois server (and PeeringDB when
// resolving a bare AS number with no explicit AS-SET).
func bgpIRRNeeds(tree *config.Tree) []irr.Need {
	var needs []irr.Need
	if bgpTree := tree.GetContainer(configRootBGP); bgpTree != nil {
		needs = appendIRRNeedsFromBGP(needs, "", bgpTree.ToMap())
	}
	netTree := tree.GetContainer(ni.ConfigRoot)
	if netTree == nil {
		return needs
	}
	instMap := netTree.GetList(ni.InstanceListKey)
	if len(instMap) == 0 {
		return needs
	}
	names := make([]string, 0, len(instMap))
	for name := range instMap {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		instTree := instMap[name]
		if instTree == nil {
			continue
		}
		bgpTree := instTree.GetContainer(configRootBGP)
		if bgpTree == nil {
			continue
		}
		needs = appendIRRNeedsFromBGP(needs, name, bgpTree.ToMap())
	}
	return needs
}

func appendIRRNeedsFromBGP(needs []irr.Need, instance string, bgpMap map[string]any) []irr.Need {
	cfg := parseIRRConfig(bgpMap)
	prefix := "bgp "
	if instance != "" {
		prefix = "network instance " + instance + " bgp "
	}
	for i := range cfg.Peers {
		peer := &cfg.Peers[i]
		for _, policy := range peer.Policies {
			if policy.optedOut() {
				continue
			}
			if policy.selected == selectionDiscovered {
				needs = append(needs, irr.Need{
					Where:     prefix + "peer " + peer.PeerAddr + " filters AS" + textbuf.StringUint32(peer.RemoteASN),
					PeeringDB: true,
				})
				continue
			}
			if policy.asSet != "" {
				needs = append(needs, irr.Need{
					Where:     prefix + "peer " + peer.PeerAddr + " names " + policy.asSet,
					PeeringDB: false,
				})
			}
		}
	}
	for i := range cfg.Groups {
		group := &cfg.Groups[i]
		for _, policy := range group.Policies {
			if policy.optedOut() {
				continue
			}
			if policy.selected == selectionDiscovered {
				needs = append(needs, irr.Need{
					Where:     prefix + "group " + group.Name + " filters by peer AS number",
					PeeringDB: true,
				})
				continue
			}
			if policy.asSet != "" {
				needs = append(needs, irr.Need{
					Where:     prefix + "group " + group.Name + " names " + policy.asSet,
					PeeringDB: false,
				})
			}
		}
	}
	return needs
}
