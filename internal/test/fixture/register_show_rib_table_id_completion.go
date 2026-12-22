// Design: docs/architecture/cli/command-completion.md -- a `| limit` value completes in the daemon's session model
// Related: ui_fixture_pipe_alias_completion.go -- pipeAliasTabOffer, the terminal that presses Tab
// Related: route_table_plugin.go -- the plugin that installs a route in the table it names
// Related: route_table_fixture.go -- noTableRoute and the table numbers

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

const (
	// tableIDTabConfigured is the table test/plugin/show-rib-table-id-completion.ci
	// configures under `routing`. No route is installed in it.
	tableIDTabConfigured uint32 = 171
	// The account the same file configures.
	tableIDTabUser     = "admin"
	tableIDTabPassword = "testpass"
)

func init() {
	Register("plugin/show-rib-table-id-completion", tableIDTabDriver, StopsDaemon)
}

// tableIDTabDriver implements `le test fixture
// plugin/show-rib-table-id-completion <ssh port>`.
func tableIDTabDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("plugin/show-rib-table-id-completion takes the daemon's SSH port")
	}
	account := login{port: args[0], user: tableIDTabUser, password: tableIDTabPassword}
	return runRouteTablePlugin(ctx, func(ctx context.Context, p routeTablePlugin) error {
		return tableIDTabScenario(ctx, p, account)
	})
}

// tableIDTabScenario puts a route in the main table and one in table 1001, then
// presses Tab after `show rib | limit table-id ` in the session `ze cli` opens.
// The offer holds both, and the table only the configuration names. It does not
// hold a valid number no table has.
func tableIDTabScenario(ctx context.Context, p routeTablePlugin, account login) error {
	if err := p.install(ctx,
		noTableRoute(routeTablePrefix, networkinstance.DefaultTableID),
		noTableRoute(routeTablePrefix, routeTableInstance),
	); err != nil {
		return err
	}
	if err := awaitSSHListener(ctx, account.port); err != nil {
		return err
	}
	line := cmdShowRIB + " | limit table-id "
	screen, err := pipeAliasTabOffer(ctx, account, line, "table-id")
	if err != nil {
		return err
	}
	for _, table := range []uint32{networkinstance.DefaultTableID, routeTableInstance, tableIDTabConfigured} {
		if !screenHasNumber(screen, table) {
			return fmt.Errorf("the Tab key after %q does not offer table %d:\n%s", line, table, screen)
		}
	}
	if screenHasNumber(screen, routeTableUnused) {
		return fmt.Errorf("the Tab key after %q offers %d, which no table has:\n%s", line, routeTableUnused, screen)
	}
	return importSay("Tab after show rib | limit table-id offers tables 171, 254 and 1001")
}

// screenHasNumber reports whether screen shows number whole, so a port or a
// clock that holds the same digits does not count.
func screenHasNumber(screen string, number uint32) bool {
	return slices.Contains(strings.FieldsFunc(screen, func(r rune) bool { return r < '0' || r > '9' }), tableWord(number))
}

// awaitSSHListener waits until the daemon accepts a connection on port. The
// daemon does not promise a plugin that its SSH listener is bound.
func awaitSSHListener(ctx context.Context, port string) error {
	var dialer net.Dialer
	var last error
	if Poll(ctx, routeTablePollAttempts, routeTablePollDelay, func() bool {
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", port))
		if err != nil {
			last = err
			return false
		}
		last = conn.Close()
		return last == nil
	}) {
		return nil
	}
	return fmt.Errorf("the daemon never accepted an SSH connection on port %s: %w", port, last)
}
