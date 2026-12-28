// Design: docs/architecture/policyroute/policy-routing.md -- the held form of ze_pr
// Related: translate.go -- ruleTerms, whose terms a hold goes in front of
// Related: guard.go -- the arrival rule, which stays in front of a hold
// Related: place_linux.go -- where the kernel has each interface

package policyroute

import (
	"cmp"
	"fmt"
	"net/netip"
	"reflect"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// holdChainName is the chain that drops the packets of a held interface. Like arrivalChain
// it has no hyphen, so no guard has its name.
const holdChainName = "hold"

// longestTermName is how many bytes the kernel keeps of the name of a rule
// (NFT_USERDATA_MAXLEN). It refuses a longer one.
const longestTermName = 256

// What translation adds to the names of a policy and its rule: to the IPv6 half of a rule
// that matches addresses of both families, and to the mark behind a guard.
const (
	twinSuffix = "_v6"
	markSuffix = "-mark"
)

// checkRuleNames refuses a policy and a rule whose names together are too long for the
// kernel, which keeps the name of each nftables rule that Ze makes of them. The limit holds
// for the longest of those names, whether or not the policy is on a member now: no commit of
// another section then makes a name too long. The name of a hold is cut and counts for
// nothing (holdTermName).
func checkRuleNames(policies []PolicyRoute) error {
	for i := range policies {
		policy := &policies[i]
		interfaces := max(1, len(policy.Interfaces))
		added := len(termName("-"+twinSuffix, interfaces-1, interfaces) + markSuffix)
		longest := longestTermName - added
		for j := range policy.Rules {
			rule := &policy.Rules[j]
			length := len(policy.Name) + len(rule.Name)
			if length <= longest {
				continue
			}
			var fix textbuf.Buffer
			fix.Str("use a shorter name for the policy")
			if room := longest - len(policy.Name); room > 0 {
				fix.Str(", or a name of at most ").Int(int64(room)).Str(" bytes for the rule")
			}
			return opererr.New(
				ruleProblem(policy, rule).Str("the two names have ").Int(int64(length)).Str(" bytes together, and at most ").
					Int(int64(longest)).Str(" fit").String(),
				"Ze names the nftables rules of a policy after both, and the kernel refuses a longer name",
				fix.String())
		}
	}
	return nil
}

// holdTermName answers the name of rule index of the count that go in front of the rule
// called name. It loses its start when it is too long, so a rule the kernel takes can
// always be held.
func holdTermName(name string, index, count int) string {
	held := termName(name+"-hold", index, count)
	return held[max(0, len(held)-longestTermName):]
}

// place is a named network instance and its route table. The zero value is the default
// instance.
type place struct {
	Instance string
	Table    uint32
}

func (p place) text() string {
	if p.Instance == "" {
		return instanceText("")
	}
	var b textbuf.Buffer
	return b.Str(instanceText(p.Instance)).Str(" with table ").Uint32(p.Table).String()
}

// linkPlace is where the kernel has one link. Up says that the link is administratively up,
// and Own that it is the device of a network instance itself.
type linkPlace struct {
	place
	Up  bool
	Own bool
}

// placeKernel is what the holds ask of the kernel.
type placeKernel interface {
	// places answers where each link is, by its kernel name.
	places() (map[string]linkPlace, error)
}

// heldInterface is an interface that no marking rule may steer now, and over which no
// next-hop route is written: it changes its network instance, or the kernel has it in
// another place than the configuration says.
type heldInterface struct {
	// Name is the interface as the configuration names it, or its device when only a
	// pattern or a policy with no interface takes it.
	Name string
	// Device is its kernel name, and empty when it has no device.
	Device string
	// Unread says that the kernel did not answer. Name and Wildcard are then the interface
	// as the policy writes it, and Name is empty for a policy with no interface. Device is then
	// set only when it is another name.
	Unread   bool
	Wildcard bool

	// Is and Wanted are the places the kernel and the configuration have for it. Up is the
	// state of the device, and Ready says that the device of the wanted instance is there.
	Is     place
	Wanted place
	Up     bool
	Ready  bool
}

// movingInterface is an interface that a commit gives another network instance, another table
// of it, or another device.
type movingInterface struct {
	// Name is the interface as the configuration names it.
	Name string `json:"name"`
	// Devices holds the kernel names that the old and the new configuration give it. One that
	// `mac match` selects is not among them.
	Devices []string `json:"devices,omitempty"`
}

type movingInterfaces []movingInterface

// movingOf answers the interfaces of holds, each once with all its devices.
func movingOf(holds []heldInterface) movingInterfaces {
	var moving movingInterfaces
	for _, h := range holds {
		at := slices.IndexFunc(moving, func(m movingInterface) bool { return m.Name == h.Name })
		if at < 0 {
			at = len(moving)
			moving = append(moving, movingInterface{Name: h.Name})
		}
		if h.Device == "" {
			continue
		}
		if !slices.Contains(moving[at].Devices, h.Device) {
			moving[at].Devices = append(moving[at].Devices, h.Device)
		}
	}
	return moving
}

func movingNames(moving movingInterfaces) []string {
	names := make([]string, 0, len(moving))
	for _, m := range moving {
		names = append(names, m.Name)
	}
	return names
}

// candidateHolds answers each interface once for each device it can have during the commit:
// those of both configurations, and the one that resolve gives its name now.
func candidateHolds(moving movingInterfaces, resolve func(name string) (string, error)) []heldInterface {
	var candidates []heldInterface
	for _, m := range moving {
		devices := slices.Clone(m.Devices)
		if device, err := resolve(m.Name); err == nil && !slices.Contains(devices, device) {
			devices = append(devices, device)
		}
		if len(devices) == 0 {
			devices = []string{m.Name} // It has no device yet, and a pattern can match the one it gets.
		}
		for _, device := range devices {
			candidates = append(candidates, heldInterface{Name: m.Name, Device: device})
		}
	}
	return candidates
}

// wantedAt answers where wanted puts h, and false when none of wanted takes its packets or
// reaches a next hop over it.
func wantedAt(wanted []wantedPlace, h heldInterface) (place, bool) {
	for _, want := range wanted {
		if h.steeredBy(want.InterfaceSpec) {
			return want.At, true
		}
	}
	return place{}, false
}

// steeredBy reports whether a policy on spec can take the packets of h: it names the interface,
// or the device of it. The zero spec is a policy with no interface.
func (h heldInterface) steeredBy(spec InterfaceSpec) bool {
	if h.Unread {
		return spec.Name == h.Name && spec.Wildcard == h.Wildcard
	}
	if spec.Name != "" && !spec.Wildcard {
		return spec.Name == h.Name || (h.Device != "" && spec.device() == h.Device)
	}
	if h.Device == "" {
		return false // No packet arrives on it.
	}
	return strings.HasPrefix(h.Device, spec.Name)
}

// matchedBy answers whether a rule that matches from can take the packets of h, and the match
// for those packets alone. The zero match is one for every interface. A rule matches devices,
// so the name in the configuration counts for nothing here: another device can have it.
func (h heldInterface) matchedBy(from firewall.MatchInputInterface) (firewall.MatchInputInterface, bool) {
	if h.Unread {
		own := firewall.MatchInputInterface{Name: cmp.Or(h.Device, h.Name), Wildcard: h.Wildcard}
		return from, from == own
	}
	if from.Name != "" && !from.Wildcard {
		return from, from.Name == h.Device
	}
	if h.Device == "" {
		return from, false // No packet arrives on it.
	}
	return firewall.MatchInputInterface{Name: h.Device}, strings.HasPrefix(h.Device, from.Name)
}

// heldTables answers tables with a rule in front of each marking rule that can take the
// packets of one of holds. It has the matches of that rule, for that interface alone, and
// jumps to the chain that drops. tables is left as it is, and is the answer when no rule
// can take such a packet. Numbers, routes and the rules of other interfaces are the same in
// both forms.
func heldTables(tables []firewall.Table, holds []heldInterface) []firewall.Table {
	if len(tables) == 0 {
		return tables
	}
	if len(holds) == 0 {
		return tables
	}
	table := tables[0]
	hook := table.Chains[0]
	terms := make([]firewall.Term, 0, len(hook.Terms)+len(holds))
	for i := range hook.Terms {
		terms = append(terms, holdTerms(&hook.Terms[i], holds)...)
		terms = append(terms, hook.Terms[i])
	}
	if len(terms) == len(hook.Terms) {
		return tables
	}
	hook.Terms = terms
	table.Chains = append(slices.Clone(table.Chains), holdChain())
	table.Chains[0] = hook
	return []firewall.Table{table}
}

// holdTerms answers the rules that go in front of term, and none for one that marks
// nothing.
func holdTerms(term *firewall.Term, holds []heldInterface) []firewall.Term {
	if !steers(term) {
		return nil
	}
	var arrival firewall.MatchInputInterface
	rest := term.Matches
	if len(rest) > 0 {
		if first, ok := rest[0].(firewall.MatchInputInterface); ok { // ruleTerms puts it first.
			arrival, rest = first, rest[1:]
		}
	}
	var from []firewall.MatchInputInterface
	for _, h := range holds {
		if match, ok := h.matchedBy(arrival); ok && !slices.Contains(from, match) {
			from = append(from, match)
		}
	}
	terms := make([]firewall.Term, 0, len(from))
	for i, match := range from {
		matches := make([]firewall.Match, 0, 1+len(rest))
		if match.Name != "" {
			matches = append(matches, match)
		}
		terms = append(terms, firewall.Term{
			Name:    holdTermName(term.Name, i, len(from)),
			Matches: append(matches, rest...),
			Actions: []firewall.Action{firewall.Jump{Target: holdChainName}},
			NFProto: term.NFProto,
		})
	}
	return terms
}

// steers reports whether a rule of the chain on the hook gives a packet a mark, itself or
// behind a guard.
func steers(term *firewall.Term) bool {
	return slices.ContainsFunc(term.Actions, func(action firewall.Action) bool {
		if _, marks := action.(firewall.SetMark); marks {
			return true
		}
		jump, jumps := action.(firewall.Jump)
		return jumps && strings.HasPrefix(jump.Target, guardChainPrefix)
	})
}

// holdChain drops everything but IPv6 multicast. The duplicate check of an address that
// returns during the hold needs that, and so do the solicitations of other hosts.
func holdChain() firewall.Chain {
	return firewall.Chain{Name: holdChainName, Terms: []firewall.Term{
		{
			Name:    holdChainName + "-multicast-ipv6",
			Matches: []firewall.Match{firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{allMulticastIPv6}}},
			Actions: []firewall.Action{firewall.Accept{}},
		},
		{Name: holdChainName + "-drop", Actions: []firewall.Action{firewall.Drop{}}},
	}}
}

