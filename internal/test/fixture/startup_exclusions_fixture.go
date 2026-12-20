// Design: docs/functional-tests.md -- what a daemon serves beside the config blocks it left out at start
// Related: register_startup_exclusions.go -- the registration of this driver
// Related: ui_fixture_show_bgp_peer_list_column_order.go -- observation, the started daemon and its output

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/runner"
)

const (
	startupExclusionsUsage = "parse/startup-exclusions needs two arguments: <config> peers|looking-glass"

	// startupExclusionsServing is the line ze prints once it serves.
	startupExclusionsServing = "Ze running."
	// startupExclusionsHelpText stands on the looking glass help page.
	startupExclusionsHelpText = "Ze Looking Glass"

	// startupExclusionsPortFirst starts the search for free ports, below the
	// range LeaseTestPorts falls back to. The parse suite leases no port for a
	// test, so the driver reserves its own.
	startupExclusionsPortFirst = 24000

	startupExclusionsReadyDelay    = 100 * time.Millisecond
	startupExclusionsReadyAttempts = 350
	startupExclusionsHTTPTimeout   = 10 * time.Second
	startupExclusionsCLITimeout    = 20 * time.Second
	startupExclusionsStopTimeout   = 15 * time.Second
	// startupExclusionsKillTimeout bounds the wait after each signal that ends a
	// daemon on a failure path.
	startupExclusionsKillTimeout = 5 * time.Second
)

// startupExclusionsCase is one subject of the driver: the ports its config
// writes, in the order ssh, looking glass, then BGP, and the labels its .ci
// asserts.
type startupExclusionsCase struct {
	ports []int
	// served labels the looking glass answer, and done, when it is not empty,
	// ends the report.
	served string
	done   string
	// survivor is the one BGP peer the start kept, nil when the config
	// declares none.
	survivor *startupExclusionsPeer
}

// startupExclusionsPeer is the part of a `show bgp peer` row that names the peer.
type startupExclusionsPeer struct {
	Name    string `json:"name"`
	Group   string `json:"group"`
	Address string `json:"address"`
}

// startupExclusionsCases holds the two subjects by the word that selects them.
var startupExclusionsCases = map[string]startupExclusionsCase{
	"peers": {
		ports:    []int{12222, 18443, 11790},
		served:   "LG_UP_OK",
		done:     "NARROW_STARTUP_OK",
		survivor: &startupExclusionsPeer{Name: "good-sub", Group: "mixed-group", Address: "198.51.100.2"},
	},
	"looking-glass": {
		ports:  []int{12222, 18443},
		served: "LG_HTTP_200_OK",
	},
}

// startupExclusions runs `parse/startup-exclusions <config>
// peers|looking-glass`: it starts ze on a config holding blocks ze leaves out at
// start, and requires what those blocks do not take with them. The looking
// glass answers, `ze doctor` reaches the daemon and exits 1 for its findings,
// and for `peers` the healthy grouped peer is the only BGP peer. It then stops
// ze and prints the daemon's stderr and the doctor's answer under a label each:
// the .ci asserts which block each of them names.
//
// Only the start is waited for. Every answer after it is read once, because a
// service that comes up late is one the exclusions disturbed.
func startupExclusions(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New(startupExclusionsUsage)
	}
	subject, known := startupExclusionsCases[args[1]]
	if !known {
		return fmt.Errorf("subject %q: %s", args[1], startupExclusionsUsage)
	}
	reserved, _, err := runner.ReservePorts(startupExclusionsPortFirst, len(subject.ports))
	if err != nil {
		return fmt.Errorf("reserve %d ports: %w", len(subject.ports), err)
	}
	// Deferred before the daemon's own stop, so it runs after the daemon ended.
	defer reserved.Release()
	config, err := writeStartupExclusionsConfig(args[0], subject.ports, reserved.Start)
	if err != nil {
		return err
	}

	environment := childEnvironment(os.Environ(), map[string]string{
		envConfigDirDotted:   ".",
		"XDG_DATA_HOME":      ".",
		"ze.ssh.host":        addrLoopback,
		"ze.ssh.port":        strconv.Itoa(reserved.Start),
		"ze.ssh.username":    valueTestUser,
		envSSHPasswordDotted: valueTestPassword,
	})
	daemon, err := nativeFixture{}.Observe(ctx, []string{"ze", argStart, config}, environment)
	if err != nil {
		return fmt.Errorf("start ze: %w", err)
	}
	defer killStartupExclusionsDaemon(daemon, startupExclusionsKillTimeout)

	report, err := readStartupExclusions(ctx, daemon, environment, subject, reserved.Start+1)
	if err == nil {
		err = stopStartupExclusionsDaemon(ctx, daemon)
	}
	if err != nil {
		return fmt.Errorf("%w\ndaemon stdout:\n%s\ndaemon stderr:\n%s", err, daemon.stdout.String(), daemon.stderr.String())
	}
	_, err = os.Stdout.WriteString(report.text(subject, daemon.stderr.String()))
	return err
}

