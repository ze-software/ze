// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- the numbers of Ze's SPD and SAs in VPP
// Related: vpp.go -- allocSadID takes the SA numbers
// Related: vpp_policy.go -- ensureSPDCreated makes the SPD

package dataplane

// The numbers that Ze gives its SPD and its SAs in VPP. VPP gives neither a name, and
// lets its client choose the number, so the number is the only mark of Ze on them. Ze
// runs only its own VPP, where no other program makes an SPD or an SA.
//
// They MUST stay the same in later releases: VPP runs on when ze is killed, and the next
// ze can be another release that carries the same VPP.
//
// SPDs and SAs have separate numbers in VPP, so the two may overlap. Both are below
// 2147483648, because the VPP CLI prints an SPD number as a signed one, and the ikev2
// plugin of VPP starts its SAs there.
const (
	// VPPSPDID is the number of Ze's one SPD.
	VPPSPDID uint32 = 1_000_000_000

	// VPPSADIDFirst and VPPSADIDLast are the two ends of the range of Ze's SAs, both
	// usable. An SA outside the range is not Ze's.
	VPPSADIDFirst uint32 = 1_000_000_000
	VPPSADIDLast  uint32 = 1_999_999_999
)
