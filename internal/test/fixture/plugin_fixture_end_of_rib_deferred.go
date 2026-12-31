// Design: docs/architecture/testing/runner-architecture.md -- compiled fixtures that a .ci drives
// Overview: plugin_fixture_end_of_rib_table.go -- the table, its reader and what one session must deliver
// Related: plugin_fixture_gr_restart_defers.go -- the configuration and the status of the startup delay
// Related: plugin_fixture_gr_restart_state_bit.go -- grBitRequestRestart, the planned restart
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, the End-of-RIB of a start that deferred its selection
package fixture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// The peer of the network instance blue, and the address of Ze in blue.
	eorImportCustomer = "203.0.113.2"
	eorImportZe       = "203.0.113.1"

	// How the two processes of plugin/end-of-rib-imported-table wait for each other. The
	// customer runs in the network namespace behind the VRF of blue, the other one not.
	eorImportRestarted = "eor-import-restarted"
	eorImportReleased  = "eor-import-released"
	eorImportVerdict   = "eor-import-verdict"
	eorImportChecked   = "eor-import-checked"
	eorImportPassed    = "passed"

	eorImportStatus = "show network instance blue bgp update-delay"
	eorImportPeer   = "show network instance blue bgp peer | limit name customer"

	// Why a hold ended that every awaited neighbor and the selection let go.
	eorDeferredConverged = "converged"
)

// eorImportRoles are the two processes of plugin/end-of-rib-imported-table.
var eorImportRoles = map[string]func(ctx context.Context, port string) error{
	"ze":       eorImportRunZe,
	"customer": eorImportRunCustomer,
}

// endOfRIBSessionEndsFirst starts Ze again with `request restart`. Its goal is to prove
// that a session which ends during the startup delay gets no End-of-RIB, and that the
// next session of that neighbor gets its own, after the table. Method: the second
// neighbor owes Ze its End-of-RIB when it ends its session, so nothing can have let the
// marker go. It reads that connection to its end, and then judges the new one.
func endOfRIBSessionEndsFirst(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: plugin/end-of-rib-session-ends-first <port>")
	}
	port := args[0]
	dir, err := filepath.Abs(".")
	if err != nil {
		return err
	}
	if err := eorDeferredRestart(ctx, dir, grDeferConfig(port, false), func(sshPort string) error {
		return grDeferWith(ctx, sshPort, port, func(ctx context.Context, run *grDeferRun) error {
			return eorDeferredSessions(ctx, port, run)
		})
	}); err != nil {
		return err
	}
	_, err = os.Stderr.WriteString("OK: the session that ended during the startup delay got no End-of-RIB, and the next one got its own after the table\n")
	return err
}

// eorDeferredRestart runs scenario against a daemon that `request restart` started. The
// daemon before it only ends.
func eorDeferredRestart(ctx context.Context, dir, config string, scenario func(sshPort string) error) error {
	before, sshPort, err := storageConsumerDaemon(ctx, dir, config, "before-restart.log")
	if err != nil {
		return err
	}
	restartErr := grBitRequestRestart(ctx, before, sshPort)
	before.stop() // Before the next start, which can get the same process number.
	if restartErr != nil {
		return fmt.Errorf("the first start: %w\n%s", restartErr, before.contents())
	}
	after, sshPort, err := storageConsumerDaemon(ctx, dir, config, "after-restart.log")
	if err != nil {
		return err
	}
	defer after.stop()
	if err := scenario(sshPort); err != nil {
		return fmt.Errorf("the start after request restart: %w\n%s", err, after.contents())
	}
	return nil
}

