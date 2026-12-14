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
}

// InterfaceSpec identifies an interface to match, optionally with wildcard.
type InterfaceSpec struct {
	Name     string
	Wildcard bool
}

// PolicyRule is a single rule within a policy route.
// Order controls evaluation sequence (lower values first).
type PolicyRule struct {
	Name   string
	Order  uint32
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

// PolicyActionType identifies the action to take for matching packets.
type PolicyActionType uint8

const (
	ActionAccept PolicyActionType = iota + 1
	ActionDrop
	ActionTable
	ActionNextHop
)

// PolicyAction describes what to do with matching packets.
type PolicyAction struct {
	Type    PolicyActionType
	Table   uint32
	NextHop netip.Addr
	TCPMSS  uint16
}
