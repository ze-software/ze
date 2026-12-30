// Design: docs/guide/graceful-restart.md -- forwarding-state-always
// Related: register_gr_forwarding_always.go -- the registration of plugin/gr-forwarding-always
// Related: plugin_fixture_gr_forwarding_bit.go -- grCheckForwardingOpen, which reads the OPEN
// Related: plugin_fixture_gr_restart_state_bit.go -- grBitRequestRestart, which ends the first run
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, the Forwarding State bit
// RFC: standards/rfc/short/rfc9494.md -- Section 3.1, the F bit
package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// grAlwaysPlacement is one place for bgp-gr to run in: the configuration that puts
// it there, its name in the daemon, and the process mode that proves the place.
type grAlwaysPlacement struct {
	config, name, mode string
}

// grAlwaysPlacements are the placements, by the first argument of
// plugin/gr-forwarding-always.
var grAlwaysPlacements = map[string]grAlwaysPlacement{
	"internal": {name: "bgp-gr", mode: pluginModeInternal},
	"forked":   {config: "bus { endpoint gr { internal bgp-gr; process separate; } }\n", name: "gr", mode: pluginModeExternal},
}

// grAlwaysNeighbor is one neighbor of the router, and the families whose
// Forwarding State bit Ze sends it in every OPEN.
type grAlwaysNeighbor struct {
	grBitNeighbor
	name, setting string
	set           []string
}

var grAlwaysNeighbors = []grAlwaysNeighbor{
	{
		address: roleIncomingSource, asn: 65001, families: 2,
		name: "claimed", setting: "forwarding-state-always [ ipv4/unicast ];", set: []string{grFamilyIPv4},
	},
	{
		address: roleIncomingDest, asn: 65002, families: 2,
		name: "plain",
	},
}

// grForwardingAlways runs the shipped daemon twice over one database, with
// `request restart` in between. No FIB writer runs, so nothing preserves a route.
// The neighbor with forwarding-state-always gets the Forwarding State bit of the
// named family in both OPENs, in code 64 and in code 71. The other neighbor never
// gets one. The Restart State bit says for both which run it is.
func grForwardingAlways(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: plugin/gr-forwarding-always <internal|forked> <port>")
	}
	if _, err := strconv.ParseUint(args[1], 10, 16); err != nil {
		return fmt.Errorf("invalid port %q: %w", args[1], err)
	}
	placement, known := grAlwaysPlacements[args[0]]
	if !known {
		return fmt.Errorf("unknown placement %q: want internal or forked", args[0])
	}
	dir, err := os.MkdirTemp(".", "gr-forwarding-always-")
	if err != nil {
		return err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture-owned scratch tree
	if err := grAlwaysRun(ctx, dir, placement, args[1], false); err != nil {
		return fmt.Errorf("the first start: %w", err)
	}
	if err := grAlwaysRun(ctx, dir, placement, args[1], true); err != nil {
		return fmt.Errorf("the start after request restart: %w", err)
	}
	return nil
}

// grAlwaysRun judges the place of bgp-gr and the OPEN each neighbor gets, in one run.
// The first run ends with `request restart`.
func grAlwaysRun(ctx context.Context, dir string, placement grAlwaysPlacement, port string, restarted bool) error {
	name, run := "first.log", "the first start"
	if restarted {
		name, run = "second.log", "the start after request restart"
	}
	config := grAlwaysConfig(placement.config, port)
	daemon, sshPort, err := storageConsumerDaemonEnv(ctx, dir, config, name, map[string]string{"ze.log.bgp.gr": "info"})
	if err != nil {
		return err
	}
	defer daemon.stop()
	if err := grAlwaysCheckPlacement(sshPort, run, placement); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	for i := range grAlwaysNeighbors {
		neighbor := &grAlwaysNeighbors[i]
		if err := grCheckForwardingOpen(ctx, neighbor.grBitNeighbor, port, restarted, neighbor.set); err != nil {
			return fmt.Errorf("peer %s: %w\n%s", neighbor.name, err, daemon.contents())
		}
		var verdict textbuf.Buffer
		verdict.Str("OK: ").Str(run).Str(": peer ").Str(neighbor.name).
			Str(" got the Forwarding State bit of ").Int(int64(len(neighbor.set))).Str(" address families in codes 64 and 71\n")
		if _, err := os.Stderr.WriteString(verdict.String()); err != nil {
			return err
		}
	}
	if restarted {
		return nil
	}
	if err := grBitRequestRestart(ctx, daemon, sshPort); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	return nil
}

// grAlwaysCheckPlacement refuses a daemon whose bgp-gr does not run where the test
// says: the forked test would otherwise prove the internal path twice.
func grAlwaysCheckPlacement(sshPort, run string, placement grAlwaysPlacement) error {
	var list subsystemListAnswer
	if err := storageConsumerCLI(sshPort, subsystemListCommand, &list); err != nil {
		return err
	}
	for _, row := range list.Subsystems {
		if row.Name != placement.name {
			continue
		}
		if row.ProcessMode != placement.mode {
			return fmt.Errorf("plugin %s has process-mode %q, want %q", row.Name, row.ProcessMode, placement.mode)
		}
		var verdict textbuf.Buffer
		verdict.Str("OK: ").Str(run).Str(": bgp-gr runs with process-mode ").Str(row.ProcessMode).Byte('\n')
		_, err := os.Stderr.WriteString(verdict.String())
		return err
	}
	return fmt.Errorf("the daemon lists no plugin %s", placement.name)
}

func grAlwaysConfig(placement, port string) string {
	var config textbuf.Buffer
	config.Str("system { authentication { user ").Str(resolveRIRUser).Str(" { password ").Quoted(extra1AdminHash).Str("; profile [ admin ]; } } }\n")
	config.Str("environment { ssh { enabled true; server main { ip 127.0.0.1; port 0; } } }\n")
	config.Str(placement).Str("bgp {\n")
	for i := range grAlwaysNeighbors {
		neighbor := &grAlwaysNeighbors[i]
		config.Str("peer ").Str(neighbor.name).Str(" {\n")
		config.Str("connection { local { ip 127.0.0.1; port ").Str(port).Str("; } remote { ip ").Str(neighbor.address).Str("; connect false; } }\n")
		config.Str("session { asn { local 65000; remote ").Int(int64(neighbor.asn)).Str("; } router-id 1.2.3.4;\n")
		config.Str("family { ipv4/unicast { prefix { maximum 10000; } } ipv6/unicast { prefix { maximum 10000; } } }\n")
		config.Str("capability { graceful-restart { short-lived { restart-time 120; }\n")
		config.Str("long-lived { family { ipv4/unicast 3600; ipv6/unicast 3600; } }\n").Str(neighbor.setting)
		// It closes graceful-restart, capability, session and peer.
		config.Str(" } } } }\n")
	}
	return config.Str("}\n").String()
}
