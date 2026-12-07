// Design: docs/guide/ddos-mitigation.md -- the running and stopped owners of a recorded FlowSpec rule
// Related: ../plugins/flowspecdisconnect/register.go -- takes down the original responder transport

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// The same authenticated SSH client observes the live responder, releases the
// test-only fault and reads the stopped diagnosis and record. It never redials.
func ddosFlowspecDisconnect(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: plugin/ddos-flowspec-disconnect <test SSH port>")
	}
	client, err := lsDialSSHPassword(args[0], "admin", lsTestPassword)
	if err != nil {
		return fmt.Errorf("open the fixture daemon SSH client: %w", err)
	}
	defer client.Close() //nolint:errcheck // teardown of the fixture connection
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	interrupt := context.AfterFunc(ctx, func() { _ = client.Close() })
	defer interrupt()
	const (
		doctor = "show doctor | json"
		victim = "203.0.113.9/32"
	)
	before, err := lsRunSSHCommand(client, doctor)
	if err != nil {
		return fmt.Errorf("read the running responder's finding: %w", err)
	}
	if !strings.Contains(before, victim+", and no running responder holds that rule as its live announcement") {
		return fmt.Errorf("expected the running responder to report %s: %s", victim, before)
	}
	// Mkdir publishes the trigger atomically and refuses an existing trigger.
	if err := os.Mkdir("flowspec-disconnect.request", 0o700); err != nil {
		return fmt.Errorf("release this case's captured responder transport: %w", err)
	}
	var stopped string
	if !Poll(ctx, 100, 150*time.Millisecond, func() bool {
		stopped, err = lsRunSSHCommand(client, doctor)
		if err != nil {
			// A failed command on the original connection is terminal.
			return true
		}
		return strings.Contains(stopped, victim+", and no running plugin holds that rule: configured plugin ddos-flowspec is not running: it exited and its failure policy does not start it again")
	}) {
		return fmt.Errorf("the original SSH client did not see the stopped FlowSpec responder; last report: %s", stopped)
	}
	if err != nil {
		return fmt.Errorf("read the stopped finding on the original SSH client: %w", err)
	}
	record, err := lsRunSSHCommand(client, "show data cat | limit key "+ddosFlowspecExitRecord)
	if err != nil {
		return fmt.Errorf("read the stored victim on the original SSH client: %w", err)
	}
	if strings.TrimRight(record, "\r\n") != `{"victim":"203.0.113.9/32"}` {
		return fmt.Errorf("unexpected FlowSpec record on original SSH client: %q", record)
	}
	return ddosFlowspecReport("the original SSH client observed the running and stopped ddos-flowspec responder and its stored victim")
}
