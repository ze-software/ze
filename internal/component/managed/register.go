// Design: ai/rules/repo-maintenance.md -- managed hub reachability check registration
// Design: docs/architecture/api/commands.md -- show fleet, request fleet disable and enable registration
// Design: docs/architecture/fleet-config.md -- the hub's fleet divergence commands
// Related: doctor.go -- the hub-unreachable reachability check registered here
// Related: cmd_fleet.go -- the three fleet command handlers registered here
// Related: cmd_divergence.go -- the four fleet divergence command handlers registered here
// Related: cmd_devices.go -- the hub device registry commands
// Related: cmd_reports.go -- the hub device inventory, health, and estate summary commands
// Related: cmd_history.go -- the hub metric history query commands and pipe filters
// Related: cmd_alarms.go -- the hub open alarm and alarm history query commands and pipe filters
// Related: cmd_audit.go -- the hub fleet audit log query command and pipe filters
// Related: alarm_resync.go -- registers the config-resync-failed hub alarm kind
// Related: alarm_relay.go -- registers the relay-not-granted hub alarm kind
// Related: relay_profile.go -- the relay-profile leaf check registered here as a closed block, a validator and a doctor check

package managed

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/component/config"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// commandModeOffline is the registry mode of the fleet commands: each one
// answers in the caller's own process when no daemon does.
const commandModeOffline = "offline"

// The command paths this file registers as local data are declared here, beside
// their registrations, because the command-contract gate reads a registered
// path from the registration file alone: a literal, or a constant that file
// declares (internal/le/doc/yangcontract, registeredPath).

// showFleetCommand is the line the local route sends a running daemon.
const (
	showFleetCommand = "show fleet"
	pipeOpStatus     = "status"
	pipeOpSummary    = "summary"
)

// The four divergence commands as they are registered: the paths they are
// registered and answered under. Adopt and revert are action commands that
// keep the client's selector keyword before the action
// (`... divergence name <client> adopt`), so a refusal names the action as
// typed (divergenceCommandOf). The display show narrows via
// `| limit name <client>` (divergenceShowCommand).
const (
	pathDivergenceList   = "show fleet divergence list"
	pathDivergenceShow   = "show fleet divergence"
	pathDivergenceAdopt  = "update fleet divergence name adopt"
	pathDivergenceRevert = "request fleet divergence name revert"
)