// mergeHolds answers the interfaces of both lists, sorted by name. first wins for one that
// both have.
func mergeHolds(first, second []heldInterface) []heldInterface {
	merged := make([]heldInterface, 0, len(first)+len(second))
	for _, h := range slices.Concat(first, second) {
		if !holdsSame(merged, h) {
			merged = append(merged, h)
		}
	}
	slices.SortStableFunc(merged, func(a, b heldInterface) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Device, b.Device))
	})
	return merged
}

// holdsSame reports whether holds has the interface of h on the same device, whatever is known
// of its place.
func holdsSame(holds []heldInterface, h heldInterface) bool {
	return slices.ContainsFunc(holds, func(other heldInterface) bool {
		if other.Name != h.Name {
			return false
		}
		if other.Device != h.Device {
			return false
		}
		return other.Unread == h.Unread && other.Wildcard == h.Wildcard
	})
}

// holdsMember reports whether the interface a next-hop route names is one of holds. Its
// table must stay without a route then: the member can be in another network instance, and
// the kernel would send the packets of a policy there. member is empty for a route of the
// default instance, which names none.
func holdsMember(holds []heldInterface, member string) bool {
	if member == "" {
		return false
	}
	return slices.ContainsFunc(holds, func(h heldInterface) bool {
		return h.Name == member && !h.Wildcard
	})
}