func eorDeferredSessions(ctx context.Context, port string, run *grDeferRun) error {
	table, err := eorTableAnnounce(run.first)
	if err != nil {
		return err
	}
	if err := grDeferEndOfRIB(run.first); err != nil {
		return err
	}
	held := grDeferStatus{
		// refuse-by-default: guards endOfRIBSessionEndsFirst -- the answer Ze has to give, compared and never reported as one
		Holding: true, Reason: grDeferNotReleased, Default: true, MaxDelay: 120, Expected: 2, Held: 2, Converged: 1,
	}
	if err := eorDeferredAwaitStatus(ctx, "both neighbors held", run.status, held); err != nil {
		return err
	}
	if err := run.sentNothing(roleIncomingDest); err != nil {
		return err
	}
	if err := eorDeferredEnd(run.second); err != nil {
		return fmt.Errorf("the session that ends during the startup delay: %w", err)
	}
	if err := eorTableAwaitDown(ctx, run.sshPort); err != nil {
		return err
	}
	held.Held = 1
	if err := eorDeferredAwaitStatus(ctx, "the ended session forgotten, its neighbor still awaited", run.status, held); err != nil {
		return err
	}

	next, err := eorTableReconnect(ctx, port, 65002)
	if err != nil {
		return err
	}
	defer next.Close() //nolint:errcheck // owned socket, closed after every assertion
	if err := grDeferEndOfRIB(next); err != nil {
		return err
	}
	if _, err := eorTableJudge(run.sshPort, run.first, next, table, []byte{24, 10, 254, 11}); err != nil {
		return fmt.Errorf("the session after it: %w", err)
	}
	status, err := run.status()
	if err != nil {
		return err
	}
	if status.Reason != eorDeferredConverged {
		return fmt.Errorf("the hold did not end with the End-of-RIB of the new session: %+v", status)
	}
	return nil
}

// eorDeferredEnd ends the session on conn with a Cease and reads to the end of the
// connection. Ze owes that session nothing, so one octet from it is an error.
func eorDeferredEnd(conn net.Conn) error {
	cease := &message.Notification{ErrorCode: message.NotifyCease, ErrorSubcode: message.NotifyCeaseAdminShutdown}
	if _, err := conn.Write(message.PackTo(cease, nil)); err != nil {
		return err
	}
	if err := conn.SetReadDeadline(time.Now().Add(WaitBudget(20, 15*time.Second))); err != nil {
		return err
	}
	sent, err := io.ReadAll(conn)
	if err != nil {
		return fmt.Errorf("read to the end of the connection: %w", err)
	}
	if len(sent) != 0 {
		return fmt.Errorf("ze sent %x during the startup delay, want nothing", sent)
	}
	return nil
}

// eorDeferredAwaitStatus waits until read answers want.
func eorDeferredAwaitStatus(ctx context.Context, what string, read func() (grDeferStatus, error), want grDeferStatus) error {
	var status grDeferStatus
	if err := grDeferAwait(ctx, what, func() (bool, error) {
		var err error
		status, err = read()
		return status == want, err
	}); err != nil {
		return fmt.Errorf("%w: the startup delay is %+v, want %+v", err, status, want)
	}
	return nil
}

// endOfRIBImportedTable is one of the two processes that prove the order for a peer of
// the network instance blue, whose routes are all imported from the default instance.
// Method: the peer of blue is done at once, so only the selection of the default
// instance, whose neighbor has not sent its End-of-RIB, can keep blue waiting. The
// customer reads its connection only after that neighbor is done, so a marker that left
// earlier is the first thing it reads.
func endOfRIBImportedTable(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: plugin/end-of-rib-imported-table <ze|customer> <port>")
	}
	run, known := eorImportRoles[args[0]]
	if !known {
		return fmt.Errorf("unknown role %q: want ze or customer", args[0])
	}
	return run(ctx, args[1])
}

// eorImportRunZe runs the daemon and the neighbor of the default instance.
func eorImportRunZe(ctx context.Context, port string) error {
	dir, err := filepath.Abs(".")
	if err != nil {
		return err
	}
	if err := eorDeferredRestart(ctx, dir, eorImportConfig(port), func(sshPort string) error {
		return eorImportJudge(ctx, port, sshPort)
	}); err != nil {
		return err
	}
	_, err = os.Stderr.WriteString("OK: the peer of blue read the imported table and then one End-of-RIB, after the default instance selected\n")
	return err
}

