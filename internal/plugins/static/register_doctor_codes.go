// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/plugins/static.

package static

import "github.com/ze-software/ze/internal/core/diagnostic"

const exampleDoctorJSON = "ze doctor '|' json"

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        doctorCodeInterfaceNexthopNoBackend,
		Title:       "Static interface next-hop has no iface backend",
		Description: "A static route forwards over an interface-only next-hop (no gateway address) but the config declares no `interface { backend ... }` stanza. The next-hop interface name cannot be resolved to an ifindex at runtime, so the static section fails to load. Add an interface backend, or give the next-hop a gateway address.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-static-interface-nexthop-no-backend"},
	},
	{
		Code:        doctorCodeRouteSkipped,
		Title:       "Static route skipped (rest of section kept programmed)",
		Description: "The running static plugin could not program one or more routes (an absent device, an absent interface backend, an unresolvable next-hop, or a VPP that did not answer) and skipped them so the rest of the static section stayed programmed. A skipped prefix is unrouted until its dependency appears, except when VPP did not answer: VPP can then still have the route. Ze tries the route again at the next commit that changes a static route, a routing table, BFD or an interface, and when VPP reconnects if the route is in a named table. It clears once it programs. Run `show rib static | skipped` to see which prefixes are skipped and why, then fix the offending next-hop or create the missing device or interface backend.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-static-route-skipped"},
	},
	{
		Code:        doctorCodeVPPChannel,
		Title:       "Static named-table route cannot open VPP channel",
		Description: "The configuration selects `interface { backend vpp; }`, so named-table static routes must be programmed into VPP and never fall back to the Linux kernel. Opening a GoVPP API channel failed (VPP is not connected, no VPP connector is active in this process, or the binary was built without `ze_vpp`). Main-table static routes continue to reach the FIB through the Loc-RIB. Check VPP readiness with `ze show doctor` and `ze show errors`, then re-apply once VPP is connected.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-static-vpp-channel"},
	},
	{
		Code:        doctorCodeVPPTimeout,
		Title:       "VPP did not answer for a static route in a named table",
		Description: "VPP accepted a request for a static route in a named table and did not answer in time (`ze.vpp.reply-timeout`, 10 seconds by default). Ze does not know if VPP has the route. Ze then sends no other static route in the same commit, so that one silent VPP does not hold the commit for one timeout per route: `show rib static | skipped` lists the routes that wait. Main-table static routes are not affected. Ze sends the routes again at the next commit that changes a static route, a routing table, BFD or an interface, and when VPP reconnects. To send them now, check that VPP answers (`vppctl show version`), then run `ze request plugin restart static`. The warning goes away when VPP confirms the routes.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-static-vpp-timeout"},
	},
	{
		Code:        doctorCodeStaticBFD,
		Title:       "Static route next hop running without BFD",
		Description: "A static route next hop opted into BFD, but the BFD service refused to open a session for it when the route applied (for example, an IPv6 next hop while `bfd { bind-v6 false }` is set, or an authentication mismatch with an existing session to the same neighbor). The next hop stays active without BFD monitoring until the cause is corrected and the route is re-applied. Inspect BFD sessions with `ze show bfd` or apply the fix command named in the warning, then commit.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-static-bfd-untracked"},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: static: doctor code registration refused: " + err.Error())
		}
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: doctorCodeVPPChannel}); err != nil {
		panic("BUG: static: event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: doctorCodeVPPTimeout}); err != nil {
		panic("BUG: static: event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: doctorCodeStaticBFD}); err != nil {
		panic("BUG: static: event code registration refused: " + err.Error())
	}
}