// wantedPlace is an interface of a policy, and where the configuration puts it. Reached says
// that a next hop is behind it. Its spec then has the name alone, because the next-hop route
// asks for the device when it is written.
type wantedPlace struct {
	InterfaceSpec
	Reached bool
	At      place
}

// deviceNow answers the kernel name of an interface that is no pattern: the one its policy
// matches, or the one its next-hop route would name. The error says that it has none now.
func (w wantedPlace) deviceNow() (string, error) {
	if w.Reached {
		return iface.ResolveDevice(w.Name)
	}
	if w.Absent {
		return "", iface.ErrInterfaceNotFound
	}
	return w.device(), nil
}

// wantedPlaces lists the interfaces that the marking rules of policies match and those that
// lead to their next hops. tables holds the route table of each named network instance. A
// pattern, and a policy with no interface, are of the default instance: placePolicies
// refuses the others.
func wantedPlaces(policies []PolicyRoute, tables map[string]uint32) []wantedPlace {
	var wanted []wantedPlace
	add := func(spec InterfaceSpec, reached bool) {
		want := wantedPlace{InterfaceSpec: spec, Reached: reached, At: place{Instance: spec.Instance, Table: tables[spec.Instance]}}
		if !slices.Contains(wanted, want) {
			wanted = append(wanted, want)
		}
	}
	for i := range policies {
		policy := &policies[i]
		if !policySteers(policy) {
			continue
		}
		if len(policy.Interfaces) == 0 {
			add(InterfaceSpec{}, false)
			continue // Only a policy with an interface has a next hop over a member.
		}
		for _, spec := range policy.Interfaces {
			add(spec, false)
		}
		for j := range policy.Rules {
			if member := policy.Rules[j].Action.Member; member != "" {
				add(InterfaceSpec{Name: member, Instance: policy.Interfaces[0].Instance}, true)
			}
		}
	}
	return wanted
}

