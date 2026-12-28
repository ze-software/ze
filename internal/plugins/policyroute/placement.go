// Design: docs/architecture/policyroute/policy-routing.md -- the network instance of a policy, and the member that leads to its next hop
// Related: sets.go -- parsePolicySections, which places the policies of a delivery
// Related: addresses.go -- the configured prefixes a next hop is looked up in

package policyroute

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// instanceLayout is what the network section of a delivery says about interfaces.
type instanceLayout struct {
	// members holds the named instance of each interface that one lists.
	members map[string]string
	// names lists the named instances. Each has a device of that name.
	names []string
	// tables holds the route table of each named instance.
	tables map[string]uint32
	// devices holds the device of each member that os-name gives one of another name.
	// placePolicies fills it. A device that `mac match` selects is not known here.
	devices map[string]string
}

// memberDevices answers instanceLayout.devices for the members of a delivery.
func memberDevices(members map[string]string, sections []sdk.ConfigSection) (map[string]string, error) {
	selectors, err := deviceSelectors(sections)
	if err != nil {
		return nil, err
	}
	devices := make(map[string]string)
	for name := range members {
		if device, known := deviceOf(selectors, name); known && device != name {
			devices[name] = device
		}
	}
	return devices, nil
}

// readInstances reads the named network instances of a delivery. One with no network
// section has none.
func readInstances(sections []sdk.ConfigSection) (instanceLayout, error) {
	layout := instanceLayout{members: make(map[string]string), tables: make(map[string]uint32)}
	for _, section := range sections {
		if section.Root != networkinstance.ConfigRoot {
			continue
		}
		if strings.TrimSpace(section.Data) == "" {
			continue
		}
		instances, err := networkinstance.ParseConfig(section.Data)
		if err != nil {
			return instanceLayout{}, fmt.Errorf("policy-routes config: %w", err)
		}
		for _, instance := range instances.Named() {
			layout.names = append(layout.names, instance.Name)
			layout.tables[instance.Name] = instance.TableID
			for _, name := range instance.Interfaces {
				layout.members[name] = instance.Name
			}
		}
	}
	return layout, nil
}

// configWith answers policies with what the other sections of their delivery say.
func configWith(policies []PolicyRoute, sections []sdk.ConfigSection) (policyConfig, error) {
	addresses, err := configuredAddresses(sections)
	if err != nil {
		return policyConfig{}, err
	}
	layout, err := readInstances(sections)
	if err != nil {
		return policyConfig{}, err
	}
	return policyConfig{policies: policies, configured: addresses, instances: layout.tables, members: layout.members}, nil
}

// placePolicies notes on each interface of each policy the network instance that lists it,
// resolves each `then { network-instance <name>; }` target to its kernel table ID, and
// notes on each next hop of an instance the member that leads to it. It refuses an unknown
// network instance or a policy that would send packets out of their instance.
func placePolicies(policies []PolicyRoute, sections []sdk.ConfigSection) error {
	layout, err := readInstances(sections)
	if err != nil {
		return err
	}
	for i := range policies {
		for j := range policies[i].Rules {
			rule := &policies[i].Rules[j]
			if rule.Action.Type != ActionNetworkInstance {
				continue
			}
			table, err := resolveNetworkInstanceTable(&policies[i], rule, layout)
			if err != nil {
				return err
			}
			rule.Action.Table = table
		}
	}
	if len(layout.members) == 0 {
		return nil
	}
	if layout.devices, err = memberDevices(layout.members, sections); err != nil {
		return err
	}
	addresses, err := configuredAddresses(sections)
	if err != nil {
		return err
	}
	for i := range policies {
		for j := range policies[i].Interfaces {
			spec := &policies[i].Interfaces[j]
			if !spec.Wildcard {
				spec.Instance = layout.members[spec.Name]
			}
		}
		if err := placePolicy(&policies[i], layout, addresses); err != nil {
			return err
		}
	}
	return nil
}

