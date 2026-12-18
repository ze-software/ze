// Design: docs/architecture/doctor-and-health-checks.md -- plugin external blocks the daemon cannot start
// Related: ../../../component/plugin/doctor/check_external.go -- checkExternalInProcess, the check this registration drives

// Package fakeinprocess registers a test-only plugin declared in-process
// only, so test/plugin/doctor-plugin-external-unsupported.ci can configure it
// as an external endpoint, see `ze doctor` report the block, and see the daemon
// log why the process stops. The engine never runs: `ze plugin` refuses to
// start it (internal/component/plugin/cli.Run).
package fakeinprocess

import (
	"net"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// Name is the registry name the functional test configures.
const Name = "fake-in-process-only"

func init() {
	reg := registry.Registration{
		Name:        Name,
		Description: "Test-only plugin declared in-process only (doctor-plugin-external-unsupported)",
		RunEngine:   runPlugin,
		// With no CLIHandler, `ze plugin fake-in-process-only` is refused with
		// its reason, as for the shipped plugins that declare the field.
		RunsInProcessOnly: true,
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: " + Name + " registration failed: " + err.Error())
	}
}

// runPlugin closes the connection and exits: no test starts this plugin.
func runPlugin(conn net.Conn) int {
	conn.Close() //nolint:errcheck,gosec // nothing is served on it
	return 0
}
