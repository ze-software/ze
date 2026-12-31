// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- traffic control after a VPP restart
// Related: backend_linux.go -- Apply, which starts from an empty state here

//go:build linux

package trafficvpp

import (
	"fmt"

	"go.fd.io/govpp/binapi/interface_types"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/component/vpp/incarnation"
	"github.com/ze-software/ze/pkg/ze"
)

// backendName is the name register.go gives this backend.
const backendName = "vpp"

// followRestoredInterfaces applies the running traffic control again after each
// VPP restart or form-1 adoption, once the interfaces it polices are back. It
// answers nil when the process has no EventBus to follow.
func followRestoredInterfaces() *iface.RestoreFollower {
	bus := registry.GetEventBus()
	if bus == nil {
		return nil
	}
	return followRestoredInterfacesOn(bus, func() error {
		return traffic.ReapplyBackend(backendName)
	})
}

func followRestoredInterfacesOn(bus ze.EventBus, reapply func() error) *iface.RestoreFollower {
	return iface.FollowDataplaneRestored(bus, func() {
		if err := reapply(); err != nil {
			// ReapplyBackend logged and raised it with its fix.
			return
		}
		logger().Debug("traffic-vpp: traffic control applied again after a VPP reconnect or adoption")
	})
}

// forgetRestartedProcess drops the policer and classify table indexes when
// source is another VPP process than the one that gave them. Those indexes name
// nothing in the new process, or a table of another owner that a removal would
// delete. The same process keeps them: they are the only handle on its
// anonymous classify tables. Called with b.mu held.
func (b *backend) forgetRestartedProcess(source incarnation.Source) error {
	if b.process.Same(source) {
		return nil
	}
	b.forgetApplied()
	b.setOrphanState(nil, nil)
	if err := b.process.Record(source); err != nil {
		return fmt.Errorf("remember the VPP process: %w", err)
	}
	return nil
}

// forgetApplied drops what Ze knew of its state in VPP. The next Apply then
// starts by asking VPP what is there and removing it (cleanupStartupOrphans),
// which is right for a new VPP process and after an Apply that stopped half way.
// Called with b.mu held.
func (b *backend) forgetApplied() {
	b.interfaceOutputPolicers = make(map[string]map[string]uint32)
	b.interfaceOutputIndex = make(map[string]interface_types.InterfaceIndex)
	b.interfaceQdiscTypes = make(map[string]traffic.QdiscType)
	b.interfaceClassifyBindings = make(map[string]classifyBinding)
	b.leftClassifySlots = make(map[interface_types.InterfaceIndex]classifyBinding)
}
