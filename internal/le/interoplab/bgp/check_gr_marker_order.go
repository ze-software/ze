// Design: docs/architecture/testing/interop.md -- the End-of-RIB of a restarted Ze against FRR and BIRD as helpers.
// Related: check_gr_marker_order_predicate.go -- the predicates that judge every observation of this file.
// Related: prepare_gr_marker_order.go -- the supervisor that keeps the kernel routes, and the first capture.
// Related: speaker_gr_marker.go -- the source of the routes and the sink behind the helper.
// Related: register_gr_marker_order.go -- registers both checkers.
// RFC: standards/rfc/short/rfc4724.md -- Section 4, both sides of a restart.
package bgp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	scenarioGRMarkerOrderFRR  = "bgp-gr-restart-marker-order-frr"
	scenarioGRMarkerOrderBIRD = "bgp-gr-restart-marker-order-bird"

	grMarkerFirstPhase   = "first"
	grMarkerRestartPhase = "restart"

	// grMarkerSourceHost is the last octet of the first speaker (scenarioPeers).
	grMarkerSourceHost uint8 = 10

	// grMarkerSinkRecord is the --result of speaker2-args in both scenarios.
	grMarkerSinkRecord = "/tmp/gr-marker-sink.log"
	// grMarkerSinkPath is the AS_PATH of each route at the sink: the helper, Ze and
	// the source, from the configurations and speaker-args.
	grMarkerSinkPath = "65002 65001 65004"

	grMarkerTimeout = 2 * time.Minute
	// grMarkerRestartTimeout is longer than the 120 seconds for which a restarted Ze
	// waits at most for its neighbors, so a red names what the sink read after that.
	grMarkerRestartTimeout = 4 * time.Minute
)

// grMarkerHelper is what differs between FRR and BIRD: the commands of the daemon and
// how its answers are read.
type grMarkerHelper struct {
	scenario, container string
	host                uint8
	// enable starts the session with ze, which the configuration holds down.
	enable func(ze string) []string
	// show prints the session state that state reads.
	show  func(ze string) []string
	state func(output, ze string) (string, error)
	// routes prints the whole table, from which table reads the routes of ze.
	routes []string
	table  func(output, ze string) (map[netip.Prefix]bool, error)
	// retention prints what retained reads: that the helper keeps table, the routes
	// of ze, as stale ones.
	retention func(ze string) []string
	retained  func(output, ze string, table []netip.Prefix) error
}

var grMarkerFRR = grMarkerHelper{
	scenario: scenarioGRMarkerOrderFRR, container: peerFRR, host: frrHostNumber,
	enable: func(ze string) []string {
		return []string{cmdVtysh, "-c", frrConfigureTerminal, "-c", frrRouterBGP65002, "-c", "no neighbor " + ze + " shutdown"}
	},
	show:   func(ze string) []string { return []string{cmdVtysh, "-c", "show bgp neighbor " + ze + frrJSONSuffix} },
	state:  filterWaitFRRState,
	routes: []string{cmdVtysh, "-c", "show bgp ipv4 unicast" + frrJSONSuffix},
	table:  grMarkerFRRTable,
	retention: func(string) []string {
		return []string{cmdVtysh, "-c", "show bgp ipv4 unicast" + frrJSONSuffix}
	},
	retained: requireGRMarkerFRRStale,
}

var grMarkerBIRD = grMarkerHelper{
	scenario: scenarioGRMarkerOrderBIRD, container: peerBIRD, host: grRetentionBIRDHost,
	enable: func(string) []string { return []string{cmdBirdc, "enable " + birdZeProtocol} },
	show:   func(string) []string { return []string{cmdBirdc, "show protocols all " + birdZeProtocol} },
	state:  filterWaitBIRDState,
	routes: []string{cmdBirdc, "show route"},
	table:  grMarkerBIRDTable,
	retention: func(string) []string {
		return []string{cmdBirdc, "show protocols all " + birdZeProtocol}
	},
	retained: requireGRMarkerBIRDActive,
}

func checkGRMarkerOrderFRR(ctx context.Context, check *interoplab.CheckContext) error {
	return checkGRMarkerOrder(ctx, check, &grMarkerFRR)
}