// startupExclusionsReport is what the running daemon answered.
type startupExclusionsReport struct {
	doctor string
}

// readStartupExclusions waits for the daemon to serve, then asks it once for
// each thing the subject requires.
func readStartupExclusions(ctx context.Context, daemon *observation, environment []string, subject startupExclusionsCase, lgPort int) (startupExclusionsReport, error) {
	if err := awaitStartupExclusionsDaemon(ctx, daemon); err != nil {
		return startupExclusionsReport{}, err
	}

	page := textbuf.StrInt("http://"+addrLoopback+":", int64(lgPort)) + "/lg/help"
	body, err := httpGetBody(ctx, &http.Client{Timeout: startupExclusionsHTTPTimeout}, page)
	if err != nil {
		return startupExclusionsReport{}, fmt.Errorf("the looking glass does not serve: GET %s: %w", page, err)
	}
	if !strings.Contains(body, startupExclusionsHelpText) {
		return startupExclusionsReport{}, fmt.Errorf("GET %s does not hold %q: %.400q", page, startupExclusionsHelpText, body)
	}

	doctor, err := runStartupExclusionsZe(ctx, environment, 1, "doctor")
	if err != nil {
		return startupExclusionsReport{}, err
	}
	if subject.survivor != nil {
		answer, err := runStartupExclusionsZe(ctx, environment, 0, "cli", "-c", "show bgp peer | json")
		if err != nil {
			return startupExclusionsReport{}, err
		}
		if err := judgeStartupExclusionsPeers(answer, *subject.survivor); err != nil {
			return startupExclusionsReport{}, err
		}
	}
	return startupExclusionsReport{doctor: doctor}, nil
}

// text answers the labels and sections the .ci reads.
func (r startupExclusionsReport) text(subject startupExclusionsCase, daemonStderr string) string {
	var tb textbuf.Buffer
	tb.Str(subject.served).Byte('\n')
	if peer := subject.survivor; peer != nil {
		tb.Str("SURVIVING_PEER_OK: ").Str(peer.Name).Str(" in ").Str(peer.Group).Str(" (").Str(peer.Address).Str(")\n")
	}
	tb.Str("--- DAEMON STDERR ---\n").Str(daemonStderr).Byte('\n')
	tb.Str("--- DOCTOR STDOUT ---\n").Str(r.doctor).Byte('\n')
	if subject.done != "" {
		tb.Str(subject.done).Byte('\n')
	}
	return tb.String()
}

// writeStartupExclusionsConfig writes the config with its literal ports replaced
// by the reserved ones, beside the original, and answers the new file's name.
func writeStartupExclusionsConfig(source string, ports []int, reservedFirst int) (string, error) {
	data, err := os.ReadFile(source) //nolint:gosec // the .ci names its own config
	if err != nil {
		return "", err
	}
	text, err := replaceStartupExclusionsPorts(string(data), ports, reservedFirst)
	if err != nil {
		return "", fmt.Errorf("%s: %w", source, err)
	}
	target := filepath.Join(filepath.Dir(source), "run-"+filepath.Base(source))
	if err := os.WriteFile(target, []byte(text), 0o600); err != nil {
		return "", err
	}
	return target, nil
}

