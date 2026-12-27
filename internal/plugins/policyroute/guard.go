// Design: docs/architecture/policyroute/policy-routing.md -- the arrival rule, and the guard of a member
// Related: translate.go -- the translation that puts both in ze_pr
// Related: guard_linux.go -- the addresses and the sets in the kernel
// Related: installer.go -- when the sets are read and written

package policyroute

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/component/firewall"
)

const (
	// arrivalChain is the chain that ends a policy mark. No policy has a chain of its
	// own, and the guards have a hyphen in their names.
	arrivalChain = "arrival"
	// instanceDeviceKind is the kind the kernel gives each VRF device.
	instanceDeviceKind = "vrf"
	// fwmarkRangeMask covers the bits that every mark of policy routing shares.
	fwmarkRangeMask = 0xFFFF0000

	guardChainPrefix   = "guard-"
	guardSetIPv4Prefix = "member4_"
	guardSetIPv6Prefix = "member6_"
)

// allMulticastIPv6 is IPv6 multicast, which the router itself receives.
var allMulticastIPv6 = netip.MustParsePrefix("ff00::/8")

// guardKernel is what the guards ask of the kernel.
type guardKernel interface {
	// instanceAddresses answers the addresses that belong to the router in a network
	// instance: those of its members and of its own device, and the broadcast and anycast
	// addresses of their prefixes (routerAddresses). An instance with no device has none.
	instanceAddresses(instance string) ([]netip.Addr, error)
	// syncGuardSet gives the set of ze_pr with this name exactly these elements. It
	// writes only the difference. A set that is not there yet is no failure: the update
	// of ze_pr makes it with its elements.
	syncGuardSet(set firewall.Set) error
}

// arrivalRule answers the first term of the chain on the hook, and the chain it jumps to.
// A mark lives until its packet leaves the router, and a virtual device can pass the
// packet back in with it. The policies of the arriving interface judge it afresh then.
//
// A packet of a member meets the hook a second time with the VRF device, still with the
// mark a policy just gave it. So the chain returns that kind. It is a return and not a
// reversed match, because the match fails for a device with no kind.
func arrivalRule() (firewall.Term, firewall.Chain) {
	jump := firewall.Term{
		Name:    arrivalChain,
		Matches: []firewall.Match{firewall.MatchMark{Value: fwmarkBase, Mask: fwmarkRangeMask}},
		Actions: []firewall.Action{firewall.Jump{Target: arrivalChain}},
	}
	chain := firewall.Chain{Name: arrivalChain, Terms: []firewall.Term{
		{
			Name:    arrivalChain + "-instance",
			Matches: []firewall.Match{firewall.MatchInputInterfaceKind{Kind: instanceDeviceKind}},
			Actions: []firewall.Action{firewall.Return{}},
		},
		{
			Name:    arrivalChain + "-clear",
			Actions: []firewall.Action{firewall.SetMark{Value: 0, Mask: 0xFFFFFFFF}},
		},
	}}
	return jump, chain
}

// guardList collects the guards of one translation.
type guardList struct {
	chains    []firewall.Chain
	instances []string
}

// behind answers the actions of a term on a member of instance, with its mark moved into a
// chain of its own behind the returns for the router's packets. A returned packet meets the
// next term as if this one had not matched. What comes before the mark stays in the term.
// A term of the default instance gets such a chain for members alone, the devices of an
// instance that it must leave out. Actions with no mark, and those of a term of the default
// instance with no such device, are answered as they are.
func (g *guardList) behind(instance string, members []string, term string, actions []firewall.Action) []firewall.Action {
	if instance == "" && len(members) == 0 {
		return actions
	}
	for i, action := range actions {
		if _, marks := action.(firewall.SetMark); !marks {
			continue
		}
		// Move the mark and any trailing verdict (e.g. accept) into the guard chain so
		// packets returning unmarked from the guard still reach later rules in ze_pr.
		tail := slices.Clone(actions[i:])
		// A number and not the name of the term, which can be longer than a chain name.
		name := guardChainPrefix + strconv.Itoa(len(g.chains)+1)
		if instance == "" {
			g.chains = append(g.chains, memberChain(name, members, term, tail))
		} else {
			g.chains = append(g.chains, guardChain(name, instance, term, tail))
			if !slices.Contains(g.instances, instance) {
				g.instances = append(g.instances, instance)
			}
		}
		return append(slices.Clone(actions[:i]), firewall.Jump{Target: name})
	}
	return actions
}

// memberChain is the guard of a term of the default instance whose match takes the devices of
// members too. Their packets belong to the policies that name the member.
func memberChain(name string, devices []string, term string, tail []firewall.Action) firewall.Chain {
	chain := firewall.Chain{Name: name}
	for i, device := range devices {
		chain.Terms = append(chain.Terms, firewall.Term{
			Name:    name + "-member-" + strconv.Itoa(i+1),
			Matches: []firewall.Match{firewall.MatchInputInterface{Name: device}},
			Actions: []firewall.Action{firewall.Return{}},
		})
	}
	chain.Terms = append(chain.Terms, firewall.Term{Name: term + markSuffix, Actions: tail})
	return chain
}