func checkGRMarkerOrderBIRD(ctx context.Context, check *interoplab.CheckContext) error {
	return checkGRMarkerOrder(ctx, check, &grMarkerBIRD)
}

// checkGRMarkerOrder proves that a helper keeps the routes of Ze over a planned restart,
// because the End-of-RIB of Ze follows its last route (AC-1 and AC-5 of
// spec-bgp-graceful-restart-rfc-defects-2-restart-marker). A source gives Ze
// grMarkerPrefixes routes, and a sink behind the helper records what the helper sends.
//
//   - Assertions 1 to 6, the first session: Ze and its kernel hold the table before the
//     helper may connect. The helper and the sink then hold it, and on the wire the one
//     End-of-RIB follows the last prefix. Both bits of the OPEN are clear.
//   - Assertions 7 to 11, while Ze is down: Ze ended with the status of a planned
//     restart. The helper has no session, says that it retains the routes, and still
//     holds the table. FRR says it with a mark on each path. BIRD has no such mark, and
//     says it once for the protocol. The kernel holds the routes, and the sink read no
//     withdrawal. The whole first capture has no NOTIFICATION.
//   - Assertion 12: the source drops one prefix, and Ze starts again.
//   - Assertions 13 to 16, the second session: the sink reads the withdrawal of the
//     dropped prefix and of no other one. The capture has the Restart State bit, the
//     Forwarding State bit, every prefix that is left, one End-of-RIB, and no withdrawal.
//     So the helper held the dropped prefix as a stale one until that End-of-RIB.
//
// The source announces a fence after the End-of-RIB of Ze. A record that holds it is
// later than everything the End-of-RIB made the helper send.
func checkGRMarkerOrder(ctx context.Context, check *interoplab.CheckContext, helper *grMarkerHelper) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, helper.scenario, assertion, cause)
	}
	run, err := newGRMarkerRun(check, helper)
	if err != nil {
		return fail(1, err)
	}
	for index, step := range run.steps() {
		if err := step(ctx); err != nil {
			return fail(index+1, fmt.Errorf("%w (retained captures: %s)", err, run.directory))
		}
	}
	return nil
}

// grMarkerRun is one run of the scenario against one helper.
type grMarkerRun struct {
	lab                    interoplab.CheckerLab
	helper                 *grMarkerHelper
	directory              string
	ze, helperAddr, source string
}

func newGRMarkerRun(check *interoplab.CheckContext, helper *grMarkerHelper) (*grMarkerRun, error) {
	if !check.Network.IPv4.IsValid() {
		return nil, errors.New(helper.scenario + " has no selected IPv4 network")
	}
	directory, err := retainedProofDirectory(check)
	if err != nil {
		return nil, err
	}
	return &grMarkerRun{
		lab: check.Lab, helper: helper, directory: directory,
		ze:         networkHostAddress(check.Network, zeHostNumber),
		helperAddr: networkHostAddress(check.Network, helper.host),
		source:     networkHostAddress(check.Network, grMarkerSourceHost),
	}, nil
}