func eorImportJudge(ctx context.Context, port, sshPort string) error {
	if err := busWriteAtomicFile(eorImportRestarted, eorImportPassed); err != nil {
		return err
	}
	feeder, err := grDeferConnect(ctx, port, roleIncomingSource, 65001)
	if err != nil {
		return fmt.Errorf("the session of the default instance: %w", err)
	}
	defer feeder.Close() //nolint:errcheck // owned socket, closed after every assertion
	if _, err := eorTableAnnounce(feeder); err != nil {
		return err
	}
	if err := eorTableAwaitCount(ctx, sshPort, "the table of the default instance stored",
		"show rib | limit protocol bgp | received | count", eorTablePrefixes); err != nil {
		return err
	}
	blue := func() (grDeferStatus, error) {
		var status grDeferStatus
		err := storageConsumerCLI(sshPort, eorImportStatus, &status)
		return status, err
	}
	if err := eorDeferredAwaitStatus(ctx, "blue done but for the selection of the default instance", blue, grDeferStatus{
		// refuse-by-default: guards eorImportRunZe -- the answer Ze has to give, compared and never reported as one
		Holding: true, Reason: grDeferNotReleased, MaxDelay: 10, Expected: 1, Held: 1, Converged: 1,
	}); err != nil {
		return err
	}
	if err := eorImportCounter(sshPort, columnEORSent, 0); err != nil {
		return err
	}
	if err := eorImportCounter(sshPort, "updates-sent", 0); err != nil {
		return err
	}

	if err := busWriteAtomicFile(eorImportReleased, eorImportPassed); err != nil {
		return err
	}
	if err := grDeferEndOfRIB(feeder); err != nil {
		return err
	}
	if err := eorImportAwaitFile(ctx, eorImportVerdict); err != nil {
		return err
	}
	verdict, err := os.ReadFile(eorImportVerdict)
	if err != nil {
		return err
	}
	if string(verdict) != eorImportPassed {
		return fmt.Errorf("the peer of blue: %s", verdict)
	}
	// What Ze still owes the peer of blue, a second marker for one, is out after this.
	if err := storageConsumerCLI(sshPort, grDeferQuiesce, nil); err != nil {
		return err
	}
	if err := eorImportCounter(sshPort, columnEORSent, 1); err != nil {
		return err
	}
	status, err := blue()
	if err != nil {
		return err
	}
	if status.Reason != eorDeferredConverged {
		return fmt.Errorf("the hold of blue did not end with the selection: %+v", status)
	}
	return busWriteAtomicFile(eorImportChecked, eorImportPassed)
}

// eorImportCounter requires that counter of the peer of blue is want.
func eorImportCounter(sshPort, counter string, want int) error {
	var answer any
	if err := storageConsumerCLI(sshPort, eorImportPeer, &answer); err != nil {
		return err
	}
	rows, err := bgpPeerRowsOf(answer)
	if err != nil {
		return err
	}
	if len(rows) != 1 {
		return fmt.Errorf("%s has %d rows, want 1", eorImportPeer, len(rows))
	}
	value, present := rows[0][counter]
	if !present {
		return fmt.Errorf("the row of the peer of blue has no %s", counter)
	}
	if got := number07(value); got != want {
		return fmt.Errorf("%s of the peer of blue is %v, want %v", counter, got, want)
	}
	return nil
}

