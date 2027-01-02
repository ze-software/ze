// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- VRF conntrack zone isolation table
// Related: engine.go -- the config transaction that verifies, installs and withdraws this table
// Related: conntrack_helpers.go -- sibling reserved conntrack table owner

package firewall

import (
	"fmt"
	"math"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// backendKernel is the Linux kernel nftables firewall backend name.
const backendKernel = "kernel"

// vrfConntrackOwner is the table registry owner of the VRF conntrack-zone table.
const vrfConntrackOwner = "vrf-conntrack"

// vrfConntrackTableName is the reserved kernel table name for VRF conntrack
// zone isolation.
const vrfConntrackTableName = tableNamePrefix + "vrf_conntrack"

const (
	vrfConntrackRawPriority int32 = -300
	// Sit strictly above NF_IP_PRI_NAT_SRC (100) so operator postrouting NAT
	// chains execute before ze_vrf_conntrack's empty NAT hook (otherwise Linux
	// allocates a null binding at priority 100 and skips operator masquerade/snat).
	vrfConntrackNATPriority int32 = 105
)

func vrfZoneSetName(tableID uint32) string {
	return textbuf.StrUint("vrf_zone_", uint64(tableID))
}

func vrfConntrackTablesForBackend(topo *NetworkTopology, backend string) ([]Table, error) {
	if backend != backendKernel {
		return nil, nil
	}
	return BuildVRFConntrackTables(topo)
}

// BuildVRFConntrackTables constructs `table inet ze_vrf_conntrack` from topo
// when at least one named network instance exists. Returns nil when topo has no
// named instances.
//
// Each named instance gets an ifname set `vrf_zone_<tableID>` holding the VRF
// master device and its member interfaces, which a pass binds to their devices,
// matched in:
//   - `prerouting` (raw -300 accept): `ct original zone set <tableID>`
//   - `output` (raw -300 accept): `ct original zone set <tableID>`
//
// Reply tuples remain in zone 0 alongside an empty `postrouting` NAT chain
// (priority 105, policy accept) so cross-instance reply traffic returns cleanly.
func BuildVRFConntrackTables(topo *NetworkTopology) ([]Table, error) {
	if topo == nil {
		return nil, nil
	}
	if len(topo.Instances) == 0 {
		return nil, nil
	}
	tbl := Table{
		Name:            vrfConntrackTableName,
		Family:          FamilyInet,
		Topology:        cloneNetworkTopology(topo),
		ConfiguredNames: true,
	}
	prerouting := Chain{
		Name:     "prerouting",
		IsBase:   true,
		Type:     ChainFilter,
		Hook:     HookPrerouting,
		Priority: vrfConntrackRawPriority,
		Policy:   PolicyAccept,
	}
	output := Chain{
		Name:     "output",
		IsBase:   true,
		Type:     ChainFilter,
		Hook:     HookOutput,
		Priority: vrfConntrackRawPriority,
		Policy:   PolicyAccept,
	}
	postrouting := Chain{
		Name:     "postrouting",
		IsBase:   true,
		Type:     ChainNAT,
		Hook:     HookPostrouting,
		Priority: vrfConntrackNATPriority,
		Policy:   PolicyAccept,
	}

	for i := range topo.Instances {
		inst := topo.Instances[i]
		if inst.TableID == 0 {
			return nil, fmt.Errorf("firewall: network instance %q table ID %d outside 16-bit conntrack zone range", inst.Name, inst.TableID)
		}
		if inst.TableID > math.MaxUint16 {
			return nil, fmt.Errorf("firewall: network instance %q table ID %d outside 16-bit conntrack zone range", inst.Name, inst.TableID)
		}
		setName := vrfZoneSetName(inst.TableID)
		elems := vrfZoneSetElements(inst)
		tbl.Sets = append(tbl.Sets, Set{
			Name:     setName,
			Type:     SetTypeIfname,
			Elements: elems,
		})
		termName := textbuf.StrUint("vrf-zone-", uint64(inst.TableID))
		action := SetCtZone{
			Zone:      uint16(inst.TableID),
			Direction: CtZoneDirOriginal,
		}
		prerouting.Terms = append(prerouting.Terms, Term{
			Name:    termName,
			Matches: []Match{MatchInSet{SetName: setName, MatchField: SetFieldInputIface}},
			Actions: []Action{action},
		})
		output.Terms = append(output.Terms, Term{
			Name:    termName,
			Matches: []Match{MatchInSet{SetName: setName, MatchField: SetFieldOutputIface}},
			Actions: []Action{action},
		})
	}
	tbl.Chains = []Chain{prerouting, output, postrouting}
	return []Table{tbl}, nil
}

func vrfZoneSetElements(inst NetworkInstanceTopology) []SetElement {
	seen := make(map[string]struct{}, 1+len(inst.Members))
	elems := make([]SetElement, 0, 1+len(inst.Members))
	if inst.Name != "" {
		seen[inst.Name] = struct{}{}
		elems = append(elems, SetElement{Value: inst.Name})
	}
	for _, member := range inst.Members {
		if member == "" {
			continue
		}
		if _, ok := seen[member]; ok {
			continue
		}
		seen[member] = struct{}{}
		elems = append(elems, SetElement{Value: member})
	}
	return elems
}
