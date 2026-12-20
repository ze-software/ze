// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: register_exabgp_pinned_run.go -- the registration of this runner

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/core/crashlog"
)

const (
	pinnedRunUsage = "usage: exabgp/pinned-run <port> else <argv...>"
	// pinnedRunProgram is the installed ExaBGP, and the word of argv that its
	// own arguments follow.
	pinnedRunProgram = "exabgp"
)

// pinnedRunCall is one parsed command line. fallback installs and starts the
// pinned ExaBGP; installed is its tail, the same start with ExaBGP on PATH, so
// the .ci states the arguments of ExaBGP once.
type pinnedRunCall struct {
	port      string
	fallback  []string
	installed []string
}

func parsePinnedRun(args []string) (pinnedRunCall, error) {
	if len(args) < 3 {
		return pinnedRunCall{}, errors.New(pinnedRunUsage)
	}
	if args[1] != exabgpWordElse {
		return pinnedRunCall{}, fmt.Errorf("want else after the port, got %q; %s", args[1], pinnedRunUsage)
	}
	if _, err := strconv.ParseUint(args[0], 10, 16); err != nil {
		return pinnedRunCall{}, fmt.Errorf("the port: %w; %s", err, pinnedRunUsage)
	}
	call := pinnedRunCall{port: args[0], fallback: args[2:]}
	start := slices.Index(call.fallback, pinnedRunProgram)
	if start < 0 {
		return pinnedRunCall{}, fmt.Errorf("the fallback runs no %s; %s", pinnedRunProgram, pinnedRunUsage)
	}
	call.installed = call.fallback[start:]
	return call, nil
}

// pinnedRunEnvironment is base with ExaBGP's settings for this test. A helper
// that exits ends ExaBGP, and PYTHONPATH is dropped so that no other ExaBGP of
// the machine is imported in place of the pinned one.
func pinnedRunEnvironment(base []string, port string) []string {
	return childEnvironment(withoutEnv(base, "PYTHONPATH"), map[string]string{
		"exabgp_tcp_port":            port,
		"exabgp_api_cli":             valueFalse,
		"exabgp_api_ack":             valueFalse,
		"exabgp_api_terminate":       valueTrue,
		"exabgp_debug_rotate":        valueTrue,
		"exabgp_debug_configuration": valueTrue,
		"exabgp_api_socketname":      "exabgp-lsvpn-" + port,
	})
}

// choose answers the program to start and its argv: the installed ExaBGP, or
// the fallback when PATH holds none.
func (c pinnedRunCall) choose(lookPath func(file string) (string, error)) (string, []string, error) {
	program, installedErr := lookPath(c.installed[0])
	if installedErr == nil {
		return program, c.installed, nil
	}
	program, fallbackErr := lookPath(c.fallback[0])
	if fallbackErr == nil {
		return program, c.fallback, nil
	}
	return "", nil, fmt.Errorf("SETUP ERROR: install the pinned %s or %s, neither is on PATH: %w",
		c.installed[0], c.fallback[0], errors.Join(installedErr, fallbackErr))
}

// pinnedRunDriver implements `le test fixture exabgp/pinned-run`. ExaBGP replaces
// this process, so its status and its streams are the step's own.
func pinnedRunDriver(_ context.Context, args []string) error {
	call, err := parsePinnedRun(args)
	if err != nil {
		return err
	}
	program, argv, err := call.choose(exec.LookPath)
	if err != nil {
		return err
	}
	environment := pinnedRunEnvironment(os.Environ(), call.port)
	return fmt.Errorf("start %q: %w", program, crashlog.Exec(program, argv, environment))
}
