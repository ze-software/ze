// Design: docs/guide/graceful-restart.md -- the OPEN of a Ze that restarted
// Related: register_gr_restart_state_bit.go -- the registration of plugin/gr-restart-state-bit
// Related: storage_consumer_restart.go -- storageConsumerDaemon, one daemon over a kept database
// Related: plugin_fixture_role_open_probe.go -- readBGPMessageOpen
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, the Restart State bit
package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// grBitRestartExit is the exit code of a daemon that accepted `request restart`:
// its caller starts the next process.
const grBitRestartExit = 75

// grBitNeighbor is one neighbor the fixture plays, and the graceful-restart block
// Ze has for it.
type grBitNeighbor struct {
	address, gracefulRestart string
	asn                      uint16
	families                 int // the address families code 64 names
}

// grBitEnd ends one daemon and says how it has to have ended.
type grBitEnd struct {
	name string
	end  func(ctx context.Context, daemon *extra1Daemon, sshPort string) error
}

// grBitScenario is what one .ci file runs: the neighbors of the daemon, and the
// ways its runs end, in order.
type grBitScenario struct {
	neighbors []grBitNeighbor
	ends      []grBitEnd
}

var grBitScenarios = map[string]grBitScenario{
	actionPlanned: {
		neighbors: []grBitNeighbor{
			{address: roleIncomingSource, asn: 65001, gracefulRestart: "graceful-restart { long-lived { family { ipv4/unicast 3600; } } }"},
			{address: roleIncomingDest, asn: 65002, gracefulRestart: "graceful-restart { }"},
		},
		ends: []grBitEnd{{"request restart", grBitRequestRestart}},
	},
	"unplanned": {
		neighbors: []grBitNeighbor{
			{address: roleIncomingSource, asn: 65001, gracefulRestart: "graceful-restart { short-lived { restart-time 120; } }", families: 1},
		},
		ends: []grBitEnd{{"SIGKILL", grBitKill}, {"SIGTERM", grBitTerminate}},
	},
}

// grRestartStateBit runs the shipped daemon over one database, ends it in the
// ways the scenario of its first argument names, and reads the OPEN of each run.
// The first OPEN ever has the Restart State bit clear. The OPEN after each end
// has it set, with the Forwarding State bit of every family clear.
func grRestartStateBit(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: plugin/gr-restart-state-bit <planned|unplanned> <port>")
	}
	if _, err := strconv.ParseUint(args[1], 10, 16); err != nil {
		return fmt.Errorf("invalid port %q: %w", args[1], err)
	}
	scenario, known := grBitScenarios[args[0]]
	if !known {
		return fmt.Errorf("unknown scenario %q: want planned or unplanned", args[0])
	}
	neighbors, ends := scenario.neighbors, scenario.ends

	dir, err := os.MkdirTemp(".", "gr-restart-state-bit-")
	if err != nil {
		return err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture-owned scratch tree

	config := grBitConfig(neighbors, args[1])
	run := func(number int, restarted bool, end grBitEnd) error {
		daemon, sshPort, err := storageConsumerDaemon(ctx, dir, config, "daemon-"+strconv.Itoa(number)+".log")
		if err != nil {
			return err
		}
		defer daemon.stop()
		for _, neighbor := range neighbors {
			if err := grBitCheckOpen(ctx, neighbor, args[1], restarted); err != nil {
				return fmt.Errorf("neighbor %s: %w\n%s", neighbor.address, err, daemon.contents())
			}
		}
		if err := end.end(ctx, daemon, sshPort); err != nil {
			return fmt.Errorf("%s: %w\n%s", end.name, err, daemon.contents())
		}
		return nil
	}
	if err := run(0, false, ends[0]); err != nil {
		return fmt.Errorf("the first start ever: %w", err)
	}
	for i, end := range ends {
		// The run after the last end has to end too. How does not matter.
		next := grBitEnd{"SIGKILL", grBitKill}
		if i+1 < len(ends) {
			next = ends[i+1]
		}
		if err := run(i+1, true, next); err != nil {
			return fmt.Errorf("the start after %s: %w", end.name, err)
		}
		var verdict textbuf.Buffer
		verdict.Str("OK: the OPEN after ").Str(end.name).Str(" says that ze restarted, with no forwarding state preserved\n")
		if _, err := os.Stderr.WriteString(verdict.String()); err != nil {
			return err
		}
	}
	return nil
}

