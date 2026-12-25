// Design: docs/architecture/bgp/filter-irr.md -- declaring BGP IRR and PeeringDB needs
// Related: register.go -- registers bgpIRRNeeds into resolve/irr at init
// Related: config.go -- parseIRRConfig reads peers, groups, and inherited chains

package filter_irr

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// bgpIRRNeeds inspects the bgp subtree of tree and reports every active peer
// or listen range whose import chain or session irr block requires an IRR
// whois server (and PeeringDB when resolving a bare AS number with no explicit
// AS-SET).
func bgpIRRNeeds(tree *config.Tree) []irr.Need {
	bgpTree := tree.GetContainer(configRootBGP)
	if bgpTree == nil {
		return nil
	}
	cfg := parseIRRConfig(bgpTree.ToMap())
	var needs []irr.Need
	for i := range cfg.Peers {
		peer := &cfg.Peers[i]
		for _, policy := range peer.Policies {
			if policy.optedOut() {
				continue
			}
			if policy.selected == selectionDiscovered {
				needs = append(needs, irr.Need{
					Where:     "bgp peer " + peer.PeerAddr + " filters AS" + textbuf.StringUint32(peer.RemoteASN),
					PeeringDB: true,
				})
				continue
			}
			if policy.asSet != "" {
				needs = append(needs, irr.Need{
					Where:     "bgp peer " + peer.PeerAddr + " names " + policy.asSet,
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
					Where:     "bgp group " + group.Name + " filters by peer AS number",
					PeeringDB: true,
				})
				continue
			}
			if policy.asSet != "" {
				needs = append(needs, irr.Need{
					Where:     "bgp group " + group.Name + " names " + policy.asSet,
					PeeringDB: false,
				})
			}
		}
	}
	return needs
}
