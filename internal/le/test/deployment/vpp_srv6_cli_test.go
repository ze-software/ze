// Design: docs/architecture/testing/interop.md -- BGP over the ports of a real VPP
// Related: vppifacebgpsrv6.go -- live VPP CLI SRv6 policy and steering checks

package testdeployment

import (
	"net/netip"
	"strings"
	"testing"
)

// VALIDATES: checkVPPSRv6CLIState accepts a valid encapsulating VPP SR policy
// and matching L3 steering entry whose BSID lies inside the configured locator
// prefix (excluding host offset 0 and the Service SID), and rejects any policy
// or steering entry that violates those bounds or fails to parse.
// PREVENTS: a bgp-srv6-change proof accepting a BSID outside the configured
// locator, a host-offset-0 BSID, a reused Service SID, non-encap policy, or
// empty/malformed VPP CLI output.
func TestCheckVPPSRv6CLIState(t *testing.T) {
	wantPrefix := netip.MustParsePrefix(bgpLearnedPort)
	locator := netip.MustParsePrefix(bgpSRv6LocatorNet)
	wantSID := netip.MustParseAddr(bgpServiceSID)
	validBSID := locator.Addr().Next().String()
	const outsideBSID = "fd00:94::1"

	const validPolicies = `SR policies:
[0].-	BSID: 2001:db8:96::1
	Behavior: Encapsulation
	Type: Default
	FIB table: 0
	Segment Lists:
  	[0].- < 2001:db8:5::1, > weight: 1
-----------
`
	const validSteering = `SR steering policies:
Traffic		SR policy BSID
L3 203.0.113.0/24	via sr policy BSID 2001:db8:96::1
`

	if err := checkVPPSRv6CLIState(validPolicies, validSteering, wantPrefix, locator, wantSID); err != nil {
		t.Fatalf("positive control failed: %v", err)
	}

	// Verify case-insensitive "SR policy BSID" and table annotation variants.
	const steeringWithTable = `SR steering policies:
Traffic		SR policy BSID
L3 203.0.113.0/24 (table 0)	via SR policy BSID 2001:db8:96::1
`
	if err := checkVPPSRv6CLIState(validPolicies, steeringWithTable, wantPrefix, locator, wantSID); err != nil {
		t.Fatalf("positive control with table annotation failed: %v", err)
	}

	// Real VPP v26.06 emits trailing ", \b\b " inside segment lists to erase the
	// last comma on a terminal, and prints steering entries as `L3 <prefix>\t<bsid>`.
	policiesWithBackspaces := strings.Replace(validPolicies, "< 2001:db8:5::1, >", "< 2001:db8:5::1, \b\b >", 1)
	const vpp26Steering = "SR steering policies:\nTraffic\t\tSR policy BSID\nL3 203.0.113.0/24\t2001:db8:96::1\n"
	if err := checkVPPSRv6CLIState(policiesWithBackspaces, vpp26Steering, wantPrefix, locator, wantSID); err != nil {
		t.Fatalf("positive control with VPP v26.06 CLI format failed: %v", err)
	}

	cases := []struct {
		name     string
		policies string
		steering string
		wantSID  netip.Addr
	}{
		{
			name:     "empty-policies",
			policies: "SR policies:\n",
			steering: validSteering,
			wantSID:  wantSID,
		},
		{
			name:     "empty-steering",
			policies: validPolicies,
			steering: "SR steering policies:\nTraffic\t\tSR policy BSID\n",
			wantSID:  wantSID,
		},
		{
			name:     "policy-bsid-outside-locator",
			policies: strings.ReplaceAll(validPolicies, validBSID, outsideBSID),
			steering: strings.ReplaceAll(validSteering, validBSID, outsideBSID),
			wantSID:  wantSID,
		},
		{
			name:     "policy-bsid-locator-network-addr",
			policies: strings.ReplaceAll(validPolicies, validBSID, locator.Addr().String()),
			steering: strings.ReplaceAll(validSteering, validBSID, locator.Addr().String()),
			wantSID:  wantSID,
		},
		{
			name:     "policy-bsid-equals-service-sid-in-locator",
			policies: strings.ReplaceAll(validPolicies, bgpServiceSID, validBSID),
			steering: validSteering,
			wantSID:  netip.MustParseAddr(validBSID),
		},
		{
			name:     "policy-inline-not-encap",
			policies: strings.ReplaceAll(validPolicies, "Encapsulation", "SRH insertion"),
			steering: validSteering,
			wantSID:  wantSID,
		},
		{
			name:     "policy-wrong-sid",
			policies: strings.ReplaceAll(validPolicies, bgpServiceSID, "2001:db8:5::2"),
			steering: validSteering,
			wantSID:  wantSID,
		},
		{
			name:     "steering-bsid-outside-locator",
			policies: validPolicies,
			steering: strings.ReplaceAll(validSteering, validBSID, outsideBSID),
			wantSID:  wantSID,
		},
		{
			name:     "steering-bsid-unknown-in-locator",
			policies: validPolicies,
			steering: strings.ReplaceAll(validSteering, validBSID, "2001:db8:96::2"),
			wantSID:  wantSID,
		},
		{
			name:     "steering-wrong-prefix",
			policies: validPolicies,
			steering: strings.ReplaceAll(validSteering, bgpLearnedPort, "198.51.100.0/24"),
			wantSID:  wantSID,
		},
		{
			name:     "malformed-steering-no-bsid",
			policies: validPolicies,
			steering: "L3 203.0.113.0/24\tvia sr policy index 0\n",
			wantSID:  wantSID,
		},
		{
			name:     "extra-policy",
			policies: validPolicies + "[1].-\tBSID: 2001:db8:96::2\n\tBehavior: Encapsulation\n\t[0].- < 2001:db8:5::1, > weight: 1\n",
			steering: validSteering,
			wantSID:  wantSID,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := checkVPPSRv6CLIState(tc.policies, tc.steering, wantPrefix, locator, tc.wantSID); err == nil {
				t.Fatalf("case %s unexpectedly passed", tc.name)
			}
		})
	}
}