func grBitConfig(neighbors []grBitNeighbor, port string) string {
	var config textbuf.Buffer
	config.Str("system { authentication { user ").Str(resolveRIRUser).Str(" { password ").Quoted(extra1AdminHash).Str("; profile [ admin ]; } } }\n")
	config.Str("environment { ssh { enabled true; server main { ip 127.0.0.1; port 0; } } }\n")
	config.Str("bus { endpoint gr { internal bgp-gr; } endpoint bgp-rib { internal bgp-rib; } }\n")
	config.Str("bgp {\n")
	for i, neighbor := range neighbors {
		config.Str("peer neighbor-").Int(int64(i)).Str(" {\n")
		config.Str("connection { local { ip 127.0.0.1; port ").Str(port).Str("; } remote { ip ").Str(neighbor.address).Str("; connect false; } }\n")
		config.Str("session { asn { local 65000; remote ").Int(int64(neighbor.asn)).Str("; } router-id 1.2.3.4;\n")
		config.Str("family { ipv4/unicast { prefix { maximum 10000; } } }\n")
		config.Str("capability { ").Str(neighbor.gracefulRestart).Str(" } }\n}\n")
	}
	return config.Str("}\n").String()
}

// grBitCheckOpen connects as neighbor and judges the two restart bits of the
// OPEN Ze answers with. It then drops the connection, before the session is back.
func grBitCheckOpen(ctx context.Context, neighbor grBitNeighbor, port string, restarted bool) error {
	conn, err := dialRoleOpenProbe(ctx, "127.0.0.1:"+port, neighbor.address)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // owned probe socket
	if err := roleIncomingOpen(conn, neighbor.asn, nil); err != nil {
		return fmt.Errorf("send the neighbor's OPEN: %w", err)
	}
	open, err := readBGPMessageOpen(conn)
	if err != nil {
		return err
	}
	caps, err := capability.ParseFromOptionalParams(open.OptionalParams, open.ExtendedParams)
	if err != nil {
		return fmt.Errorf("parse the capabilities of ze's OPEN: %w", err)
	}
	for _, offered := range caps {
		gr, ok := offered.(*capability.GracefulRestart)
		if !ok {
			continue
		}
		if gr.RestartState != restarted {
			return fmt.Errorf("the Restart State bit is %t, want %t", gr.RestartState, restarted)
		}
		if len(gr.Families) != neighbor.families {
			return fmt.Errorf("code 64 names %d address families, want %d", len(gr.Families), neighbor.families)
		}
		for _, family := range gr.Families {
			if family.ForwardingState {
				return fmt.Errorf("the Forwarding State bit of AFI %d SAFI %d is set, and nothing was preserved", family.AFI, family.SAFI)
			}
		}
		return nil
	}
	return errors.New("ze's OPEN carries no Graceful Restart Capability")
}

func grBitRequestRestart(ctx context.Context, daemon *extra1Daemon, sshPort string) error {
	command := daemon.command
	answer, err := extra1Command(sshPort, resolveRIRUser, resolveRIRPassword, "request restart")
	if err != nil {
		return fmt.Errorf("%w: %s", err, answer)
	}
	if !strings.Contains(answer, "restart initiated") {
		return fmt.Errorf("the restart was not accepted: %s", answer)
	}
	ended := make(chan struct{})
	go grBitReap(command, ended)
	budget := time.NewTimer(WaitBudget(30, 20*time.Second))
	defer budget.Stop()
	select {
	case <-ended:
	case <-ctx.Done():
		_ = syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		<-ended
		return ctx.Err()
	case <-budget.C:
		_ = syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		<-ended
		return errors.New("the daemon did not end after it accepted the restart")
	}
	if code := command.ProcessState.ExitCode(); code != grBitRestartExit {
		return fmt.Errorf("the daemon ended with exit code %d, want %d", code, grBitRestartExit)
	}
	return nil
}

// grBitReap waits for the daemon and closes ended.
//
// LIFETIME: it runs until the process ends. grBitRequestRestart kills a daemon
// that does not end by itself, and always receives from ended.
func grBitReap(command *exec.Cmd, ended chan<- struct{}) {
	defer close(ended)
	_ = command.Wait() //nolint:errcheck // the caller reads the exit code from ProcessState
}

func grBitKill(_ context.Context, daemon *extra1Daemon, _ string) error {
	command := daemon.command
	if err := syscall.Kill(-command.Process.Pid, syscall.SIGKILL); err != nil {
		return err
	}
	daemon.stop() // It waits for the process that is already gone.
	return nil
}

func grBitTerminate(_ context.Context, daemon *extra1Daemon, _ string) error {
	command := daemon.command
	daemon.stop()
	status, ok := command.ProcessState.Sys().(syscall.WaitStatus)
	if !ok {
		return errors.New("the platform does not say how the daemon ended")
	}
	if status.Signaled() {
		return fmt.Errorf("the daemon did not stop by itself on SIGTERM: %s", status.Signal())
	}
	return nil
}