// resolveNetworkInstanceTable resolves a `then { network-instance <name>; }`
// target to the instance's kernel routing table (254 for "default", or 1000..1999
// for a configured named instance), refusing unknown names.
func resolveNetworkInstanceTable(policy *PolicyRoute, rule *PolicyRule, layout instanceLayout) (uint32, error) {
	name := rule.Action.NetworkInstance
	if name == networkinstance.DefaultName {
		return networkinstance.DefaultTableID, nil
	}
	if table, ok := layout.tables[name]; ok {
		return table, nil
	}
	var fix textbuf.Buffer
	fix.Str("set policy route ").Str(policy.Name).Str(" rule ").Str(rule.Name).
		Str(" then network-instance ").Str(networkinstance.DefaultName)
	if len(layout.names) > 0 {
		fix.Str(", or use a configured network instance (").Str(textbuf.Join(layout.names, ", ")).Byte(')')
	}
	return 0, opererr.New(
		ruleProblem(policy, rule).Str("network instance ").Quoted(name).Str(" is not configured").String(),
		"then network-instance requires \"default\" or a configured network instance",
		fix.String(),
	)
}

// placePolicy judges the rules that send packets to a table, a next hop, or a
// network instance. A rule that accepts, drops or only sets the TCP MSS leaves
// the routing alone.
func placePolicy(policy *PolicyRoute, layout instanceLayout, addresses []configuredAddress) error {
	for i := range policy.Rules {
		rule := &policy.Rules[i]
		if rule.Action.Type != ActionTable && rule.Action.Type != ActionNextHop && rule.Action.Type != ActionNetworkInstance {
			continue
		}
		if err := checkNamedInterfaces(policy, rule, layout, addresses); err != nil {
			return err
		}
		if rule.Action.Type != ActionNextHop {
			continue
		}
		instance, err := instanceOf(policy, rule)
		if err != nil {
			return err
		}
		if instance == "" {
			if err := checkDefaultNextHop(policy, rule, addresses); err != nil {
				return err
			}
			continue
		}
		member, err := memberTo(policy, rule, instance, addresses)
		if err != nil {
			return err
		}
		rule.Action.Member = member
	}
	return nil
}

// ruleProblem opens the problem line of a refusal with the policy and the rule.
func ruleProblem(policy *PolicyRoute, rule *PolicyRule) *textbuf.Buffer {
	var b textbuf.Buffer
	return b.Str("policy route ").Str(policy.Name).Str(" rule ").Str(rule.Name).Str(": ")
}

