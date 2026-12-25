// Design: docs/architecture/api/process-protocol.md -- owned interface devices
// Related: owned_devices.go -- the engine-operation handlers and cleanup registered here

package cmd

import (
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ownedDeviceBusExemptReason explains why the owned-device operations do not
// carry a participant bus message.
const ownedDeviceBusExemptReason = "governed by compile-time iface.MustGrantOwnedDeviceNames prefix grants keyed on compiled registration identity"

func init() {
	slogutil.RegisterSubsystem("iface", "Interface owned-device and command operations")
	// ConfigureSafe: an owner may declare its bridges and start what needs a
	// link from its configure stage, and every handler answers within ctx.
	for _, operation := range []pluginserver.EngineOperation{
		{Method: rpc.MethodOwnedBridgesReplace, Handler: ownedBridgesReplaceHandler, Startup: pluginserver.EngineOperationConfigureSafe, BusExemptReason: ownedDeviceBusExemptReason},
		{Method: rpc.MethodOwnedLinkCreate, Handler: ownedLinkCreateHandler, Startup: pluginserver.EngineOperationConfigureSafe, BusExemptReason: ownedDeviceBusExemptReason},
		{Method: rpc.MethodOwnedLinkRemove, Handler: ownedLinkRemoveHandler, Startup: pluginserver.EngineOperationConfigureSafe, BusExemptReason: ownedDeviceBusExemptReason},
	} {
		if err := pluginserver.RegisterEngineOp(operation); err != nil {
			panic("BUG: owned interface device registration failed: " + err.Error())
		}
	}
	if err := pluginserver.RegisterProcessGenerationCleanup(ownedDevicesCleanup); err != nil {
		panic("BUG: owned interface device cleanup registration failed: " + err.Error())
	}
}
