// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- SPD dispositions: the rules that outlive ze
// Detail: leave_rules_linux.go -- what stays in the Linux kernel
// Detail: vpp_leave_rules.go -- what stays in VPP
// Related: takeover.go -- TunnelTakeover, how the next engine takes over what stays

package dataplane

// RulesLeaver is implemented by a backend whose rules can stay in force without an engine, so
// that the traffic of a tunnel is dropped, and not sent in the clear, until the next engine has
// its own rules in (the Linux kernel, VPP). A backend without it loses its rules at every end.
type RulesLeaver interface {
	// LeaveRules makes the rules of IPsec stay from now on. The engine MUST call it before it
	// stops its first peer, and MUST call Close after it. In between each removal of something
	// that stays answers nil and changes nothing, whichever goroutine asks for it, because the
	// engine has ended its own use of it. Close then leaves the same.
	//
	// In the Linux kernel every policy of IPsec stays but the entries of XFRM interfaces, and
	// each SA still goes: a tunnel entry without an SA drops. In VPP the SAs stay too, because
	// a tunnel entry needs one there. An entry of OSPFv3 is not one of IPsec.
	//
	// It cannot be taken back. Safe for concurrent use.
	LeaveRules()
	// LeaveOldRules is LeaveRules for an engine that was never in service and can have found old
	// rules, as after a refused first commit. The dataplane then holds the rules from before this
	// engine, the removed ones among them, and no other: what drops comes back before what lets
	// packets pass, and the rules of this engine go last. In the Linux kernel the forwarding
	// default of before is back too. The old SAs do not come back, so an old tunnel drops its
	// traffic. An error names what the dataplane refused. Everything else is done then.
	//
	// It answers false, and changes nothing, when the dataplane had no old rule. The engine MUST
	// then take its own rules out as at a stop.
	LeaveOldRules() (stays bool, err error)
	// StopLeavesRules reports whether the rules stay also when Ze was told to stop. That is so
	// where the dataplane ends with Ze, because nothing forwards after it.
	StopLeavesRules() bool
}
