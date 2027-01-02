// Design: docs/architecture/firewall/README.md -- Structural Table equality for differential backend apply
// Related: accessor.go -- CloneTables
// Related: binding.go -- bindingEqual
// Related: model.go -- Table, Chain, Term, Set, Flowtable, CtHelper

package firewall

import (
	"reflect"
	"slices"
)

// Equal reports whether t, which runs, and other are the same desired firewall table
// configuration (including chains, terms, matches, actions, sets, flowtables,
// and conntrack helpers) on the same devices, treating nil and empty slices as
// equal and comparing Log optional pointer leaves by value. A flowtable device
// that went since t was written is no difference, and one that came back is, so
// the running table MUST be the receiver (bindingEqual).
func (t Table) Equal(other Table) bool {
	if t.Name != other.Name {
		return false
	}
	if t.Family != other.Family {
		return false
	}
	if !slices.EqualFunc(t.Chains, other.Chains, chainEqual) {
		return false
	}
	if !slices.EqualFunc(t.Sets, other.Sets, setEqual) {
		return false
	}
	if !slices.EqualFunc(t.Flowtables, other.Flowtables, flowtableEqual) {
		return false
	}
	if !slices.Equal(t.CtHelpers, other.CtHelpers) {
		return false
	}
	if !bindingEqual(t.Binding, other.Binding) {
		return false
	}
	if !tableUsesTopology(t) && !tableUsesTopology(other) {
		return true
	}
	return networkTopologyEqual(t.Topology, other.Topology)
}

// tableUsesTopology reports whether any term in t inspects NetworkTopology
// during dataplane lowering (interface-group set lookup, input-interface, or
// input/output-network-instance matches). Tables without such matches lower
// identically regardless of topology changes on unrelated network instances.
func tableUsesTopology(t Table) bool {
	for i := range t.Chains {
		for j := range t.Chains[i].Terms {
			for _, m := range t.Chains[i].Terms[j].Matches {
				switch v := m.(type) {
				case MatchInputInterface, MatchInputNetworkInstance, MatchOutputNetworkInstance:
					return true
				case MatchInSet:
					if v.MatchField == SetFieldInputIface {
						return true
					}
				}
			}
		}
	}
	return false
}

func networkTopologyEqual(a, b *NetworkTopology) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil {
		return len(b.Instances) == 0 && len(b.DefaultInterfaces) == 0
	}
	if b == nil {
		return len(a.Instances) == 0 && len(a.DefaultInterfaces) == 0
	}
	if !slices.Equal(a.DefaultInterfaces, b.DefaultInterfaces) {
		return false
	}
	return slices.EqualFunc(a.Instances, b.Instances, func(x, y NetworkInstanceTopology) bool {
		return x.Name == y.Name && x.TableID == y.TableID && slices.Equal(x.Members, y.Members)
	})
}

func chainEqual(a, b Chain) bool {
	if a.Name != b.Name {
		return false
	}
	if a.IsBase != b.IsBase {
		return false
	}
	if a.Type != b.Type {
		return false
	}
	if a.Hook != b.Hook {
		return false
	}
	if a.Priority != b.Priority {
		return false
	}
	if a.Policy != b.Policy {
		return false
	}
	return slices.EqualFunc(a.Terms, b.Terms, termEqual)
}

func termEqual(a, b Term) bool {
	if a.Name != b.Name {
		return false
	}
	if a.SuppressCounter != b.SuppressCounter {
		return false
	}
	if a.NFProto != b.NFProto {
		return false
	}
	if !slices.EqualFunc(a.Matches, b.Matches, matchEqual) {
		return false
	}
	return slices.EqualFunc(a.Actions, b.Actions, actionEqual)
}

func setEqual(a, b Set) bool {
	if a.Name != b.Name {
		return false
	}
	if a.Type != b.Type {
		return false
	}
	if a.Flags != b.Flags {
		return false
	}
	if a.Size != b.Size {
		return false
	}
	if a.Timeout != b.Timeout {
		return false
	}
	if a.RawIntervals != b.RawIntervals {
		return false
	}
	if a.GroupName != b.GroupName {
		return false
	}
	return slices.Equal(a.Elements, b.Elements)
}

func flowtableEqual(a, b Flowtable) bool {
	if a.Name != b.Name {
		return false
	}
	if a.Hook != b.Hook {
		return false
	}
	if a.Priority != b.Priority {
		return false
	}
	return slices.Equal(a.Devices, b.Devices)
}

func matchEqual(a, b Match) bool {
	if a == nil {
		return b == nil
	}
	if b == nil {
		return false
	}
	ta, tb := reflect.TypeOf(a), reflect.TypeOf(b)
	if ta != tb {
		return false
	}
	switch va := a.(type) {
	case MatchSourceAddress:
		vb, ok := b.(MatchSourceAddress)
		return ok && slices.Equal(va.Prefixes, vb.Prefixes)
	case MatchDestinationAddress:
		vb, ok := b.(MatchDestinationAddress)
		return ok && slices.Equal(va.Prefixes, vb.Prefixes)
	case MatchSourcePort:
		vb, ok := b.(MatchSourcePort)
		return ok && slices.Equal(va.Ranges, vb.Ranges)
	case MatchDestinationPort:
		vb, ok := b.(MatchDestinationPort)
		return ok && slices.Equal(va.Ranges, vb.Ranges)
	}
	if ta.Comparable() {
		return a == b
	}
	return reflect.DeepEqual(a, b)
}

func actionEqual(a, b Action) bool {
	if a == nil {
		return b == nil
	}
	if b == nil {
		return false
	}
	ta, tb := reflect.TypeOf(a), reflect.TypeOf(b)
	if ta != tb {
		return false
	}
	if va, ok := a.(Log); ok {
		vb, okB := b.(Log)
		if !okB {
			return false
		}
		if va.Prefix != vb.Prefix {
			return false
		}
		if !ptrEqual(va.Level, vb.Level) {
			return false
		}
		if !ptrEqual(va.Group, vb.Group) {
			return false
		}
		return ptrEqual(va.Snaplen, vb.Snaplen)
	}
	if ta.Comparable() {
		return a == b
	}
	return reflect.DeepEqual(a, b)
}

func ptrEqual[T comparable](a, b *T) bool {
	if a == nil {
		return b == nil
	}
	if b == nil {
		return false
	}
	return *a == *b
}
