// Design: docs/research/vpp-deployment-reference.md -- VPP interface backend registration
// Overview: ifacevpp.go -- VPP Backend implementation

package ifacevpp

import (
	"time"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

// backendVPP is the name this plugin answers to: the value of the `interface
// backend` config leaf, the health check name, and the Component every doctor
// check reports under.
const backendVPP = "vpp"

// replyLimit answers the longest wait for one answer of VPP: the reply limit the
// connector sets on each channel, or the limit of an LCP read when that is longer.
func replyLimit() time.Duration {
	return max(vppcomp.ReplyTimeout(), lcpPairReadTimeout)
}

// init registers compile-time values only, so a refusal (a duplicate backend
// or check name, a malformed check) is a Ze defect no config can reach.
func init() {
	if err := iface.RegisterBackend(backendVPP, openLiveVPPBackend); err != nil {
		panic("BUG: iface-vpp: backend registration failed: " + err.Error())
	}
	if err := iface.RegisterBackendReplyLimit(backendVPP, replyLimit); err != nil {
		panic("BUG: iface-vpp: reply limit registration failed: " + err.Error())
	}
	RegisterHealthCheck()
	if err := registerDoctorChecks(); err != nil {
		panic("BUG: iface-vpp: doctor check registration failed: " + err.Error())
	}
	if err := vppcomp.RegisterInterfaceRoleProvider(interfaceRoleProviderName, interfaceRoleUsages); err != nil {
		panic("BUG: iface-vpp: interface role provider registration failed: " + err.Error())
	}
	if err := vppcomp.RegisterPresenceCheck("iface-vpp", checkVPPInterfacesPresent); err != nil {
		panic("BUG: iface-vpp: presence check registration failed: " + err.Error())
	}
	if err := vppcomp.RegisterRecoveryCondition("iface-vpp-ports", checkVPPRecoveryPorts); err != nil {
		panic("BUG: iface-vpp: port recovery condition registration failed: " + err.Error())
	}
	owner, err := vppcomp.RegisterLinkRaiser(ifaceLinkOwnerName, raiseInterfaceLink)
	if err != nil {
		panic("BUG: iface-vpp: link raiser registration failed: " + err.Error())
	}
	ifaceLinkOwner = owner
	// Registered only in the ze_vpp-gated VPP interface plugin so !ze_vpp builds
	// hold no phantom ConfigReads claims for the VPP/FIB-VPP schemas.
	if err := registry.AddConfigRead("interface", "fib/kernel"); err != nil {
		panic("BUG: iface-vpp: config read registration (fib/kernel) failed: " + err.Error())
	}
	if err := registry.AddConfigRead("interface", "fib/vpp"); err != nil {
		panic("BUG: iface-vpp: config read registration (fib/vpp) failed: " + err.Error())
	}
	if err := registry.AddConfigRead("interface", "vpp"); err != nil {
		panic("BUG: iface-vpp: config read registration (vpp) failed: " + err.Error())
	}
	api.RegisterMessage((*vppShowVersionRequest)(nil), "show_version_51077d14")
	api.RegisterMessage((*vppShowVersionReply)(nil), "show_version_reply_c919bde1")
}