func guardChain(name, instance, term string, tail []firewall.Action) firewall.Chain {
	toRouter := func(suffix string, match firewall.Match) firewall.Term {
		return firewall.Term{
			Name:    name + suffix,
			Matches: []firewall.Match{match},
			Actions: []firewall.Action{firewall.Return{}},
		}
	}
	return firewall.Chain{Name: name, Terms: []firewall.Term{
		toRouter("-router-ipv4", firewall.MatchInSet{
			SetName: guardSetIPv4Prefix + instance, MatchField: firewall.SetFieldDestAddr, ProvidedType: firewall.SetTypeIPv4,
		}),
		toRouter("-router-ipv6", firewall.MatchInSet{
			SetName: guardSetIPv6Prefix + instance, MatchField: firewall.SetFieldDestAddr, ProvidedType: firewall.SetTypeIPv6,
		}),
		toRouter("-multicast-ipv6", firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{allMulticastIPv6}}),
		{Name: term + markSuffix, Actions: tail},
	}}
}

// guardSets answers the two sets of an instance, filled with those of addresses that are of
// their family. The firewall leaves the elements of an external set alone when it updates
// the table, so an address changes one element and no rule.
func guardSets(instance string, addresses []netip.Addr) []firewall.Set {
	ipv4 := firewall.Set{Name: guardSetIPv4Prefix + instance, Type: firewall.SetTypeIPv4, Flags: firewall.SetFlagExternal}
	ipv6 := firewall.Set{Name: guardSetIPv6Prefix + instance, Type: firewall.SetTypeIPv6, Flags: firewall.SetFlagExternal}
	sorted := slices.Clone(addresses)
	slices.SortFunc(sorted, netip.Addr.Compare)
	for _, address := range slices.Compact(sorted) {
		element := firewall.SetElement{Value: address.String()}
		if address.Is4() {
			ipv4.Elements = append(ipv4.Elements, element)
			continue
		}
		ipv6.Elements = append(ipv6.Elements, element)
	}
	return []firewall.Set{ipv4, ipv6}
}

// readGuards answers result with the sets of its guards filled from the kernel. result is
// left as it is, because an installed one is never written. An instance whose addresses
// cannot be read keeps the ones result has, and is part of the error.
func readGuards(kernel guardKernel, result *translationResult) (*translationResult, error) {
	if len(result.guarded) == 0 {
		return result, nil
	}
	var failed []error
	filled := *result
	table := result.Tables[0]
	table.Sets = slices.Clone(table.Sets)
	for _, instance := range result.guarded {
		addresses, err := kernel.instanceAddresses(instance)
		if err != nil {
			failed = append(failed, fmt.Errorf("read the addresses of network instance %s: %w", instance, err))
			continue
		}
		for _, set := range guardSets(instance, addresses) {
			at := slices.IndexFunc(table.Sets, func(other firewall.Set) bool { return other.Name == set.Name })
			if at < 0 {
				panic("BUG: policyroute: a guarded network instance has no set in ze_pr")
			}
			table.Sets[at] = set
		}
	}
	filled.Tables = []firewall.Table{table}
	return &filled, errors.Join(failed...)
}

// writeGuards gives the sets that are in the kernel the elements result has for them.
func writeGuards(kernel guardKernel, result *translationResult) error {
	var failed []error
	for _, instance := range result.guarded {
		for _, set := range result.Tables[0].Sets {
			if set.Name != guardSetIPv4Prefix+instance && set.Name != guardSetIPv6Prefix+instance {
				continue
			}
			if err := kernel.syncGuardSet(set); err != nil {
				failed = append(failed, fmt.Errorf("write the addresses of network instance %s to the set %s: %w", instance, set.Name, err))
			}
		}
	}
	return errors.Join(failed...)
}

// routerAddresses answers the destinations that make a packet one for the router, for one
// address of an interface: the address, the broadcast address of an IPv4 prefix shorter
// than /31, and the subnet-router anycast address of an IPv6 prefix shorter than /127.
func routerAddresses(prefix netip.Prefix) []netip.Addr {
	address := prefix.Addr()
	if address.Is4() {
		if prefix.Bits() >= 31 {
			return []netip.Addr{address}
		}
		last := prefix.Masked().Addr().As4()
		for bit := prefix.Bits(); bit < 32; bit++ {
			last[bit/8] |= 0x80 >> (bit % 8)
		}
		return []netip.Addr{address, netip.AddrFrom4(last)}
	}
	if prefix.Bits() >= 127 {
		return []netip.Addr{address}
	}
	return []netip.Addr{address, prefix.Masked().Addr()}
}
