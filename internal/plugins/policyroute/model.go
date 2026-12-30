// Design: docs/architecture/policyroute/policy-routing.md -- rule and mark data types

package policyroute

import (
	"net/netip"

	"github.com/ze-software/ze/internal/component/firewall"
)

// PolicyRoute is a named policy applied to ingress interfaces.
type PolicyRoute struct {
	Name       string
	Interfaces []InterfaceSpec
	Rules      []PolicyRule
	// Excluded lists the devices of members of a network instance that an interface of the
	// default instance in Interfaces fits. The policy leaves out their packets. An install fills
	// it (excludeMembers), and the verify leaves it empty.
	Excluded []string
}

// InterfaceSpec identifies an interface to match, optionally with wildcard. Instance names
// the named network instance that lists the interface, and is empty for the default one
// (placePolicies).
//
// An install fills Device and Absent (bindDevices), and the verify leaves them empty. Device
// is the kernel name of an interface whose name in the configuration is another one, so the
// spec of any other interface stays as it was parsed. Absent says that no device has the
// interface now: its policy matches no packet of it. A pattern has neither, because the kernel
// compares it with the names of its devices.
type InterfaceSpec struct {
	Name     string
	Wildcard bool
	Instance string
	Device   string
	Absent   bool
}

// device answers the kernel name of an interface that is no pattern, and an empty one when no
// device has it.
func (s InterfaceSpec) device() string {
	if s.Absent {
		return ""
	}
	if s.Device != "" {
		return s.Device
	}
	return s.Name
}

// band answers where the routing rules for packets of this interface go.
func (s InterfaceSpec) band() ruleBand {
	if s.Instance != "" {
		return bandMember
	}
	return bandDefault
}

// PolicyRule is a single rule within a policy route. A packet meets the rules in the order of
// PolicyRoute.Rules, which is the order the operator wrote.
type PolicyRule struct {
	Name   string
	Match  PolicyMatch
	Action PolicyAction
}

// ResolvedPolicyMatch holds the resolved per-family matches and table sets for
// one policy rule after resolving address and port policy groups against a
// delivered policy section (sets.go).
//
// All fields are value types comparable by reflect.DeepEqual so
// policiesUnchanged detects any group-membership change while skipping
// reinstalls for unrelated policy edits.
type ResolvedPolicyMatch struct {
	Resolved   bool
	HasAddr    bool
	SurviveV4  bool
	SurviveV6  bool
	V4Addr     []firewall.Match
	V6Addr     []firewall.Match
	DestPort   firewall.Match
	SourcePort firewall.Match
	Sets       []firewall.Set
}

// PolicyMatch describes a packet match criterion.
//
// SourceAddresses and DestinationAddresses carry the ordered address leaf-list
// members (prefixes, bare hosts, @address-group references, or none). Resolved
// carries the lowered per-family matches and named/empty sets produced by
// resolvePolicyGroups (sets.go).
type PolicyMatch struct {
	SourceAddresses           []string
	DestinationAddresses      []string
	SourceAddressPresent      bool
	DestinationAddressPresent bool
	SourcePort                string
	DestinationPort           string
	Protocol                  string
	TCPFlags                  string
	Resolved                  ResolvedPolicyMatch
}

// PolicyDisposition identifies how a policy rule ends evaluation in ze_pr.
type PolicyDisposition uint8

const (
	DispositionUnspecified PolicyDisposition = iota
	DispositionAccept
	DispositionDrop
	DispositionContinue
)

// PolicyActionType identifies the optional routing target selected by a rule.
type PolicyActionType uint8

const (
	ActionNone PolicyActionType = iota
	ActionTable
	ActionNextHop
	ActionNetworkInstance
)

// PolicyAction describes what to do with matching packets.
type PolicyAction struct {
	Type            PolicyActionType
	Disposition     PolicyDisposition
	Table           uint32
	NextHop         netip.Addr
	NetworkInstance string
	// Member is the interface that leads to NextHop in a named network instance, and empty
	// in the default one (placePolicies).
	Member string
	TCPMSS uint16
}
