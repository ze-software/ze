// Design: docs/architecture/api/process-protocol.md -- "Timeout", the bound on a startup stage with no progress
// Overview: register_startup_withhold.go -- the fixture name this file serves
// Related: raw_no_inspect_fixture.go -- the wire names this file shares
//
// The plugin is the ordinary one: the SDK dials, authenticates and runs the five
// startup stages. Only its connection differs. In a fault mode the connection
// drops one chosen message, and everything the plugin writes after it, while the
// SDK believes both were sent. The daemon then sees what a wedged plugin shows
// it: a live process and an open connection with nothing on it.

package fixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	startupSilenceUsage    = "usage: plugin/startup-withhold nothing|configure-answer|declare-capabilities"
	startupWithholdName    = "startup-withhold"
	startupWithholdCommand = "show startup-withhold status"
	// startupWithholdStarted is what the command answers. Only a plugin that
	// completed its startup serves it.
	startupWithholdStarted = "startup-withhold-started"
	// startupWithholdMarker is the file written when the message is withheld,
	// so a test knows the fault it asked for is the one that happened.
	startupWithholdMarker = "startup-withhold.withheld"
)

// startupWithholdVerbs holds the wire verb of each message the plugin can
// withhold, under the name a test gives it. The configure answer is the first
// `ok` the plugin writes, because configure is the first callback it gets. The
// empty verb withholds nothing.
var startupWithholdVerbs = map[string]string{
	"nothing":              "",
	"configure-answer":     rawVerbOK,
	"declare-capabilities": rawMethodCapabilities,
}

// startupWithholdVerb answers the wire verb of the message to withhold.
func startupWithholdVerb(args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New(startupSilenceUsage)
	}
	verb, known := startupWithholdVerbs[args[0]]
	if !known {
		return "", fmt.Errorf("unknown message %q; %s", args[0], startupSilenceUsage)
	}
	return verb, nil
}

// withholdingConn is a plugin's connection that goes silent at the first
// message whose verb is the one it holds. rpc.Conn writes each startup message
// with one Write, under its own lock, so a Write is a whole line and two never
// overlap.
type withholdingConn struct {
	net.Conn
	verb   string
	marker string
	silent atomic.Bool
}

// Write sends p, or reports it sent once the connection is silent.
func (c *withholdingConn) Write(p []byte) (int, error) {
	if c.silent.Load() {
		return len(p), nil
	}
	if c.verb == "" {
		return c.Conn.Write(p)
	}
	_, verb, _, err := rpc.ParseLine(bytes.TrimSuffix(p, []byte("\n")))
	if err != nil {
		return 0, fmt.Errorf("read the line to send: %w", err)
	}
	if verb != c.verb {
		return c.Conn.Write(p)
	}
	if err := busWriteAtomicFile(c.marker, verb+"\n"); err != nil {
		return 0, err
	}
	c.silent.Store(true)
	return len(p), nil
}

// startupWithholdDriver implements `le test fixture plugin/startup-withhold
// <message>`, an external plugin that withholds one startup message, or none.
func startupWithholdDriver(ctx context.Context, args []string) error {
	verb, err := startupWithholdVerb(args)
	if err != nil {
		return err
	}
	registration := &sdk.Registration{
		Commands: []sdk.CommandDecl{{Name: startupWithholdCommand}},
	}
	registration.Schemas = fixtureCommandSchemas(startupWithholdName, registration.Commands)
	if declared, err := answerQuery(registration); declared {
		return err
	}
	name := env.Get("ze.plugin.name")
	if name == "" {
		name = startupWithholdName
	}
	conn, err := sdk.DialTLSEnvRaw(name)
	if err != nil {
		return fmt.Errorf("connect %s: %w", name, err)
	}
	held := &withholdingConn{Conn: conn, verb: verb, marker: startupWithholdMarker}
	plugin := sdk.NewWithConn(name, held)
	defer plugin.Close() //nolint:errcheck // the run result carries the useful transport error

	plugin.OnExecuteCommand(func(_ string, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		if command != startupWithholdCommand {
			return statusError, nil, fmt.Errorf("startup-withhold serves %q, not %q", startupWithholdCommand, command)
		}
		return statusDone, map[string]any{fieldStatus: startupWithholdStarted}, nil
	})
	runErr := plugin.Run(ctx, registration)
	return startupWithholdOutcome(verb, held.silent.Load(), runErr)
}

// startupWithholdOutcome judges the end of the plugin. A plugin that went
// silent ends when the daemon gives up on it, which is what the test wants, so
// the SDK's report of that end is no failure of the fixture. One that was told
// to withhold a message and never reached it is.
func startupWithholdOutcome(verb string, silent bool, runErr error) error {
	if verb == "" {
		return runErr
	}
	if silent {
		return nil
	}
	if runErr == nil {
		return fmt.Errorf("the plugin ended before it had %s to withhold", verb)
	}
	return fmt.Errorf("the plugin ended before it had %s to withhold: %w", verb, runErr)
}
