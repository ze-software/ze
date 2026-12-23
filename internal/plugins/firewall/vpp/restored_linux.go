// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- the firewall after a VPP restart
// Related: backend_linux.go -- newBackend and Close own the follower

//go:build linux

package firewallvpp

import (
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/vpp/incarnation"
)

// backendName is the name register.go gives this backend.
const backendName = "vpp"

// codeProcessUnidentified is the diagnostic code the VPP interface backend
// (internal/plugins/iface/vpp/register_doctor_codes.go) registers and raises
// for the same fact.
const codeProcessUnidentified = "doctor-vpp-process-unidentified"

// forgetRestartedProcess drops what the backend knew about the rate limits when
// source is connected to another VPP process than the one it programmed: that
// process numbers policers and classify tables from the start again. A
// connection that broke and came back to the same process keeps it all. Called
// with b.mu held.
//
// When the process cannot be identified the limits are forgotten too. The apply
// goes on, because it then asks VPP which limits it holds.
func (b *backend) forgetRestartedProcess(source incarnation.Source) {
	if b.process.Same(source) {
		return
	}
	b.limits = nil
	if err := b.process.Record(source); err != nil {
		logger().Warn("firewall-vpp: the VPP process cannot be identified, so the next apply rebuilds every rate limit",
			"code", codeProcessUnidentified, "err", err, "fix", "ze show doctor")
	}
}

// followRestoredInterfaces applies every owner's firewall tables again after
// each VPP restart, once the interfaces they bind to are back. Apply reads the
// ACLs VPP holds each time, and forgetRestartedProcess drops the rate limits, so
// no index of the old process survives into it. It answers nil when the process
// has no EventBus to follow.
func followRestoredInterfaces() *iface.RestoreFollower {
	bus := registry.GetEventBus()
	if bus == nil {
		return nil
	}
	return iface.FollowDataplaneRestored(bus, func() {
		if err := firewall.ReapplyBackend(backendName); err != nil {
			// ReapplyBackend logged and raised it with its fix.
			return
		}
		logger().Debug("firewall-vpp: firewall applied again after a VPP reconnect")
	})
}
