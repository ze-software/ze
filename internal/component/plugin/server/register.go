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
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/instancekey"
)

// serverEventCodes are the report-bus codes the plugin server raises as
// events, which the recent-events doctor check reports (see
// docs/architecture/doctor-and-health-checks.md, "Event codes"): a payload or
// state only a defect produces, a refused plugin request, an answer or a
// queue that never reached its plugin, a config parent left behind, a
// managed client never told of a change, a
// managed client whose config-fetch answer could not be sent over a live
// connection, a managed configuration hash chain that did not converge after
// resync, a configuration reload the server refused, a restarted external
// plugin whose YANG modules are not the ones ze started with
// (stage1_schema.go), an external plugin that gave boot no config schema and a
// module boot refused at the join (external_schema_report.go), and an external
// plugin's connect-back refused by the acceptor the server starts (plugin/ipc
// tls.go; ipc cannot import diagnostic without a cycle).
var serverEventCodes = []diagnostic.EventCode{
	{Code: ipc.ConnectBackRefusedCode},
	{Code: diagnostic.CodeDoctorInternalDefect},
	{Code: diagnostic.CodeDoctorPluginRequestRefused},
	{Code: CodeDoctorPluginAnswerUndelivered},
	{Code: CodeDoctorPluginDrainIncomplete},
	{Code: CodeDoctorCommandEnsureRollbackFailed},
	{Code: CodeDoctorCommandHandlerHung},
	{Code: CodeDoctorManagedClientNotifyDropped},
	{Code: CodeDoctorManagedConfigFetchUndelivered},
	{Code: CodeDoctorManagedChainDrift},
	{Code: CodeDoctorConfigReloadRefused},
	{Code: CodeDoctorPluginSchemaChanged},
	{Code: CodeDoctorPluginSchemaUndeclared},
	{Code: CodeDoctorPluginSchemaRefused},
	{Code: diagnostic.CodeDoctorBuildRegistrationUnheld},
}

func init() {
	registerDoctorCodes()
	registerManagedReportReceivers()
	for _, event := range serverEventCodes {
		if err := diagnostic.RegisterEventCode(event); err != nil {
			panic("BUG: plugin server event code registration refused: " + err.Error())
		}
	}
	// The two hooks below give only the name of the process to maps that hold
	// their entries by it. The maps take the key when a plugin declares its
	// enrichers and roots per instance (spec-vrf-4e-1, Phase 6).
	//
	// A plugin's proxy enrichers and their doctor failures go with its process.
	RegisterPluginCleanup(func(key instancekey.Key) { unregisterProxyEnrichers(key.Name()) })
	// The config roots an external plugin declared stop counting as delivered
	// when its process ends (external_roots.go).
	RegisterPluginCleanup(func(key instancekey.Key) { forgetExternalConfigRoots(key.Name()) })
}