// replaceStartupExclusionsPorts rewrites every `port <literal>;` statement. A
// literal the config does not hold is refused: the daemon would then listen on a
// port nobody reserved.
func replaceStartupExclusionsPorts(text string, ports []int, reservedFirst int) (string, error) {
	statement := func(port int) string { return "port " + strconv.Itoa(port) + ";" }
	for index, port := range ports {
		if !strings.Contains(text, statement(port)) {
			return "", fmt.Errorf("the config holds no %q", statement(port))
		}
		text = strings.ReplaceAll(text, statement(port), statement(reservedFirst+index))
	}
	return text, nil
}

// awaitStartupExclusionsDaemon waits for the line ze prints once it serves, and
// fails at once when ze ends before it.
func awaitStartupExclusionsDaemon(ctx context.Context, daemon *observation) error {
	serving, ended := false, false
	Poll(ctx, WaitAttempts(60, startupExclusionsReadyDelay, startupExclusionsReadyAttempts), startupExclusionsReadyDelay, func() bool {
		select {
		case <-daemon.done:
			ended = true
		default: // ze still runs
		}
		serving = strings.Contains(daemon.stdout.String(), startupExclusionsServing)
		return serving || ended
	})
	if ended {
		return fmt.Errorf("ze ended with exit status %d while it had to serve", daemon.cmd.ProcessState.ExitCode())
	}
	if !serving {
		return fmt.Errorf("ze never printed %q", startupExclusionsServing)
	}
	return nil
}

// runStartupExclusionsZe runs one ze command against the daemon and answers its
// stdout. Any exit status but want is an error.
func runStartupExclusionsZe(ctx context.Context, environment []string, want int, words ...string) (string, error) {
	command := "ze " + strings.Join(words, " ")
	ctx, cancel := context.WithTimeout(ctx, startupExclusionsCLITimeout)
	defer cancel()
	code, stdout, stderr, err := runCaptured(ctx, environment, "", append([]string{"ze"}, words...)...)
	if err != nil {
		return "", fmt.Errorf("%s: %w", command, err)
	}
	if code != want {
		return "", fmt.Errorf("%s exited %d, want %d\nstdout:\n%s\nstderr:\n%s", command, code, want, stdout, stderr)
	}
	return stdout, nil
}

// judgeStartupExclusionsPeers requires the answer of `show bgp peer | json` to
// hold one row, the surviving peer's.
func judgeStartupExclusionsPeers(answer string, want startupExclusionsPeer) error {
	var rows []startupExclusionsPeer
	if err := json.Unmarshal([]byte(answer), &rows); err != nil {
		return fmt.Errorf("show bgp peer | json is not a list of peer rows: %w: %.400q", err, answer)
	}
	if len(rows) != 1 {
		return fmt.Errorf("show bgp peer | json lists %d peers, want the 1 that survived: %s", len(rows), answer)
	}
	if rows[0] != want {
		return fmt.Errorf("the surviving peer is %+v, want %+v", rows[0], want)
	}
	return nil
}

// stopStartupExclusionsDaemon asks ze to stop and waits for its end, so its
// stderr is complete. A ze that ended before the request is an error.
func stopStartupExclusionsDaemon(ctx context.Context, daemon *observation) error {
	if err := daemon.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		return fmt.Errorf("stop ze: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, startupExclusionsStopTimeout)
	defer cancel()
	select {
	case <-daemon.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("ze did not end after SIGTERM: %w", ctx.Err())
	}
}

// killStartupExclusionsDaemon ends a daemon that still runs when the driver
// returns, so no listener outlives the port reservation. It asks with SIGTERM
// first, because ze then ends the processes it forked, and kills ze only when
// that wait ended. grace bounds the wait after each of the two signals.
func killStartupExclusionsDaemon(daemon *observation, grace time.Duration) {
	for _, signal := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		select {
		case <-daemon.done:
			return
		default: // ze still runs
		}
		_ = daemon.cmd.Process.Signal(signal) //nolint:errcheck // it ended between the check and the signal
		select {
		case <-daemon.done:
			return
		case <-time.After(grace):
		}
	}
}