func init() {
	if err := config.RegisterServiceBlock("bus/hub/server[*]", "managed fleet server"); err != nil {
		panic("BUG: managed: server service block registration: " + err.Error())
	}
	if err := config.RegisterServiceBlock("bus/hub/client[*]", "managed fleet client"); err != nil {
		panic("BUG: managed: client service block registration: " + err.Error())
	}
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:    "bus-hub-client-source-address",
		Path:    "bus/hub/client[*]",
		Service: "managed fleet client",
		Feature: "the connection to a plugin hub",
		Effect:  "hub client stays in the configuration and is not contacted; device runs its local configuration",
		Target:  func(node *config.Tree, _ string) string { addr, _ := node.Get("address"); return addr },
	}); err != nil {
		panic("BUG: managed: source-address registration: " + err.Error())
	}
	if err := config.RegisterClosedBlock("bus/hub/client[*]/relay-profile", "managed fleet client",
		"the hub can run no command on this device, and still delivers its configuration"); err != nil {
		panic("BUG: managed: relay-profile closed block registration: " + err.Error())
	}
	if err := config.RegisterLocatedTreeValidator("bus-hub-client-relay-profile", validateRelayProfiles); err != nil {
		panic("BUG: managed: relay-profile validator registration: " + err.Error())
	}

	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-managed:fleet-devices", Handler: handleFleetDevices},
		plugindispatch.RPCRegistration{WireMethod: "ze-managed:fleet-device", Handler: handleFleetDevice},
		plugindispatch.RPCRegistration{WireMethod: "ze-managed:fleet-device-inventory", Handler: handleFleetDeviceInventory},
		plugindispatch.RPCRegistration{WireMethod: "ze-managed:fleet-device-health", Handler: handleFleetDeviceHealth},
		plugindispatch.RPCRegistration{WireMethod: "ze-managed:fleet-health", Handler: handleFleetHealth},
	)
	command.RegisterChildBoundary(fleetDevicePath)
	command.RegisterShape([]string{fleetDevicesPath}, command.ShapeTab)
	command.RegisterShape([]string{fleetDevicePath}, command.ShapeDoc)
	command.RegisterShape([]string{fleetDeviceInventoryPath}, command.ShapeTab)
	command.RegisterShape([]string{fleetDeviceHealthPath}, command.ShapeTab)
	command.RegisterShape([]string{fleetHealthPath}, command.ShapeDoc)
	rowColumns := make(command.ColumnOrder, 0, 26)
	rowColumns = append(rowColumns,
		"name", connectionUp, "config-state", colLabels, "hub-version", "device-version", "running-version", "last-fetch", "last-fetch-result",
		"connected-since", "last-seen", "source-address", "ever-connected", colDiverged, colRemoved, "unreadable",
		"relay-grant", leafRelayProfile,
	)
	command.RegisterColumns([]string{fleetDevicesPath}, rowColumns)
	command.RegisterColumns([]string{fleetDevicePath}, append(rowColumns,
		"first-connected", "last-ack", "ack-version", "ack-result", "ack-error", "last-fetch-error", "persisted", "removed-at"))
	command.RegisterColumns([]string{fleetDeviceInventoryPath}, command.ColumnOrder{
		"name", connectionUp, "reported", colStatus, colReceivedAt, "collected-at",
		"software-version", "model", "serial", "cpu", "nic", "memory", "storage", "dmi", colRemoved,
	})
	command.RegisterColumns([]string{fleetDeviceHealthPath}, command.ColumnOrder{
		"name", connectionUp, "reported", colStatus, colReceivedAt, "checked-at", "components", colRemoved,
	})
	command.RegisterColumns([]string{fleetHealthPath}, command.ColumnOrder{
		"total", "healthy", "degraded", "down", "unreported", "devices",
	})
	command.RegisterAddressFields([]string{fleetDevicesPath, fleetDevicePath}, "source-address")
	command.RegisterAddressFields([]string{fleetDeviceInventoryPath, fleetDeviceHealthPath, fleetHealthPath})
	command.RegisterPipeFilters([]string{fleetDevicesPath}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Select devices with a key=value label",
		Argument:    command.ArgText,
		Keys:        []string{pipeOpLabel},
		KeyKinds:    map[string]string{pipeOpLabel: valueKindFleetLabel},
	})
	command.RegisterPipeFilters([]string{fleetDevicePath, fleetDeviceInventoryPath, fleetDeviceHealthPath}, command.PipeFilter{
		Name: pipeOpLimit, Description: "Select one managed device by name", Argument: command.ArgText,
		Keys: []string{fleetDeviceNameLeaf}, KeyKinds: map[string]string{fleetDeviceNameLeaf: command.ValueKindName},
	})
	// One word after the command is the value of its one `| limit` key:
	// `show fleet devices site=lon` runs as `| limit label site=lon`, and
	// `show fleet device edge-01` as `| limit name edge-01`. The children
	// `inventory` and `health` of `show fleet device` win their words.
	command.RegisterDefaultSelector([]string{fleetDevicesPath}, command.SelectByKey(pipeOpLabel))
	command.RegisterDefaultSelector([]string{fleetDevicePath, fleetDeviceInventoryPath, fleetDeviceHealthPath},
		command.SelectByKey(fleetDeviceNameLeaf))
	registerHistoryCommands()
	registerAlarmCommands()
	registerAuditCommands()
	registerTaskCommands()
	registerToolCommands()
	registerRelayCommands()
	registerResyncFailedAlarm()
	registerRelayNotGrantedAlarm()

	for _, check := range []diagnostic.DoctorCheck{
		hubDoctorCheck,
		hubClientDoctorCheck,
		managedDivergedDoctorCheck,
		hubDivergedDoctorCheck,
		hubSessionDoctorCheck,
		managedChainDoctorCheck,
		managedChainDriftDoctorCheck,
		managedAuditReceiptsDoctorCheck,
		relayProfileDoctorCheck,
	} {
		if err := diagnostic.RegisterDoctorCheck(check); err != nil {
			panic("BUG: managed doctor check registration refused: " + err.Error())
		}
	}

	// `show fleet` answers in the caller's own process from the store, and the
	// daemon serves the same handler under the same path, so it reads the store
	// on every surface. Its node is in yang/ze-managed-cmd.yang. The child
	// boundary confines its shape, columns, and pipes from child subjects such
	// as `show fleet devices`, `show fleet alarm`, `show fleet audit`, etc.
	command.MustRegisterLocalData("show fleet", answerFleetStatus, registry.Meta{
		ShortHelp: "Whether this device follows a hub, and how its configuration compares with the hub's last one.",
		Mode:      commandModeOffline,
	}, command.RenderLocalAnswer)
	command.RegisterChildBoundary(showFleetCommand)
	// The answer is ONE document, so the row operators are refused over it by name.
	command.RegisterShape([]string{showFleetCommand}, command.ShapeDoc)
	command.RegisterColumns([]string{showFleetCommand}, command.ColumnOrder{
		"managed", "frozen", "hub-declared", "hub-name", "hub-address",
		"baseline-recorded", "baseline-hash", "active-recorded", "active-hash", colDiverged,
		"daemon-answered", "client", "connection", "holding", "held-by-hub", "revert-offered",
		"chain-hash", "chain-state", "last-resync",
		"relay-grant", leafRelayProfile, "relay-held",
	})
	command.RegisterAddressFields([]string{showFleetCommand})
	command.RegisterPipeFilters([]string{showFleetCommand},
		command.PipeFilter{Name: pipeOpStatus, Description: "Show full local fleet status document", Argument: command.ArgNone},
		command.PipeFilter{Name: pipeOpSummary, Description: "Show compact local fleet status overview", Argument: command.ArgNone},
	)

	// `request fleet disable` and `request fleet enable` change the managed
	// flag and the daemon's hub client, so the daemon answers them as builtin
	// RPCs, each recording a change of a store key. They are plain local
	// commands beside that, not local-data ones: `ze cli` is the router's CLI
	// and asks the daemon, while `ze request fleet ...` at a shell writes the
	// flag itself when no daemon holds the store. Their nodes are in
	// yang/ze-managed-cmd.yang.
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-managed:fleet-disable", Handler: handleFleetDisable, AuditAction: audit.ActionDataKeyChange},
		plugindispatch.RPCRegistration{WireMethod: "ze-managed:fleet-enable", Handler: handleFleetEnable, AuditAction: audit.ActionDataKeyChange},
	)
	command.MustRegisterLocalMeta("request fleet disable", requestFleetDisableLocal, registry.Meta{
		ShortHelp: "Leave the fleet: end the hub connection and stop following the hub.",
		Mode:      commandModeOffline,
	})
	command.MustRegisterLocalMeta("request fleet enable", requestFleetEnableLocal, registry.Meta{
		ShortHelp: "Rejoin the fleet: follow the hub again.",
		Mode:      commandModeOffline,
	})

	// The hub's two divergence views read the held copies from the store, so
	// they answer in the caller's own process, and the daemon answers the same
	// paths through the two builtins below. The paths are
	// string literals at the call: the local-data functional coverage test
	// (TestEveryLocalDataRegistrationHasAFunctionalCase) reads the registered
	// path from the call itself and refuses a constant.
	command.MustRegisterLocalData("show fleet divergence list", answerDivergenceList, registry.Meta{
		ShortHelp: "The managed clients that hold, and what the hub keeps for each.",
		Mode:      commandModeOffline,
	}, command.RenderLocalAnswer)
	command.MustRegisterLocalData("show fleet divergence", answerDivergenceShow, registry.Meta{
		ShortHelp: "What differs for a managed client that holds.",
		Mode:      commandModeOffline,
	}, command.RenderLocalAnswer)
	command.RegisterChildBoundary(pathDivergenceShow)
	command.RegisterShape([]string{pathDivergenceList}, command.ShapeTab)
	command.RegisterShape([]string{pathDivergenceShow}, command.ShapeDoc)
	command.RegisterColumns([]string{pathDivergenceList}, command.ColumnOrder{
		"client", "declared", "device-version", "hub-version", "edited-at", colReceivedAt, "revert", "unreadable",
	})
	command.RegisterAddressFields([]string{pathDivergenceShow, pathDivergenceList})
	command.RegisterPipeFilters([]string{pathDivergenceShow}, command.PipeFilter{
		Name: pipeOpLimit, Description: "Select one managed client by name", Argument: command.ArgText,
		Keys: []string{leafDivergenceName}, KeyKinds: map[string]string{leafDivergenceName: command.ValueKindName},
	})
	// `show fleet divergence edge-01` runs as `| limit name edge-01`; the
	// child `list` wins its word.
	command.RegisterDefaultSelector([]string{pathDivergenceShow}, command.SelectByKey(leafDivergenceName))
	// The daemon serves both views as builtins over the same readers, as
	// `show doctor` serves `ze doctor`: a local-data handler is given no
	// caller, and each view answers only for the devices its caller may read.
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-managed:fleet-divergence-list", Handler: handleDivergenceList},
		plugindispatch.RPCRegistration{WireMethod: "ze-managed:fleet-divergence-show", Handler: handleDivergenceShow},
	)

	// Adopt changes what the hub serves a client and revert what it offers
	// one, so the daemon answers both as builtin RPCs, each recorded under its
	// own audit action, and the local route sends the line to the daemon that
	// owns the store. Their nodes are in yang/ze-managed-cmd.yang.
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-managed:fleet-divergence-adopt", Handler: handleDivergenceAdopt, AuditAction: audit.ActionFleetDivergenceAdopt},
		plugindispatch.RPCRegistration{WireMethod: "ze-managed:fleet-divergence-revert", Handler: handleDivergenceRevert, AuditAction: audit.ActionFleetDivergenceRevert},
	)
	command.MustRegisterLocalMeta("update fleet divergence name adopt", updateDivergenceAdoptLocal, registry.Meta{
		ShortHelp: "Make the configuration a client holds the hub's configuration for it.",
		Mode:      commandModeOffline,
	})
	command.MustRegisterLocalMeta("request fleet divergence name revert", requestDivergenceRevertLocal, registry.Meta{
		ShortHelp: "Make a client that holds take the hub's configuration.",
		Mode:      commandModeOffline,
	})
}

// Shared column names and status words across managed command outputs.
const (
	colReceivedAt = "received-at"
	colLabels     = "labels"
	colStatus     = "status"
	colDiverged   = "diverged"
	colRemoved    = "removed"
)
