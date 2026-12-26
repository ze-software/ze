package cmd

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// Answer keys `show system update` and the firmware check handler share with
// the column order declared below.
const (
	fieldBackend         = "backend"
	fieldRunningVersion  = "running-version"
	fieldUpdateAvailable = "update-available"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-update:show-system-update",
			Handler:    handleShowSystemUpdate,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-update:show-system-update-history",
			Handler:    handleShowSystemUpdateHistory,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-update:system-firmware-check",
			Handler:    handleFirmwareCheck,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-update:system-firmware-download",
			Handler:    handleFirmwareDownload,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-update:system-firmware-apply",
			Handler:    handleFirmwareApply,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-update:system-firmware-restart",
			Handler:    handleFirmwareRestart,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-update:system-firmware-rollback",
			Handler:    handleFirmwareRollback,
		},
		// The daemon form of `update serve`: the exact path answers the status of
		// the server the daemon runs, and start, stop and pause drive its
		// lifecycle (serve_daemon.go). They are daemon commands, never local-data:
		// `ze cli -c` answers a local-data command in its own process, and these
		// act on the daemon's server.
		plugindispatch.RPCRegistration{
			WireMethod: "ze-update:update-serve",
			Handler:    handleUpdateServe,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-update:update-serve-start",
			Handler:    handleUpdateServeStart,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-update:update-serve-stop",
			Handler:    handleUpdateServeStop,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-update:update-serve-pause",
			Handler:    handleUpdateServePause,
		},
	)
	command.RegisterChildBoundary("show system update")
	command.RegisterShape([]string{"show system update"}, command.ShapeDoc)
	command.RegisterColumns([]string{"show system update"}, command.ColumnOrder{
		"status", fieldBackend, fieldRunningVersion, "remote-version", fieldUpdateAvailable,
		"last-check", "download-status", "staged-version", "restart", "server-paused", "last-error",
	})
	command.RegisterShape([]string{"show system update history"}, command.ShapeTab)
	command.RegisterColumns([]string{"show system update history"}, command.ColumnOrder{
		"timestamp", "from", "to", "result",
	})

	// `update` is a YANG verb, so a root handler named `update` would be
	// unreachable behind the isYANGVerb branch in zeDispatch. RunCommand consults
	// the local-handler registry before the YANG tree, so the foreground
	// `ze update serve` is a local meta. The daemon's handler at the same path
	// does not take it over, since command.LookupLocal yields only to a deeper
	// declared path (`update serve start`), which still reaches the daemon.
	command.MustRegisterLocalMeta("update serve", runUpdateServe, registry.Meta{
		ShortHelp: "Serve a signed release archive and its version manifest for update checks.",
		Description: "The server answers a signed version manifest, a release .tar.gz archive (via --archive or discovered beside the binary), and its SHA-256 digest. " +
			"It is meant for build infrastructure rather than for a router in production.",
		Mode: "offline",
	})
	// runUpdateServe reads `--listen <host:port>` and `--archive <file>` from
	// the words after the command, so the local route declares both, each
	// taking the word after it, and refuses any other flag by name
	// (command.RefuseUndeclaredFlags).
	registry.RegisterCommandFlags("update serve", []registry.FlagSpec{
		{Name: "--listen", Description: "TCP address to listen on (host:port)", ValueHint: registry.FlagValueText},
		{Name: "--archive", Description: "signed release .tar.gz archive to serve", ValueHint: registry.FlagValueFile},
	})
}
