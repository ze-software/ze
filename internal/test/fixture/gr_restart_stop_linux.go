//go:build linux

// Design: docs/architecture/hub-architecture.md -- which stops prepare graceful restart
// Overview: gr_restart_kernel_linux.go -- the topology and what the scenarios share
// Related: plugin_fixture_gr_restart_state_bit.go -- grBitRequestRestart, grBitTerminate
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, forwarding state retained across a restart

package fixture

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// grStopRecord is the file beside the database that holds the retained routes
// (docs/architecture/storage-backends.md, "BGP graceful-restart permission").
const grStopRecord = "database.gr-routes"

// grStopRun is one run of Ze over the shared database. Each one learns the contested
// prefix, and one more that no other run learns.
type grStopRun struct {
	name    string
	flags   grKeepFlags // what Ze has to say of the run before this one
	own     string
	ownNLRI []byte
	records bool // the end leaves a record of the routes
	end     func(ctx context.Context, daemon *extra1Daemon, sshPort string) error
}

func grStopRuns() []grStopRun {
	return []grStopRun{
		{
			name: "request restart", own: grKeepBGPOnly, ownNLRI: grKeepBGPOnlyNLRI,
			records: true, end: grBitRequestRestart,
		},
		{
			name: signalTermName, flags: grKeepFlags{restarted: true, kept: true},
			own: grOverReturned, ownNLRI: grOverReturnedNLRI, end: grBitTerminate,
		},
		{
			name: cmdRequestShutdown, flags: grKeepFlags{restarted: true},
			own: grOverStatic, ownNLRI: grOverStaticNLRI, end: grStopShutdown,
		},
	}
}

// grStopForGood ends Ze with `request restart`, SIGTERM and `request shutdown` in turn,
// over one database and one kernel. Its goal is to prove that only the first one leaves
// a record of the BGP routes, and that no start but the next one uses it.
// Method: it looks for the record after each end and each start, and reads in the OPEN of
// the next run whether Ze says that it kept the routes. Before each end, BGP has finished
// its route selection and the kernel holds its routes, so nothing but the kind of the stop
// can be the reason that there is no record.
func grStopForGood(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: plugin/gr-stop-for-good <port>")
	}
	dir, err := grKeepScratch()
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture-owned scratch tree

	swept := "" // the route that the run before learned alone
	runs := grStopRuns()
	for i := range runs {
		if err := runs[i].drive(ctx, dir, args[0], swept); err != nil {
			return fmt.Errorf("the run that ends with %s: %w", runs[i].name, err)
		}
		swept = runs[i].own
	}
	last := grStopRun{name: "last", flags: grKeepFlags{restarted: true}}
	if err := last.drive(ctx, dir, args[0], ""); err != nil {
		return fmt.Errorf("the start after request shutdown: %w", err)
	}
	return grKeepVerdict("request restart left a record of the BGP routes for one start, and SIGTERM and request shutdown left none")
}

// drive starts Ze, judges what it says of the run before, and ends it. A run without an
// end is over once its start is judged.
func (r *grStopRun) drive(ctx context.Context, dir, port, swept string) error {
	var config textbuf.Buffer
	grKeepWriteBase(&config, grKeepPlacement{}, 30)
	grKeepWriteBGP(&config, port, "10.0.0.1", true,
		grKeepNeighborBlock{name: pipeFirst, local: addrLoopback, remote: roleIncomingSource, asn: 65001, gracefulRestart: true})
	daemon, sshPort, err := grKeepStart(ctx, dir, config.String(), strings.ReplaceAll(r.name, " ", "-")+".log")
	if err != nil {
		return err
	}
	defer daemon.stop()
	if err := grStopRequireRecord(dir, false); err != nil {
		return fmt.Errorf("after the start: %w\n%s", err, daemon.contents())
	}
	conn, err := grKeepSession(ctx, "", net.JoinHostPort(addrLoopback, port), roleIncomingSource, 65001, &r.flags)
	if err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	defer conn.Close() //nolint:errcheck // owned socket, closed after every assertion
	if r.end == nil {
		return nil
	}
	if err := r.fill(ctx, conn, sshPort, swept); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	if err := r.end(ctx, daemon, sshPort); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	if err := grStopRequireRecord(dir, r.records); err != nil {
		return fmt.Errorf("after the stop: %w\n%s", err, daemon.contents())
	}
	return nil
}

// fill gives Ze routes that a planned restart would record, and waits until BGP has
// finished its route selection. fib-kernel removes swept, a route of the run before,
// only after BGP announced that.
func (r *grStopRun) fill(ctx context.Context, conn net.Conn, sshPort, swept string) error {
	if err := grDeferAnnounce(conn, grKeepMainPath, 3, grKeepContestedNLRI, r.ownNLRI); err != nil {
		return err
	}
	if err := grDeferEndOfRIB(conn); err != nil {
		return err
	}
	if err := grKeepAwait(ctx, "the kernel routes before the stop",
		grKeepRoute{grKeepMainTable, grKeepContested, grKeepBGPGateway, grKeepBGPPriority},
		grKeepRoute{grKeepMainTable, r.own, grKeepBGPGateway, grKeepBGPPriority}); err != nil {
		return err
	}
	if swept != "" {
		if err := grKeepAwaitGone(ctx, "after the End-of-RIB", grKeepMainTable, swept); err != nil {
			return err
		}
	}
	return grDeferAwait(ctx, "the end of the route selection", func() (bool, error) {
		var status grDeferStatus
		err := storageConsumerCLI(sshPort, "show bgp update-delay", &status)
		return err == nil && !status.Holding, err
	})
}

func grStopRequireRecord(dir string, want bool) error {
	_, err := os.Stat(filepath.Join(dir, grStopRecord))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if found := err == nil; found != want {
		return fmt.Errorf("the record of the retained routes %s is there: %t, want %t", grStopRecord, found, want)
	}
	return nil
}

// grStopShutdown requires that Ze accepts `request shutdown` and ends with exit code 0.
func grStopShutdown(ctx context.Context, daemon *extra1Daemon, sshPort string) error {
	answer, err := extra1Command(sshPort, resolveRIRUser, resolveRIRPassword, cmdRequestShutdown)
	if err != nil {
		return fmt.Errorf("%w: %s", err, answer)
	}
	if !strings.Contains(answer, "shutdown initiated") {
		return fmt.Errorf("the shutdown was not accepted: %s", answer)
	}
	if err := daemon.awaitEnd(ctx, grBitEndBudget()); err != nil {
		return fmt.Errorf("after ze accepted the shutdown: %w", err)
	}
	if code := daemon.command.ProcessState.ExitCode(); code != 0 {
		return fmt.Errorf("the daemon ended with %s, want exit code 0", daemon.command.ProcessState)
	}
	return nil
}
