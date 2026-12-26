// Design: docs/architecture/api/process-protocol.md — RPC registration
// Detail: system.go — system and daemon command handlers
// Detail: session.go — session protocol handlers
// Detail: plugin_rpc.go — plugin introspection handlers
//
// RPC registration uses init()-based self-registration. Each handler file
// registers its own RPCs via init() + RegisterRPCs(). External packages
// (e.g., handler, editor) call RegisterRPCs() from their own init().

package server

import (
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// serverEventCodes are the report-bus codes the plugin server raises as
// events, which the recent-events doctor check reports (see
// docs/architecture/doctor-and-health-checks.md, "Event codes"): a payload or
// state only a defect produces, a refused plugin request, a queue drain that
// did not finish, a configuration reload the server refused, and an external
// plugin's connect-back refused by the acceptor the server starts (plugin/ipc
// tls.go; ipc cannot import diagnostic without a cycle).
var serverEventCodes = []diagnostic.EventCode{
	{Code: ipc.ConnectBackRefusedCode},
	{Code: diagnostic.CodeDoctorInternalDefect},
	{Code: diagnostic.CodeDoctorPluginRequestRefused},
	{Code: CodeDoctorPluginDrainIncomplete},
	{Code: CodeDoctorConfigReloadRefused},
	{Code: diagnostic.CodeDoctorBuildRegistrationUnheld},
}

func init() {
	registerDoctorCodes()
	for _, event := range serverEventCodes {
		if err := diagnostic.RegisterEventCode(event); err != nil {
			panic("BUG: plugin server event code registration refused: " + err.Error())
		}
	}
	// A plugin's proxy enrichers and their doctor failures go with its process.
	dispatch.RegisterPluginCleanup(func(name string) { unregisterProxyEnrichers(name) })
	// The config roots an external plugin declared stop counting as delivered
	// when its process ends (../stage1/external_roots.go).
	dispatch.RegisterPluginCleanup(func(name string) { stage1.ForgetExternalConfigRoots(name) })
}
