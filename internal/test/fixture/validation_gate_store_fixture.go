// Design: docs/functional-tests.md -- the show rib checks, a receive store that announces its gate and stops
// Related: register_validation_gate_store.go -- the registration of this plugin
// Related: ../../core/bgp/ribevents/validation.go -- ValidationGateState, the announcement this plugin sends

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	validationGateStoreUsage = "usage: plugin/validation-gate-store <go-file> <ready-file> <done-file>"
	// validationGateStoreName is the plugin's name outside a daemon, which
	// assigns the endpoint's own.
	validationGateStoreName = "validation-gate-store"
	// validationGateStoreState is the announcement of an enabled gate
	// (ribevents.ValidationGateState), written as a plugin outside this
	// repository writes it. The command is the one bgp-adj-rib-in serves for
	// eligibility queries. This plugin names it and never serves it.
	validationGateStoreState = `{"enabled":true,"command":"request bgp adj-rib-in eligibility"}`
	validationGateStoreEmit  = 15 * time.Second
)

// validationGateFiles are the files the .ci and this plugin signal each other
// with: the plugin writes ready, the .ci writes proceed, the plugin writes done.
type validationGateFiles struct {
	proceed string
	ready   string
	done    string
}

// emitApplied sends one event and returns once every receiver applied it, as
// sdk.Plugin.EmitEventApplied does.
type emitApplied func(ctx context.Context, namespace, eventType, direction, peerAddress, event string) (int, error)

// validationGateStore implements `le test fixture plugin/validation-gate-store
// <go-file> <ready-file> <done-file>`: an external receive store that enables
// the validation gate and then stops. It writes <ready-file> once every plugin
// is ready, waits for <go-file>, announces bgp-rib:validation-gate and waits
// until bgp-rib applied it, writes <done-file>, closes its connection and exits
// 0. It declares the failure policy ignore, so the daemon carries on without it
// and the gate it enabled has no owner left to ask.
func validationGateStore(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New(validationGateStoreUsage)
	}
	files := validationGateFiles{proceed: args[0], ready: args[1], done: args[2]}
	registration := &sdk.Registration{
		FailurePolicy: sdk.FailureIgnore,
		StartAfter:    []string{ribevents.Namespace},
		Sends:         []sdk.MessageSendDecl{{Message: ribevents.Namespace + ":" + ribevents.EventValidationGate}},
	}
	if declared, err := answerQuery(registration); declared {
		return err
	}
	plugin, err := newObserver(validationGateStoreName)
	if err != nil {
		return fmt.Errorf("connect %s: %w", validationGateStoreName, err)
	}
	defer plugin.Close() //nolint:errcheck // the announcement's result is the verdict

	started := make(chan struct{})
	result := make(chan error, 1)
	plugin.OnAllPluginsReady(func() error {
		close(started)
		go validationGateWorker(ctx, plugin, files, result)
		return nil
	})
	return awaitObserverResult(started, result, plugin.Run(ctx, registration))
}

// validationGateWorker announces the gate, posts the outcome on result and
// closes the plugin, which is how this store stops. validationGateStore starts
// it once and owns it: the worker's close ends Run, and the end of ctx ends the
// worker's wait.
func validationGateWorker(ctx context.Context, plugin *sdk.Plugin, files validationGateFiles, result chan<- error) {
	err := invokeScenario(ctx, plugin, func(ctx context.Context, plugin *sdk.Plugin) error {
		return announceValidationGate(ctx, plugin.EmitEventApplied, files)
	})
	// Before the close: the daemon relays this process's stderr while its
	// connection is open.
	ReportFailure(err)
	result <- err
	_ = plugin.Close() //nolint:errcheck // the outcome is already posted
}

// announceValidationGate announces the enabled gate between the two signals of
// the .ci. The done file exists only after the receivers applied the
// announcement.
func announceValidationGate(ctx context.Context, emit emitApplied, files validationGateFiles) error {
	if err := busWriteAtomicFile(files.ready, "ready\n"); err != nil {
		return err
	}
	// The .ci writes the file after a barrier of its own, so this wait takes a
	// larger share of the test than that barrier may.
	var statErr error
	Poll(ctx, WaitAttempts(80, busPollDelay, 600), busPollDelay, func() bool {
		_, statErr = os.Stat(files.proceed)
		return !errors.Is(statErr, os.ErrNotExist)
	})
	if statErr != nil {
		return fmt.Errorf("the gate was not announced, because the go file never appeared: %w", statErr)
	}
	emitCtx, cancel := context.WithTimeout(ctx, validationGateStoreEmit)
	defer cancel()
	if _, err := emit(emitCtx, ribevents.Namespace, ribevents.EventValidationGate, "", "", validationGateStoreState); err != nil {
		return fmt.Errorf("announce the validation gate: %w", err)
	}
	return busWriteAtomicFile(files.done, "ready\n")
}
