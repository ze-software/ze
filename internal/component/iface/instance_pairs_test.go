// Design: docs/architecture/iface/management.md -- settings of one interface that depend on another one
// Related: instance_pairs.go -- the checks this file judges

package iface

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// redHolds is a `network` root whose instance red has the interfaces of names, a JSON list.
func redHolds(names string) string {
	return `{"network":{"instance":{"red":{"table":"1001","interface":` + names + `}}}}`
}

const (
	pairDonor = `{"interface":{
		"dummy":{"dum0":{"unit":{
			"0":{"ipv4":{"address":["192.0.2.1/32"]}},
			"7":{"vlan-id":"7","ipv4":{"address":["192.0.2.7/32"]}}}}},
		"ethernet":{"eth0":{"unit":{"0":{"ipv4":{"unnumbered":"dum0"}}}}}}}`
	pairDonorVLAN = `{"interface":{
		"dummy":{"dum0":{"unit":{
			"0":{"ipv4":{"address":["192.0.2.1/32"]}},
			"7":{"vlan-id":"7","ipv4":{"address":["192.0.2.7/32"]}}}}},
		"ethernet":{"eth0":{"unit":{"0":{"ipv4":{"unnumbered":"dum0","unnumbered-source":"192.0.2.7"}}}}}}}`
	pairLoopback = `{"interface":{
		"loopback":{"unit":{"0":{"ipv4":{"address":["192.0.2.1/32"]}}}},
		"ethernet":{"eth0":{"unit":{"0":{"ipv4":{"unnumbered":"loopback"}}}}}}}`
	pairDelegation = `{"interface":{
		"pppoe-client":{"wan0":{"source-interface":"eth9",
			"authentication":{"username":"user","password":"pass"},
			"ipv6":{"enabled":"true","dhcpv6":{"enabled":"true","pd":{"length":"56"}}}}},
		"ethernet":{"lan0":{"unit":{"20":{"vlan-id":"20","ipv6":{"delegated-prefix":{"wan0":{"subnet-id":"1"}}}}}}}}}`
	pairDelegationDisabled = `{"interface":{
		"pppoe-client":{"wan0":{"source-interface":"eth9",
			"authentication":{"username":"user","password":"pass"},
			"ipv6":{"enabled":"true","dhcpv6":{"enabled":"true","pd":{"length":"56"}}}}},
		"ethernet":{"lan0":{"unit":{"20":{"vlan-id":"20","disable":"","ipv6":{"delegated-prefix":{"wan0":{"subnet-id":"1"}}}}}}}}}`
	pairBridge = `{"interface":{"backend":"kernel","ethernet":{"eth0":{}},"bridge":{"br0":{"member":["eth0"]}}}}`
	pairBond   = `{"interface":{"ethernet":{"eth0":{}},"bond":{"bond0":{"member":["eth0"]}}}}`
)

