// Design: docs/architecture/cli/plugin-modes.md — local install/uninstall implementation

package local

const (
	exitOK    = 0
	exitError = 1

	// Shared flag tokens mirrored across help pages and completion registration.
	flagDryRun = "--dry-run"
	flagPrefix = "--prefix"
	flagPurge  = "--purge"
	flagYes    = "--yes"
)

func RunInstall(args []string) int   { return cmdInstall(args) }
func RunUninstall(args []string) int { return cmdUninstall(args) }