// steps answers the assertions in their order. The first one has the number 1.
func (run *grMarkerRun) steps() []func(context.Context) error {
	all, kept := grMarkerTable(false), grMarkerTable(true)
	dropped := []netip.Prefix{grMarkerPrefix(grMarkerDroppedIndex)}
	fence := []netip.Prefix{grMarkerFence}
	fenced := slices.Concat(kept, fence)
	first := grMarkerCapture(grMarkerFirstPhase, run.helper.host)
	restart := grMarkerCapture(grMarkerRestartPhase, run.helper.host)
	cold := grMarkerRestartFlags{}
	restarted := grMarkerRestartFlags{restarted: true, forwarding: true}

	return []func(context.Context) error{
		// 1 to 3: the table is in Ze and in its kernel, and nothing is under way.
		func(ctx context.Context) error { return waitZePeerState(ctx, run.lab, run.source, grMarkerTimeout) },
		func(ctx context.Context) error { return run.waitSelected(ctx, len(all)) },
		func(ctx context.Context) error { return run.waitKernel(ctx, all) },
		// 4 to 6: the helper connects, and holds the table when the marker arrives.
		func(ctx context.Context) error {
			return run.exec(ctx, run.helper.container, run.helper.enable(run.ze))
		},
		func(ctx context.Context) error {
			if err := run.waitSink(ctx, grMarkerTimeout, all, nil); err != nil {
				return err
			}
			return run.requireHelper(ctx, all)
		},
		func(ctx context.Context) error { return run.waitWire(ctx, first, cold, all) },
		// 7 to 11: Ze is down until assertion 12 starts it.
		run.stop,
		func(ctx context.Context) error { return run.requireRetained(ctx, all) },
		func(ctx context.Context) error { return run.waitKernel(ctx, all) },
		func(ctx context.Context) error { return run.waitSink(ctx, grMarkerTimeout, all, nil) },
		func(ctx context.Context) error { return run.finishWire(ctx, first, cold, all, nil) },
		// 12: what the source does not announce again, and the next start.
		func(ctx context.Context) error { return run.startAgain(ctx, restart) },
		// 13 to 16: only the marker tells the helper that the prefix is gone.
		func(ctx context.Context) error { return run.waitSink(ctx, grMarkerRestartTimeout, kept, dropped) },
		func(ctx context.Context) error { return run.waitWire(ctx, restart, restarted, kept) },
		func(ctx context.Context) error {
			if err := run.lab.Signal(ctx, peerSpeaker, "USR1"); err != nil {
				return err
			}
			if err := run.waitSink(ctx, grMarkerTimeout, fenced, dropped); err != nil {
				return err
			}
			return run.requireHelper(ctx, fenced)
		},
		func(ctx context.Context) error { return run.finishWire(ctx, restart, restarted, kept, fence) },
	}
}

// exec runs command in a container. Exec answers every failure of it as an error.
func (run *grMarkerRun) exec(ctx context.Context, container string, command []string) error {
	_, err := run.lab.Exec(ctx, container, command, queryEnvironment(container, command))
	return err
}

// wait asks container for command until judge accepts the answer. judge MUST refuse an
// empty answer. A timeout carries the last verdict and not the answer, which is a table
// of thousands of lines or a whole capture.
func (run *grMarkerRun) wait(ctx context.Context, container string, command []string, timeout time.Duration, description string, judge func(string) error) error {
	var verdict error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: timeout, Interval: time.Second, Description: description}, func(probe context.Context) (bool, error) {
		output, err := queryAnswered(probe, run.lab, container, command)
		if err != nil {
			return false, err
		}
		verdict = judge(output)
		return verdict == nil, nil
	}, func(passed bool) bool { return passed })
	if err == nil {
		return nil
	}
	if verdict == nil {
		return err
	}
	return fmt.Errorf("%w (last verdict: %w)", err, verdict)
}

// quiesce waits until Ze has written what it owes its neighbors.
func (run *grMarkerRun) quiesce(ctx context.Context) error {
	return run.exec(ctx, "ze", zeCommand("request quiesce"))
}

// waitSelected waits until Ze selected count routes, then until it settled them.
func (run *grMarkerRun) waitSelected(ctx context.Context, count int) error {
	err := run.wait(ctx, "ze", zeCommand("show rib bgp | best | count"), grMarkerTimeout,
		"every route of the source selected", func(output string) error { return requireGRMarkerSelected(output, count) })
	if err != nil {
		return err
	}
	return run.quiesce(ctx)
}

// requireGRMarkerSelected judges the answer of `show rib bgp | best | count`.
func requireGRMarkerSelected(output string, count int) error {
	var answer struct {
		Count *int `json:"count"`
	}
	if err := json.Unmarshal([]byte(output), &answer); err != nil {
		return fmt.Errorf("decode the number of selected routes: %w", err)
	}
	if answer.Count == nil {
		return errors.New("ze printed no count of its selected routes")
	}
	if *answer.Count != count {
		return fmt.Errorf("ze selected %d routes, want %d", *answer.Count, count)
	}
	return nil
}

// grMarkerKernelRoutes lists the routes of Ze in the main table of the kernel.
var grMarkerKernelRoutes = []string{"ip", "-N", "-4", ipObjectRoute, ipActionShow, ipOptionTable, ipTableMain, ipOptionProto, ipProtoZe}

