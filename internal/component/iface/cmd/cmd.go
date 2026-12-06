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
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// Keys in the plugin.Map payload these handlers return. The CLI renderers and
// the JSON output both read them, so they are an operator-facing surface.
const (
	fieldInterfaces = "interfaces"
	fieldMessage    = "message"
	fieldName       = "name"
)

func init() {
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-iface:interface-create-dummy", Handler: handleCreateDummy},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:interface-create-veth", Handler: handleCreateVeth},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:interface-create-bridge", Handler: handleCreateBridge},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:interface-delete", Handler: handleDelete},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:interface-addr-add", Handler: handleAddrAdd},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:interface-addr-del", Handler: handleAddrDel},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:interface-unit-add", Handler: handleUnitAdd},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:interface-unit-del", Handler: handleUnitDel},
	)
}

// errResp builds an error response for operational failures. The Go error
// return is nil so the framework uses the Response (not the raw error).
func errResp(msg string) (*plugin.Response, error) {
	return &plugin.Response{Status: plugin.StatusError, Error: msg}, nil
}