// VALIDATES: AC-1, AC-2: two interfaces that one setting ties together are in one network
// instance, and a port of a bridge or a bond is in none. The refusal names the setting and both
// places. The unit of the donor that holds the picked address decides, not the donor.
// PREVENTS: a unit that borrows an address, or takes a prefix, that is routed in another
// instance, and an interface that two devices claim.
//
// MUTATION: drop the call of refuseDonor, refuseDelegation or refuseInstancePorts from
// verifyInstancePairs, and the refused cases of that rule pass. Drop the loop over cfg.Bond, and
// the port of a bond passes. Compare the donor by its entry in refuseDonor, and "the VLAN of the
// donor" cases change sides. Drop the loopback lines of placedUnits, and that case passes.
func TestInstancePairsStayTogether(t *testing.T) {
	const (
		unnumbered = "interface ethernet eth0 unit 0 ipv4 unnumbered"
		delegated  = "interface ethernet lan0 unit 20 ipv6 delegated-prefix wan0"
	)
	for _, tc := range []struct {
		name, interfaces, members string
		problem, fix              string
	}{
		{name: "donor and borrower in one", interfaces: pairDonor, members: `["dum0","eth0"]`},
		{name: "donor and borrower in none", interfaces: pairDonor, members: `["eth5"]`},
		{
			name: "borrower alone", interfaces: pairDonor, members: `["eth0"]`,
			problem: unnumbered + `: the unit is in network instance red, and interface "dum0" that lends the address is in the default network instance`,
			fix:     "delete " + unnumbered,
		},
		{
			name: "donor alone", interfaces: pairDonor, members: `["dum0"]`,
			problem: unnumbered + `: the unit is in the default network instance, and interface "dum0" that lends the address is in network instance red`,
			fix:     "delete " + unnumbered,
		},
		{name: "the VLAN of the donor lends", interfaces: pairDonorVLAN, members: `["dum0.7","eth0"]`},
		{
			name: "the VLAN of the donor is outside", interfaces: pairDonorVLAN, members: `["dum0","eth0"]`,
			problem: unnumbered + `: the unit is in network instance red, and interface "dum0.7" that lends the address is in the default network instance`,
			fix:     "delete " + unnumbered,
		},
		{
			name: "loopback lends", interfaces: pairLoopback, members: `["eth0"]`,
			problem: unnumbered + `: the unit is in network instance red, and interface "loopback" that lends the address is in the default network instance`,
			fix:     "delete " + unnumbered,
		},
		{name: "client and unit in one", interfaces: pairDelegation, members: `["lan0.20","wan0"]`},
		{name: "client and unit in none", interfaces: pairDelegation, members: `["lan0"]`},
		{name: "disabled unit", interfaces: pairDelegationDisabled, members: `["wan0"]`},
		{
			name: "client alone", interfaces: pairDelegation, members: `["lan0","wan0"]`,
			problem: delegated + `: the unit is in the default network instance, and interface "wan0" that gets the prefix is in network instance red`,
			fix:     "delete " + delegated,
		},
		{
			name: "unit alone", interfaces: pairDelegation, members: `["lan0.20"]`,
			problem: delegated + `: the unit is in network instance red, and interface "wan0" that gets the prefix is in the default network instance`,
			fix:     "delete " + delegated,
		},
		{name: "a bridge is a member", interfaces: pairBridge, members: `["br0"]`},
		{
			name: "a port of a bridge", interfaces: pairBridge, members: `["br0","eth0"]`,
			problem: `network instance red interface eth0: interface "eth0" is a port of bridge br0`,
			fix:     "delete network instance red interface eth0",
		},
		{name: "a bond is a member", interfaces: pairBond, members: `["bond0"]`},
		{
			name: "a port of a bond", interfaces: pairBond, members: `["eth0"]`,
			problem: `network instance red interface eth0: interface "eth0" is a port of bond bond0`,
			fix:     "delete network instance red interface eth0",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := verifyInstancePairs(parsedConfig(t, tc.interfaces, redHolds(tc.members)))
			if tc.problem == "" {
				require.NoError(t, err)
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator refusal, got %v", err)
			assert.Equal(t, tc.problem, refusal.Problem())
			assert.Equal(t, tc.fix, refusal.Fix())
		})
	}
	assert.NoError(t, verifyInstancePairs(nil))
	assert.NoError(t, verifyInstancePairs(parsedConfig(t, pairDonor, networkNone)), "no named instance")
}

// VALIDATES: two instances are two places, so a pair over both is refused too.
// PREVENTS: a check that asks only whether each interface is in some named instance.
//
// MUTATION: compare membership and not the instance in refuseDonor, and this passes.
func TestInstancePairOverTwoInstances(t *testing.T) {
	err := verifyInstancePairs(parsedConfig(t, pairDonor,
		`{"network":{"instance":{"red":{"table":"1001","interface":["eth0"]},"blue":{"table":"1002","interface":["dum0"]}}}}`))
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "want an operator refusal, got %v", err)
	assert.Equal(t, `interface ethernet eth0 unit 0 ipv4 unnumbered: the unit is in network instance red,`+
		` and interface "dum0" that lends the address is in network instance blue`, refusal.Problem())
}

// VALIDATES: `ze config validate`, and the check before a start, ask verifyInstancePairs.
// PREVENTS: a rule that only its own test calls.
//
// MUTATION: drop the call of verifyInstancePairs from verifyIfaceConfig, and the refusal is
// another one or none.
func TestVerifyIfaceConfigJudgesInstancePairs(t *testing.T) {
	err := verifyIfaceConfig([]sdk.ConfigSection{
		{Root: configRootInterface, Data: pairBridge},
		{Root: networkinstance.ConfigRoot, Data: redHolds(`["eth0"]`)},
	})
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "want an operator refusal, got %v", err)
	assert.Equal(t, `network instance red interface eth0: interface "eth0" is a port of bridge br0`, refusal.Problem())
}