// waitKernel waits until the main table of the kernel holds table as routes of Ze.
func (run *grMarkerRun) waitKernel(ctx context.Context, table []netip.Prefix) error {
	return run.wait(ctx, "ze", grMarkerKernelRoutes, grMarkerTimeout, "the routes of ze in its kernel",
		func(output string) error { return requireGRMarkerKernel(output, table) })
}

// requireHelper waits until the session of the helper with Ze is Established, and then
// reads its table.
func (run *grMarkerRun) requireHelper(ctx context.Context, table []netip.Prefix) error {
	if err := run.waitState(ctx, true); err != nil {
		return err
	}
	return run.requireTable(ctx, table)
}

// requireRetained waits until the helper has no session with Ze and says that it retains
// table. The helper can say so a moment after the session is lost. Then it reads the
// table.
func (run *grMarkerRun) requireRetained(ctx context.Context, table []netip.Prefix) error {
	if err := run.waitState(ctx, false); err != nil {
		return err
	}
	helper := run.helper
	err := run.wait(ctx, helper.container, helper.retention(run.ze), grMarkerTimeout, "the helper retains the routes of ze",
		func(output string) error { return helper.retained(output, run.ze, table) })
	if err != nil {
		return err
	}
	return run.requireTable(ctx, table)
}

// waitState waits until the helper says that its session with Ze is Established, or is
// not.
func (run *grMarkerRun) waitState(ctx context.Context, established bool) error {
	helper := run.helper
	return run.wait(ctx, helper.container, helper.show(run.ze), grMarkerTimeout, "the helper's session with ze", func(output string) error {
		state, err := helper.state(output, run.ze)
		if err != nil {
			return err
		}
		return requireGRMarkerState(state, established)
	})
}

// requireTable reads the table of the helper once: a route that is missing now was not
// kept, whatever comes later.
func (run *grMarkerRun) requireTable(ctx context.Context, table []netip.Prefix) error {
	helper := run.helper
	output, err := run.lab.Query(ctx, helper.container, helper.routes, nil)
	if err != nil {
		return err
	}
	held, err := helper.table(output, run.ze)
	if err != nil {
		return err
	}
	return requireGRMarkerPrefixes("the helper holds from ze", held, table)
}

// waitSink waits until the record of the sink ends with table, and holds the
// withdrawals of withdrawn alone.
func (run *grMarkerRun) waitSink(ctx context.Context, timeout time.Duration, table, withdrawn []netip.Prefix) error {
	return run.wait(ctx, peerSpeaker2, []string{cmdCat, grMarkerSinkRecord}, timeout, "what the helper sent the sink",
		func(output string) error { return requireGRMarkerSink(output, table, withdrawn) })
}

// stop asks Ze for a planned restart and waits for its end.
func (run *grMarkerRun) stop(ctx context.Context) error {
	if err := run.exec(ctx, "ze", zeCommand(niBGPRequestRestart)); err != nil {
		return err
	}
	return run.waitStopped(ctx, requireGRMarkerStopped)
}

// waitStopped waits until the supervisor recorded an exit status of Ze that judge
// accepts.
func (run *grMarkerRun) waitStopped(ctx context.Context, judge func(string) error) error {
	return run.wait(ctx, "ze", []string{cmdCat, grMarkerStopped}, niBGPStopTimeout, "the end of ze", judge)
}

// startAgain makes the source drop its prefix, and starts Ze with a new capture. The
// source has no session now, so it applies the order before it announces its table.
func (run *grMarkerRun) startAgain(ctx context.Context, capture packetCapture) error {
	if err := run.lab.Signal(ctx, peerSpeaker, "USR2"); err != nil {
		return err
	}
	return run.startZe(ctx, capture)
}

// startZe starts capture, waits until it listens, and lets the supervisor start Ze.
func (run *grMarkerRun) startZe(ctx context.Context, capture packetCapture) error {
	script, err := capture.command()
	if err != nil {
		return err
	}
	if err := run.lab.ExecDetached(ctx, "ze", []string{"sh", "-c", script}, nil); err != nil {
		return err
	}
	if err := capture.waitActivated(ctx, run.lab); err != nil {
		return err
	}
	return run.exec(ctx, "ze", []string{exabgpBridgeCmdTouch, grMarkerStart})
}

