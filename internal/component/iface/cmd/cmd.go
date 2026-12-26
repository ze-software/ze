// Design: docs/features/interfaces.md — Interface RPC handlers for daemon dispatch
// Related: manage.go — command registration and server wiring for this package
//
// Package cmd registers interface RPCs with the plugin server.
// Separated from the iface package to avoid an import cycle:
// plugin/all -> iface -> plugin/server -> plugin/all.
//
// The `show interface` family handlers live alongside in show_interface.go and
// interface_rate.go (ze-iface:show-interface-*, ze-iface:monitor-interface-rate);
// "show" is a top-level verb ("ze show interface", not "ze interface show"), but
// the handlers are owned here because they read interface state through the
// iface backend. See ai/rules/plugins.md.
package cmd

import (
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// Keys in the plugin.Map payload these handlers return. The CLI renderers and
// the JSON output both read them, so they are an operator-facing surface.
const (
	fieldInterfaces = "interfaces"
	fieldMessage    = "message"
	fieldName       = "name"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-iface:interface-create-dummy", Handler: handleCreateDummy},
		plugindispatch.RPCRegistration{WireMethod: "ze-iface:interface-create-veth", Handler: handleCreateVeth},
		plugindispatch.RPCRegistration{WireMethod: "ze-iface:interface-create-bridge", Handler: handleCreateBridge},
		plugindispatch.RPCRegistration{WireMethod: "ze-iface:interface-delete", Handler: handleDelete},
		plugindispatch.RPCRegistration{WireMethod: "ze-iface:interface-addr-add", Handler: handleAddrAdd},
		plugindispatch.RPCRegistration{WireMethod: "ze-iface:interface-addr-del", Handler: handleAddrDel},
		plugindispatch.RPCRegistration{WireMethod: "ze-iface:interface-unit-add", Handler: handleUnitAdd},
		plugindispatch.RPCRegistration{WireMethod: "ze-iface:interface-unit-del", Handler: handleUnitDel},
	)
}

// errResp builds an error response for operational failures. The Go error
// return is nil so the framework uses the Response (not the raw error).
func errResp(msg string) (*plugin.Response, error) {
	return &plugin.Response{Status: plugin.StatusError, Error: msg}, nil
}