// checkNamedInterfaces refuses a policy that takes the packets of a member without naming
// it: one with no interface, with a pattern that matches a member, its device or the device of
// an instance, or with the name of such a device. Every packet of an instance meets the hook a
// second time with the device of the instance.
func checkNamedInterfaces(policy *PolicyRoute, rule *PolicyRule, layout instanceLayout, addresses []configuredAddress) error {
	const why = "the rule would send packets of a network instance by a table or a next hop of the default instance"
	remove := "delete policy route " + policy.Name + " interface "
	add := "set policy route " + policy.Name + " interface "
	members := slices.Sorted(maps.Keys(layout.members))
	if len(policy.Interfaces) == 0 {
		named := interfaceToName(rule, addresses, members[0], func(string, string) bool { return true })
		return opererr.New(ruleProblem(policy, rule).
			Str("the policy names no interface, so it also takes the packets of interface ").Str(members[0]).
			Str(" of network instance ").Str(layout.members[members[0]]).String(), why, add+named)
	}
	for _, spec := range policy.Interfaces {
		if !spec.Wildcard {
			if slices.Contains(layout.names, spec.Name) {
				return opererr.New(ruleProblem(policy, rule).
					Str("interface ").Str(spec.Name).Str(" is the device of network instance ").Str(spec.Name).
					Str(", which every packet of the instance passes").String(), why, remove+spec.Name)
			}
			device := spec.device()
			if device == "" {
				continue // No device has it, so it takes the packets of none.
			}
			for _, member := range members {
				if member == spec.Name {
					continue
				}
				if layout.devices[member] != device {
					continue
				}
				problem := ruleProblem(policy, rule).Str("interface ").Str(spec.Name)
				if spec.Name == device {
					problem.Str(" is the device of interface ")
				} else {
					problem.Str(" has ").Str(device).Str(", the device of interface ")
				}
				return opererr.New(problem.Str(member).Str(" of network instance ").Str(layout.members[member]).String(),
					why, remove+spec.Name+", then "+add+member)
			}
			continue
		}
		// The pattern goes first: it takes the packets of the member as long as it is there.
		swap := remove + spec.Name + "*, then " + add
		matches := func(name, _ string) bool {
			return strings.HasPrefix(name, spec.Name) || strings.HasPrefix(layout.devices[name], spec.Name)
		}
		for _, member := range members {
			if !matches(member, "") {
				continue
			}
			problem := ruleProblem(policy, rule).Str("the interface pattern ").Str(spec.Name).Str("* matches ")
			if !strings.HasPrefix(member, spec.Name) {
				problem.Str(layout.devices[member]).Str(", the device of ")
			}
			return opererr.New(problem.Str("interface ").Str(member).
				Str(" of network instance ").Str(layout.members[member]).String(), why,
				swap+interfaceToName(rule, addresses, member, matches))
		}
		for _, instance := range layout.names {
			if !strings.HasPrefix(instance, spec.Name) {
				continue
			}
			fix := remove + spec.Name + "*" // The whole fix for an instance with no member.
			for _, member := range members {
				if layout.members[member] == instance {
					fix = swap + interfaceToName(rule, addresses, member, func(_, of string) bool { return of == instance })
					break
				}
			}
			return opererr.New(ruleProblem(policy, rule).
				Str("the interface pattern ").Str(spec.Name).Str("* matches the device of network instance ").
				Str(instance).String(), why, fix)
		}
	}
	return nil
}

// takenMembers answers the refusal of each policy that takes the device a member has now: the
// one the verify gives when it knows that device (checkNamedInterfaces). It passes over a
// policy that leaves out nothing but what known has for its name.
func (p *policyInstall) takenMembers(known map[string][]string) []error {
	layout := instanceLayout{members: p.members, names: slices.Sorted(maps.Keys(p.instances)), devices: p.devices}
	var taken []error
	for i := range p.policies {
		policy := &p.policies[i]
		isNew := func(device string) bool { return !slices.Contains(known[policy.Name], device) }
		if !slices.ContainsFunc(policy.Excluded, isNew) {
			continue
		}
		for j := range policy.Rules {
			rule := &policy.Rules[j]
			if rule.Action.Type != ActionTable && rule.Action.Type != ActionNextHop && rule.Action.Type != ActionNetworkInstance {
				continue
			}
			if err := checkNamedInterfaces(policy, rule, layout, p.configured); err != nil {
				taken = append(taken, err)
				break
			}
		}
	}
	return taken
}

// interfaceToName answers the interface that the fix of a refusal names. For a next hop it
// is the interface that leads there, of those that match, so that the commit after the fix
// is not refused again: the one with the longest prefix that holds it. Any other rule, and
// a next hop that no matching interface leads to, gets found.
func interfaceToName(rule *PolicyRule, addresses []configuredAddress, found string, matches func(name, instance string) bool) string {
	if rule.Action.Type != ActionNextHop {
		return found
	}
	longest := -1
	for _, address := range addresses {
		if !address.Prefix.Contains(rule.Action.NextHop) {
			continue
		}
		if !matches(address.Interface, address.Instance) {
			continue
		}
		if address.Prefix.Bits() > longest {
			found, longest = address.Interface, address.Prefix.Bits()
		}
	}
	return found
}

