// Design: docs/architecture/fleet-config.md -- a first start whose hub has no configuration for it
// Related: ze_core_start.go -- fetchInitialConfig, which waits here, and openFirstSession

//go:build ze_core

package main

import (
	"context"
	"crypto/tls"
	"errors"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/managed"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/fleet"
)

// errFirstStartStopped says that a stop signal ended a first start that waited
// for its hub to have a configuration for it.
var errFirstStartStopped = errors.New("stopped while waiting for a configuration from the hub")

// waitForFirstConfig keeps a first start in its session until the hub has a
// configuration for this device, and returns the answer that ended the wait
// (managed.FirstWait). The caller MUST check that answer as it checks any first
// fetch. The operator at the console reads why the device waits, and each time
// it connects again. waitForFirstConfig closes session.
//
// boot MUST NOT ask for first use: the authority of the first connection is
// stored before the wait, and every connection made here is authenticated
// against what the store holds.
//
// SIGINT and SIGTERM end the wait with errFirstStartStopped, and win over a
// configuration that arrived with them, so nothing is written after a stop.
// They are taken only here: before the wait they end the process, and after it
// the daemon takes its own.
func waitForFirstConfig(boot managedBootstrap, session managed.FirstSession, answer fleet.ConfigFetchResponse) (fleet.ConfigFetchResponse, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	watcherDone := make(chan struct{})
	go cancelOnSignal(signals, cancel, watcherDone)

	wait := managed.FirstWait{
		Name:   boot.name,
		Server: boot.server,
		Connect: func(ctx context.Context) (managed.FirstSession, error) {
			next, _, err := openFirstSession(ctx, boot)
			return next, err
		},
		Say:  sayFirstWait,
		Lost: func(cause error, delay time.Duration) { sayFirstWaitLost(boot, cause, delay) },
	}
	resp, err := wait.Run(ctx, session, answer)

	// Stop returns once no further signal can be sent, so the close is safe,
	// and it ends the watcher.
	signal.Stop(signals)
	close(signals)
	<-watcherDone
	if ctx.Err() != nil {
		return fleet.ConfigFetchResponse{}, errFirstStartStopped
	}
	if err != nil {
		return fleet.ConfigFetchResponse{}, err
	}
	var arrived textbuf.Buffer
	arrived.Str("managed: the wait is over, the hub answered with a configuration for this device\n")
	arrived.StdErr() //nolint:errcheck // stderr notice
	return resp, nil
}

// cancelOnSignal calls cancel at the first signal and ends, or ends when
// signals is closed. It closes done when it ends.
func cancelOnSignal(signals <-chan os.Signal, cancel context.CancelFunc, done chan<- struct{}) {
	defer close(done)
	if _, stopped := <-signals; stopped {
		cancel()
	}
}

// sayFirstWait tells the operator why this device waits and what to run on the
// hub.
func sayFirstWait(notice *opererr.Error) {
	var tb textbuf.Buffer
	tb.Str("managed: ").Err(notice).Byte('\n')
	tb.StdErr() //nolint:errcheck // stderr notice
}

// sayFirstWaitLost tells the operator that the wait goes on although a session
// ended or a connection failed, and why. The fix of the failure stays last.
// A certificate the device cannot verify is repaired with ze init, which this
// process keeps out of the store, so that fix starts with the stop.
func sayFirstWaitLost(boot managedBootstrap, cause error, delay time.Duration) {
	refusal := fetchRefusal(boot, cause)
	if _, unverified := errors.AsType[*tls.CertificateVerificationError](cause); unverified {
		refusal = opererr.Wrap(cause, "fetch config from hub "+boot.server+": the hub's certificate could not be verified",
			"the client sends its secret only to a hub it has authenticated, and this start keeps the authority it began with",
			"stop this start with Ctrl+C, or systemctl stop for a service, then run: ze init --managed --force --hub-ca <file>, then: ze start"+
				"   (the file holds what 'ze show pki local-ca pem' prints on the hub)")
	}
	var tb textbuf.Buffer
	tb.Str("managed: still waiting, and connecting to the hub again in ").
		Str(delay.Round(time.Millisecond).String()).
		Str("\nmanaged: ").Err(refusal).Byte('\n')
	tb.StdErr() //nolint:errcheck // stderr notice
}