// judgeWire judges the base64 text of one capture, whole or still running.
func (run *grMarkerRun) judgeWire(encoded string, open grMarkerRestartFlags, table, later []netip.Prefix) error {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return err
	}
	ze, err := netip.ParseAddr(run.ze)
	if err != nil {
		return err
	}
	helper, err := netip.ParseAddr(run.helperAddr)
	if err != nil {
		return err
	}
	connections, err := decodeGRMarkerWire(raw, ze, helper)
	if err != nil {
		return err
	}
	session, err := grMarkerSession(connections)
	if err != nil {
		return err
	}
	if err := requireGRMarkerOpen(session, open); err != nil {
		return err
	}
	return requireGRMarkerOrder(session, table, later)
}

// waitWire waits until the running capture holds the table and its End-of-RIB, then
// until Ze wrote what it owed. A second End-of-RIB can still come, so finishWire judges
// the capture again. One that never passes is ended and retained here.
func (run *grMarkerRun) waitWire(ctx context.Context, capture packetCapture, open grMarkerRestartFlags, table []netip.Prefix) error {
	err := run.waitCapture(ctx, capture, grMarkerTimeout, "the table and the End-of-RIB on the wire",
		func(encoded string) error { return run.judgeWire(encoded, open, table, nil) })
	if err != nil {
		return err
	}
	return run.quiesce(ctx)
}

// waitCapture waits until judge accepts the base64 text of the running capture. One that
// never passes is ended and retained here.
func (run *grMarkerRun) waitCapture(ctx context.Context, capture packetCapture, timeout time.Duration, what string, judge func(string) error) error {
	err := run.wait(ctx, "ze", []string{cmdBase64, capture.file()}, timeout, what, judge)
	if err == nil {
		return nil
	}
	finishing, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	_, retainErr := run.retainWire(finishing, capture)
	return errors.Join(err, retainErr)
}

// finishWire ends the capture and judges it whole. The helper can hold later before the
// capture does (finishCapture).
func (run *grMarkerRun) finishWire(ctx context.Context, capture packetCapture, open grMarkerRestartFlags, table, later []netip.Prefix) error {
	return run.finishCapture(ctx, capture, "the routes after the End-of-RIB on the wire",
		func(encoded string) error { return run.judgeWire(encoded, open, table, later) })
}

// finishCapture ends the capture, retains it, and lets judge decide its base64 text. A
// capture that lost a packet proves nothing.
//
// tcpdump gets its packets from the kernel up to a second late, and one that is stopped
// before that never writes them. So judge must accept the running capture first.
func (run *grMarkerRun) finishCapture(ctx context.Context, capture packetCapture, what string, judge func(string) error) error {
	written := run.wait(ctx, "ze", []string{cmdBase64, capture.file()}, grMarkerTimeout, what, judge)
	finishing, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	encoded, err := run.retainWire(finishing, capture)
	if written != nil {
		return errors.Join(written, err)
	}
	if err != nil {
		return err
	}
	log, err := run.lab.Query(ctx, "ze", []string{cmdCat, capture.log()}, nil)
	if err != nil {
		return err
	}
	if _, err := packetCaptureComplete(log, capture.packets); err != nil {
		return err
	}
	return judge(encoded)
}

// retainWire ends the capture, writes it into the proof directory, and answers it as
// base64 text.
func (run *grMarkerRun) retainWire(ctx context.Context, capture packetCapture) (string, error) {
	if err := run.exec(ctx, "ze", stopPacketCaptureCommand()); err != nil {
		return "", err
	}
	if err := capture.waitCompleted(ctx, run.lab, "ze", "0", 10*time.Second); err != nil {
		return "", err
	}
	encoded, err := run.lab.Query(ctx, "ze", []string{cmdBase64, capture.file()}, nil)
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return "", err
	}
	return encoded, os.WriteFile(filepath.Join(run.directory, filepath.Base(capture.file())), raw, 0o600)
}
