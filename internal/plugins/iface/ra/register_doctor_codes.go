// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/plugins/iface/ra.

package ifacera

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorIfaceRASend          = "doctor-iface-ra-send"
	codeDoctorIfaceRADefaultRoutes = "doctor-iface-ra-default-routes"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        doctorCodeRAForwarding,
		Title:       "Router Advertisements sent while IPv6 forwarding is off",
		Description: "A unit sends Router Advertisements (interface ... unit ... ipv6 router-advertisement enabled true) while net.ipv6.conf.<device>.forwarding is 0. Hosts on that link autoconfigure and install a default route through Ze, and the kernel then drops the off-link traffic they send, so the link looks configured and carries nothing. Set ipv6 forwarding true on the advertising unit, or set the sysctl through a profile. Ze reports this state and never changes it, because a kernel change outside declared config would hide the real setting. Advertising with forwarding off is deliberate in one case: router-lifetime 0, which says Ze is not a default router and advertises prefixes only.",
		Examples:    []string{"ze doctor '|' json", "ze show diagnostic doctor-iface-ra-forwarding"},
	},
	{
		Code:        codeDoctorIfaceRASend,
		Title:       "Router Advertisement packet could not be sent",
		Description: "Writing an IPv6 Router Advertisement packet to the ICMPv6 socket on a configured interface failed. Hosts on the link did not receive the periodic or solicited advertisement, which can delay SLAAC addressing, default-router discovery, or RDNSS updates. Check interface link state with `ze show interface | limit name <interface> | extensive` and inspect errors with `ze show doctor`.",
		Examples:    []string{"ze show doctor", "ze show errors", "ze show interface", "ze show diagnostic " + codeDoctorIfaceRASend},
	},
	{
		Code:  codeDoctorIfaceRADefaultRoutes,
		Title: "IPv6 default routes not read, so the Router Lifetime may be wrong",
		Description: "A LAN that numbers from a delegated prefix advertises Ze as a default router only while the main " +
			"routing table of Linux, or the table of its network instance, holds an IPv6 default route through its " +
			"WAN (RFC 7084 G-4, G-5). Ze cannot read that table. Until it can, it keeps the routes it last read, so hosts may keep a default route through a WAN that " +
			"is lost, or get none after the WAN is back. If the table was never read, the Router Lifetime is 0 and hosts " +
			"use no default route through Ze. Ze tries again by itself, at most 32 seconds apart, and the warning goes " +
			"once a read succeeds. The warning carries the cause: too many open files is a limit of open files, and " +
			"cannot allocate memory is a lack of memory.",
		Examples: []string{"ze show doctor", fixDefaultRoutesUnread, "ze show diagnostic " + codeDoctorIfaceRADefaultRoutes},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: ifacera: doctor code registration refused: " + err.Error())
		}
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorIfaceRASend}); err != nil {
		panic("BUG: ifacera: ra-send event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorIfaceRADefaultRoutes}); err != nil {
		panic("BUG: ifacera: default-routes event code registration refused: " + err.Error())
	}
}