func policySteers(policy *PolicyRoute) bool {
	return slices.ContainsFunc(policy.Rules, func(rule PolicyRule) bool {
		return rule.Action.Type == ActionTable || rule.Action.Type == ActionNextHop || rule.Action.Type == ActionNetworkInstance
	})
}

// policiesOver names the policies that steer packets of h, and those that only reach a next
// hop over it.
func policiesOver(policies []PolicyRoute, h heldInterface) (steering, reaching []string) {
	for i := range policies {
		policy := &policies[i]
		if !policySteers(policy) {
			continue
		}
		specs := policy.Interfaces
		if len(specs) == 0 {
			specs = []InterfaceSpec{{}}
		}
		takes := func(spec InterfaceSpec) bool { return h.steeredBy(spec) && !policy.leavesOut(spec, h.Device) }
		if slices.ContainsFunc(specs, takes) {
			steering = append(steering, policy.Name)
			continue
		}
		over := func(rule PolicyRule) bool { return holdsMember([]heldInterface{h}, rule.Action.Member) }
		if slices.ContainsFunc(policy.Rules, over) {
			reaching = append(reaching, policy.Name)
		}
	}
	return steering, reaching
}

// outOfPlace answers each interface that policies steer packets of, or reach a next hop
// over, and that the kernel has in another place than the configuration of policies. One
// with no device is in no other place, and the device of a member is in no wrong one for a
// policy that leaves it out. tables is that of wantedPlaces.
func outOfPlace(kernel placeKernel, policies []PolicyRoute, tables map[string]uint32) ([]heldInterface, error) {
	wanted := wantedPlaces(policies, tables)
	if len(wanted) == 0 {
		return nil, nil
	}
	places, err := kernel.places()
	if err != nil {
		return nil, fmt.Errorf("read the network instances of the interfaces: %w", err)
	}
	excluded := excludedDevices(policies)
	var out []heldInterface
	look := func(name, device string, at place) {
		if at.Instance == "" && slices.Contains(excluded, device) {
			return
		}
		link, there := places[device]
		if !there {
			return
		}
		if link.Own { // No policy takes its packets (checkNamedInterfaces).
			return
		}
		if link.place == at {
			return
		}
		out = append(out, heldInterface{
			Name: name, Device: device, Is: link.place, Wanted: at, Up: link.Up,
			Ready: at.Instance == "" || places[at.Instance].place == at,
		})
	}
	for _, want := range wanted {
		if want.Name != "" && !want.Wildcard {
			// An interface with no device has no packets now.
			if device, err := want.deviceNow(); err == nil {
				look(want.Name, device, want.At)
			}
			continue
		}
		for device := range places {
			if strings.HasPrefix(device, want.Name) {
				look(device, device, want.At)
			}
		}
	}
	return mergeHolds(out, nil), nil
}

// allHeld answers a hold for each interface of policies, for a kernel that did not say where
// it has them. tables is that of wantedPlaces. One with no device is held only when it leads to
// a next hop, because no rule matches it.
func allHeld(policies []PolicyRoute, tables map[string]uint32) []heldInterface {
	var holds []heldInterface
	for _, want := range wantedPlaces(policies, tables) {
		h := heldInterface{Name: want.Name, Wildcard: want.Wildcard, Unread: true, Wanted: want.At}
		if want.Name != "" && !want.Wildcard {
			device, err := want.deviceNow()
			if err != nil && !want.Reached {
				continue
			}
			if err == nil && device != want.Name {
				h.Device = device
			}
		}
		holds = append(holds, h)
	}
	return mergeHolds(holds, nil)
}

// sameForm reports whether tables with either list of holds is the same ze_pr.
func sameForm(tables []firewall.Table, a, b []heldInterface) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(heldTables(tables, a), heldTables(tables, b))
}