// eorImportRunCustomer is the peer of blue. It writes what it found to eorImportVerdict,
// for the process that has the daemon, and keeps its session until that one is done.
func eorImportRunCustomer(ctx context.Context, port string) error {
	if err := eorImportAwaitFile(ctx, eorImportRestarted); err != nil {
		return err
	}
	conn, err := dialRoleOpenProbe(ctx, net.JoinHostPort(eorImportZe, port), eorImportCustomer)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // owned socket, closed after every assertion
	verdict := eorImportPassed
	readErr := eorImportRead(ctx, conn)
	if readErr != nil {
		verdict = readErr.Error()
	}
	if err := busWriteAtomicFile(eorImportVerdict, verdict); err != nil {
		return errors.Join(readErr, err)
	}
	if readErr != nil {
		return readErr
	}
	return eorImportAwaitFile(ctx, eorImportChecked)
}

func eorImportRead(ctx context.Context, conn net.Conn) error {
	if _, err := grDeferHandshake(conn, 65002, true); err != nil {
		return err
	}
	if err := grDeferEndOfRIB(conn); err != nil {
		return err
	}
	if err := eorImportAwaitFile(ctx, eorImportReleased); err != nil {
		return err
	}
	table, _ := eorTableUpdates()
	reader := &eorTableReader{conn: conn, want: table, seen: make(map[string]bool, len(table))}
	if err := reader.readPrefixes(len(table)); err != nil {
		return err
	}
	return reader.readMarker()
}

// eorImportAwaitFile waits for a file that the other process writes.
func eorImportAwaitFile(ctx context.Context, path string) error {
	const delay = 100 * time.Millisecond
	var missing error
	if Poll(ctx, WaitAttempts(80, delay, 900), delay, func() bool {
		_, missing = os.Stat(path)
		// refuse-by-default: guards Poll -- the file is not there yet; missing is returned on expiry.
		return missing == nil
	}) {
		return nil
	}
	return fmt.Errorf("the other process never wrote its file: %w", missing)
}

// eorImportConfig answers the configuration of Ze. The next hop of the table, 192.0.2.1,
// is on the network of eth0. The default instance writes no update-delay, so its bound
// is the 120 seconds of a start after `request restart`.
func eorImportConfig(port string) string {
	const session = "family { ipv4/unicast { prefix { maximum 10000; } } } capability { graceful-restart { short-lived { restart-time 120; } } } }\n" +
		"behavior { group-updates disable; }\nfilter { import { final accept; } export { final accept; } }\n}\n"
	var config textbuf.Buffer
	config.Str("system { authentication { user ").Str(resolveRIRUser).Str(" { password ").Quoted(extra1AdminHash).Str("; profile [ admin ]; } } }\n")
	config.Str("environment { ssh { enabled true; server main { ip 127.0.0.1; port 0; } } }\n")
	config.Str("interface {\nbackend kernel;\n")
	config.Str("ethernet eth0 { unit 0 { ipv4 { address [ 192.0.2.254/24 ]; } } }\n")
	config.Str("ethernet eth1 { unit 0 { ipv4 { address [ ").Str(eorImportZe).Str("/24 ]; } } }\n}\n")
	config.Str("bus { endpoint rib { internal rib; } endpoint gr { internal bgp-gr; } endpoint bgp-rib { internal bgp-rib; } }\n")
	config.Str("bgp {\nrouter-id 10.0.0.1; session { asn { local 65000; } }\npeer feeder {\n")
	config.Str("connection { local { ip 127.0.0.1; port ").Str(port).Str("; accept true; } remote { ip ").Str(roleIncomingSource).Str("; connect false; } }\n")
	config.Str("session { asn { remote 65001; } ").Str(session).Str("}\n")
	config.Str("network { instance blue {\ntable 1001; interface [ eth1 ];\nimport { from default { ipv4 { final accept; } } }\n")
	config.Str("bgp {\nrouter-id ").Str(eorImportZe).Str("; session { asn { local 65000; } }\nupdate-delay { max-delay 10; }\npeer customer {\n")
	config.Str("connection { local { ip ").Str(eorImportZe).Str("; port ").Str(port).Str("; accept true; } remote { ip ").Str(eorImportCustomer).Str("; connect false; } }\n")
	config.Str("session { asn { remote 65002; } ").Str(session).Str("}\n} }\n")
	return config.String()
}