// instanceOf answers the one network instance of the interfaces a policy names, empty for
// the default one. A next hop is reached inside one instance, so two are refused. The
// policy MUST name an interface.
func instanceOf(policy *PolicyRoute, rule *PolicyRule) (string, error) {
	first := policy.Interfaces[0]
	for _, other := range policy.Interfaces[1:] {
		if other.Instance == first.Instance {
			continue
		}
		return "", opererr.New(ruleProblem(policy, rule).
			Str("one next-hop cannot serve interface ").Str(first.Name).Str(" of ").Str(instanceText(first.Instance)).
			Str(" and interface ").Str(other.Name).Str(" of ").Str(instanceText(other.Instance)).String(),
			"a next hop is reached inside one network instance, so each instance needs a policy of its own",
			"delete policy route "+policy.Name+" interface "+other.Name)
	}
	return first.Instance, nil
}

func instanceText(instance string) string {
	if instance == "" {
		return "the default network instance"
	}
	return "network instance " + instance
}

// memberTo answers the member of instance that leads to the next hop of rule: the one with
// the longest configured IPv4 prefix that holds it, and the first name among equal ones.
func memberTo(policy *PolicyRoute, rule *PolicyRule, instance string, addresses []configuredAddress) (string, error) {
	hop := rule.Action.NextHop
	member, longest := "", -1
	for _, address := range addresses { // Sorted by interface.
		if address.Instance != instance {
			continue
		}
		if address.Prefix.Addr() == hop {
			return "", opererr.New(ruleProblem(policy, rule).
				Str("next-hop ").Str(hop.String()).Str(" is the address of interface ").Str(address.Interface).
				Str(" of this router").String(),
				"the router cannot send a packet to itself as the next hop",
				"set policy route "+policy.Name+" rule "+rule.Name+" then next-hop <address of the neighbor>")
		}
		if address.Prefix.Contains(hop) && address.Prefix.Bits() > longest {
			member, longest = address.Interface, address.Prefix.Bits()
		}
	}
	if member == "" {
		return "", opererr.New(ruleProblem(policy, rule).
			Str("next-hop ").Str(hop.String()).Str(" is in no IPv4 prefix of an interface of network instance ").Str(instance).String(),
			"Ze reaches a next hop of an instance only through an interface of it, and the configured prefix says which",
			"use a next-hop inside the IPv4 prefix of an interface of "+instance+", or add an address in that prefix to one")
	}
	return member, nil
}

// checkDefaultNextHop refuses a next hop of the default instance that only the prefix of a
// member holds: the kernel would find no way to it there.
func checkDefaultNextHop(policy *PolicyRoute, rule *PolicyRule, addresses []configuredAddress) error {
	var member configuredAddress
	for _, address := range addresses {
		if !address.Prefix.Contains(rule.Action.NextHop) {
			continue
		}
		if address.Instance == "" {
			return nil
		}
		member = address
	}
	if member.Interface == "" {
		return nil
	}
	return opererr.New(ruleProblem(policy, rule).
		Str("next-hop ").Str(rule.Action.NextHop.String()).Str(" is behind interface ").Str(member.Interface).
		Str(" of network instance ").Str(member.Instance).Str(", and the policy is of the default instance").String(),
		"a packet would leave the default instance",
		"use a next-hop inside the IPv4 prefix of an interface of the default instance")
}

// nameMembers gives each held route that is one of wanted the name wanted has for its
// member. The kernel knows the device alone, and an interface can select its device by
// another name or by a hardware address.
func nameMembers(held, wanted []autoRouteSpec) {
	byTable := make(map[uint32]autoRouteSpec, len(wanted))
	for _, route := range wanted {
		if route.Member != "" {
			byTable[route.Table] = route
		}
	}
	for i := range held {
		route, ok := byTable[held[i].Table]
		if !ok {
			continue
		}
		if held[i].NextHop != route.NextHop {
			continue
		}
		if held[i].Member == "" {
			continue
		}
		// A name that resolves to no device now has no route either.
		if device, err := iface.ResolveDevice(route.Member); err == nil && device == held[i].Member {
			held[i].Member = route.Member
		}
	}
}
