// Design: docs/architecture/firewall/firewall-irr.md -- declaring firewall IRR and PeeringDB needs
// Related: register.go -- registers firewallIRRNeeds into resolve/irr at init
// Related: config.go -- parseIfaceBindings and firewall term references

package irr

import (
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	resolveirr "github.com/ze-software/ze/internal/component/resolve/irr"
)

// firewallIRRNeeds inspects the firewall subtree of tree and reports every
// active term or interface binding that requires an IRR whois server (and
// PeeringDB when referencing a bare AS number via source-asn/destination-asn).
func firewallIRRNeeds(tree *config.Tree) []resolveirr.Need {
	fwTree := tree.GetContainer(configRoot)
	if fwTree == nil {
		return nil
	}
	fwMap := fwTree.ToMap()
	var needs []resolveirr.Need
	if tableMap, ok := fwMap["table"].(map[string]any); ok {
		for _, tblName := range slices.Sorted(maps.Keys(tableMap)) {
			tblMap, ok := tableMap[tblName].(map[string]any)
			if !ok {
				continue
			}
			chainMap, ok := tblMap["chain"].(map[string]any)
			if !ok {
				continue
			}
			for _, chainName := range slices.Sorted(maps.Keys(chainMap)) {
				chainData, ok := chainMap[chainName].(map[string]any)
				if !ok {
					continue
				}
				termMap, ok := chainData["term"].(map[string]any)
				if !ok {
					continue
				}
				for _, termName := range slices.Sorted(maps.Keys(termMap)) {
					termData, ok := termMap[termName].(map[string]any)
					if !ok {
						continue
					}
					when, ok := termData["when"].(map[string]any)
					if !ok {
						continue
					}
					needs = appendFirewallWhenNeeds(needs, tblName, when)
				}
			}
		}
	}
	if irrBlock, ok := fwMap["irr"].(map[string]any); ok {
		if ifaceMap, ok := irrBlock["interface"].(map[string]any); ok {
			for _, ib := range parseIfaceBindings(ifaceMap) {
				needs = append(needs, resolveirr.Need{
					Where:     "firewall irr interface " + ib.Interface + " names " + ib.ASSet,
					PeeringDB: false,
				})
			}
		}
	}
	return needs
}

func appendFirewallWhenNeeds(needs []resolveirr.Need, tableName string, when map[string]any) []resolveirr.Need {
	if v, ok := when["source-as-set"].(string); ok && v != "" {
		needs = append(needs, resolveirr.Need{
			Where:     "firewall table " + tableName + " names " + v,
			PeeringDB: false,
		})
	}
	if v, ok := when["destination-as-set"].(string); ok && v != "" {
		needs = append(needs, resolveirr.Need{
			Where:     "firewall table " + tableName + " names " + v,
			PeeringDB: false,
		})
	}
	if v, ok := when["source-asn"].(string); ok && v != "" {
		needs = append(needs, resolveirr.Need{
			Where:     "firewall table " + tableName + " names " + firewall.IRRASNName(v),
			PeeringDB: true,
		})
	}
	if v, ok := when["destination-asn"].(string); ok && v != "" {
		needs = append(needs, resolveirr.Need{
			Where:     "firewall table " + tableName + " names " + firewall.IRRASNName(v),
			PeeringDB: true,
		})
	}
	return needs
}
