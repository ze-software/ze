// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: register_exabgp_standalone_driver.go -- the registration of this driver

package fixture

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	standaloneDriverUsage = "usage: exabgp/standalone-driver <want-status> <argv...>"
	// standaloneExitPercent and standaloneExitFallback bound the whole run. The
	// script ends by itself, so a wrapper that outlives them is one that waits
	// for the end of its own input.
	standaloneExitPercent  = 25
	standaloneExitFallback = 15 * time.Second
	// standalonePipeDelay bounds the wait for a child that kept stderr open.
	standalonePipeDelay = 5 * time.Second

	standaloneAnnounce = "nlri add 203.0.113.0/24"
)

// standaloneWithdrawals are the commands that take a route back.
var standaloneWithdrawals = []string{"nlri del", "restore-configured"}

// standaloneRequest is one framed request of the wrapper: its id, then its verb.
var standaloneRequest = regexp.MustCompile(`^#(\d+)\s+(\S+)`)

// standaloneRun is what one wrapper wrote and how it ended.
type standaloneRun struct {
	lines  []string
	stderr string
	status int
}

// standaloneDriver implements
// `le test fixture exabgp/standalone-driver <want-status> <argv...>`. It starts
// `ze exabgp plugin` over argv with no hub, plays the daemon on its standard
// streams, and checks its exit status and what it dispatched.
func standaloneDriver(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errors.New(standaloneDriverUsage)
	}
	want, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("the wanted status: %w; %s", err, standaloneDriverUsage)
	}
	script := args[1:]
	ctx, cancel := context.WithTimeout(ctx, WaitBudget(standaloneExitPercent, standaloneExitFallback))
	defer cancel()
	argv := append([]string{"ze", "exabgp", argPlugin, "--family", familyIPv4Unicast}, script...)
	run, err := runStandalone(ctx, argv, standaloneEnvironment(os.Environ()))
	if err != nil {
		return err
	}
	if err := judgeStandalone(run, want); err != nil {
		return fmt.Errorf("%w; it wrote %q and on stderr %q", err, run.lines, run.stderr)
	}
	var tb textbuf.Buffer
	return tb.Str("OK: standalone ").Str(script[len(script)-1]).
		Str(" dispatched announce, wrote zero withdrawals, and exited ").Int(int64(want)).Byte('\n').StdOut()
}

// standaloneEnvironment drops every variable that makes `ze exabgp plugin` look
// for a hub or answer a declaration query, under each spelling ze reads.
func standaloneEnvironment(environ []string) []string {
	hub := environmentKeyReading("ze.plugin.hub")
	mode := environmentKeyReading("ze.plugin.mode")
	kept := make([]string, 0, len(environ))
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		reading := environmentKeyReading(name)
		if reading == mode {
			continue
		}
		if strings.HasPrefix(reading, hub) {
			continue
		}
		kept = append(kept, entry)
	}
	return kept
}

// runStandalone starts argv and answers its requests until it closes its
// output. Its standard input stays open until it has ended, so a wrapper that
// waits for the end of that input never ends and is refused when ctx does.
func runStandalone(ctx context.Context, argv, environ []string) (standaloneRun, error) {
	command := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // the .ci chooses the script
	command.Env = environ
	command.WaitDelay = standalonePipeDelay
	var stderr bytes.Buffer
	command.Stderr = &stderr
	stdin, err := command.StdinPipe()
	if err != nil {
		return standaloneRun{}, fmt.Errorf("open the wrapper's input: %w", err)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		return standaloneRun{}, fmt.Errorf("open the wrapper's output: %w", err)
	}
	if err := command.Start(); err != nil {
		return standaloneRun{}, fmt.Errorf("start the wrapper: %w", err)
	}
	lines, readErr := answerStandalone(stdout, stdin)
	// Wait closes stdin, and only once the process has ended.
	waitErr := command.Wait()
	if ctx.Err() != nil {
		return standaloneRun{}, fmt.Errorf("the wrapper was still running with its input open: %w; it wrote %q", ctx.Err(), lines)
	}
	if readErr != nil {
		return standaloneRun{}, fmt.Errorf("read the wrapper's output: %w", readErr)
	}
	if waitErr != nil {
		if _, exited := errors.AsType[*exec.ExitError](waitErr); !exited {
			return standaloneRun{}, fmt.Errorf("wait for the wrapper: %w", waitErr)
		}
	}
	return standaloneRun{lines: lines, stderr: stderr.String(), status: command.ProcessState.ExitCode()}, nil
}

// answerStandalone plays the daemon: it ends each startup stage and accepts each
// request. It answers every line it read, at the end of the output.
func answerStandalone(output io.Reader, input io.Writer) ([]string, error) {
	var lines []string
	scanner := bufio.NewScanner(output)
	scanner.Buffer(make([]byte, 0, bufio.MaxScanTokenSize), exabgpLineMax)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		lines = append(lines, line)
		reply := standaloneReply(line)
		if reply == "" {
			continue
		}
		// A wrapper that already ended reads no reply. Its status and what it
		// wrote are the verdict, so a refused write is none.
		_, _ = io.WriteString(input, reply) //nolint:errcheck // see above
	}
	return lines, scanner.Err()
}

// standaloneReply answers what the daemon writes back to one line, and an empty
// text for a line that asks nothing.
func standaloneReply(line string) string {
	switch line {
	case "declare done":
		return "config done\n"
	case "capability done":
		return "registry done\n"
	}
	request := standaloneRequest.FindStringSubmatch(line)
	if request == nil {
		return ""
	}
	switch request[2] {
	case "ze-plugin-engine:dispatch-command", "ze-bgp:peer-flush":
		return "#" + request[1] + " ok\n"
	default: // the wrapper may send any verb, and no other needs an answer here
		return ""
	}
}

func judgeStandalone(run standaloneRun, want int) error {
	if run.status != want {
		return fmt.Errorf("the wrapper exited %d, want %d", run.status, want)
	}
	written := textbuf.Join(run.lines, "\n")
	if !strings.Contains(written, standaloneAnnounce) {
		return fmt.Errorf("the wrapper dispatched no %q", standaloneAnnounce)
	}
	for _, withdrawal := range standaloneWithdrawals {
		if strings.Contains(written, withdrawal) {
			return fmt.Errorf("the wrapper wrote the withdrawal %q", withdrawal)
		}
	}
	return nil
}
