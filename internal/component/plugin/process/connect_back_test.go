// Design: docs/architecture/api/process-protocol.md — External Plugins (TLS connect-back), the connect-back bound
// Overview: connect_back.go — connectBackTimeout, connectBackFailure
//
// Goal: prove the connect-back wait of a forked plugin is bounded by
// ze.plugin.connect-back.timeout, and that a wait the bound ends tells the
// operator which plugin, which bound, and the key that raises it. Method: start
// a real external plugin that never connects back under a short bound read
// from the environment, and read the error the start answers.

package process

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
)

// setConnectBackTimeout sets ze.plugin.connect-back.timeout for one test and
// rebuilds the env cache, then restores both. The cache reset is registered
// before t.Setenv so it runs after the environment is restored.
func setConnectBackTimeout(t *testing.T, value string) {
	t.Helper()
	t.Cleanup(env.ResetCache)
	t.Setenv(connectBackTimeoutShell, value)
	env.ResetCache()
}

// TestConnectBackTimeoutReadsTheEnvKey holds where the bound comes from: the
// env key when it holds a positive duration, the default otherwise.
//
// VALIDATES: connectBackTimeout answers ze.plugin.connect-back.timeout, and the
// 30s default for an unset, zero, negative or unparsable value.
// PREVENTS: a bound written as a literal again, which no operator can raise on
// a loaded host.
func TestConnectBackTimeoutReadsTheEnvKey(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{name: "a positive duration is the bound", value: "90s", want: 90 * time.Second},
		{name: "unset answers the default", value: "", want: connectBackTimeoutDefault},
		{name: "zero answers the default", value: "0s", want: connectBackTimeoutDefault},
		{name: "negative answers the default", value: "-5s", want: connectBackTimeoutDefault},
		{name: "unparsable answers the default", value: "soon", want: connectBackTimeoutDefault},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setConnectBackTimeout(t, tc.value)
			if got := connectBackTimeout(); got != tc.want {
				t.Fatalf("connectBackTimeout() with %s=%q answered %s, want %s", connectBackTimeoutShell, tc.value, got, tc.want)
			}
		})
	}
}

// TestConnectBackTimeoutErrorNamesPluginBoundAndKey starts a real external
// plugin that never connects back, under a bound of 300ms set through the env
// key, and reads the error the start answers.
//
// VALIDATES: the live start waits ze.plugin.connect-back.timeout and no longer,
// and its error names the plugin, the bound and the key, gives the export that
// raises the bound as its fix, and still wraps context.DeadlineExceeded.
// PREVENTS: "plugin X: TLS connect-back: context deadline exceeded", which
// names neither the bound nor the fix.
func TestConnectBackTimeoutErrorNamesPluginBoundAndKey(t *testing.T) {
	setConnectBackTimeout(t, "300ms")

	var config net.ListenConfig
	listener, err := config.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for the plugin acceptor: %v", err)
	}
	acceptor := ipc.NewPluginAcceptor(listener, "a-plugin-secret-of-at-least-32-chars", nil)
	t.Cleanup(acceptor.Stop)

	const name = "slow-connect-plugin"
	proc := NewProcess(plugin.PluginConfig{Name: name, Run: "exec sleep 30", Encoder: "json"})
	proc.SetAcceptor(acceptor)

	started := make(chan error, 1)
	begun := time.Now()
	go func() { started <- proc.StartWithContext(context.Background()) }()

	var startErr error
	select {
	case startErr = <-started:
	case <-time.After(pluginStartBudget):
		t.Fatalf("the start did not return within %s under a 300ms connect-back bound: the bound is not read from %s", pluginStartBudget, connectBackTimeoutKey)
	}
	waited := time.Since(begun)

	proc.Stop()
	stopCtx, stopCancel := context.WithTimeout(context.Background(), pluginStartBudget)
	defer stopCancel()
	if err := proc.Wait(stopCtx); err != nil {
		t.Errorf("the process goroutines did not finish after the stop: %v", err)
	}

	if startErr == nil {
		t.Fatal("the start of a plugin that never connects back succeeded")
	}
	if waited >= connectBackTimeoutDefault {
		t.Fatalf("the start waited %s, the default bound, not the 300ms %s holds", waited, connectBackTimeoutKey)
	}
	if !errors.Is(startErr, context.DeadlineExceeded) {
		t.Fatalf("the timeout error %q does not wrap context.DeadlineExceeded", startErr)
	}
	operatorErr, isOperator := errors.AsType[*opererr.Error](startErr)
	if !isOperator {
		t.Fatalf("the timeout error %q is not an operator error", startErr)
	}
	for _, want := range []string{name, "within 300ms", "elapsed "} {
		if !strings.Contains(operatorErr.Problem(), want) {
			t.Errorf("the problem %q does not name %q", operatorErr.Problem(), want)
		}
	}
	if !strings.Contains(operatorErr.Why(), connectBackTimeoutKey) {
		t.Errorf("the why %q does not name the key %s", operatorErr.Why(), connectBackTimeoutKey)
	}
	if want := "export " + connectBackTimeoutShell + "=600ms"; operatorErr.Fix() != want {
		t.Errorf("the fix is %q, want %q", operatorErr.Fix(), want)
	}
}

// TestConnectBackFailureKeepsOtherEnds holds the waits the bound did not end:
// they keep the one-line wrap, because raising the bound changes nothing.
//
// VALIDATES: a deadline of the daemon's own context, and a stop, are not
// reported as the connect-back bound passing.
// PREVENTS: a fix that names ze.plugin.connect-back.timeout for a wait the
// bound never ended.
func TestConnectBackFailureKeepsOtherEnds(t *testing.T) {
	parent, parentCancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer parentCancel()
	waitCtx, waitCancel := context.WithTimeoutCause(parent, time.Hour, errConnectBackBound)
	defer waitCancel()
	<-waitCtx.Done()

	err := connectBackFailure(waitCtx, "p", waitCtx.Err(), time.Hour, time.Millisecond)
	if _, isOperator := errors.AsType[*opererr.Error](err); isOperator {
		t.Fatalf("a deadline of the daemon's own context was reported as the bound passing: %q", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the parent deadline error %q does not wrap context.DeadlineExceeded", err)
	}

	stopped, stop := context.WithCancel(context.Background())
	stop()
	err = connectBackFailure(stopped, "p", context.Canceled, time.Hour, 0)
	if cause := errors.Unwrap(err); cause != context.Canceled { //nolint:errorlint // The stop is wrapped exactly once; assert that exact cause.
		t.Fatalf("the stopped wait answered %q, want context.Canceled wrapped once", err)
	}
}
