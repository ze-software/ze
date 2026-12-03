// Design: docs/architecture/api/process-protocol.md — External Plugins (TLS connect-back), the connect-back bound
// Overview: process.go — startChildCmd, which waits for the connect-back under this bound

package process

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// connectBackTimeoutKey bounds how long the daemon waits, from the fork, for a
// forked plugin to dial back and authenticate. It is env-only: an internal
// safety cap an operator raises only for a host too loaded to start a plugin
// in time.
const connectBackTimeoutKey = "ze.plugin.connect-back.timeout"

// connectBackTimeoutShell is the spelling of connectBackTimeoutKey an operator
// exports from a shell, which drops a dotted or hyphenated name.
const connectBackTimeoutShell = "ZE_PLUGIN_CONNECT_BACK_TIMEOUT"

// connectBackTimeoutDefault is the bound when connectBackTimeoutKey is unset,
// unparsable, zero or negative.
const connectBackTimeoutDefault = 30 * time.Second

var _ = env.MustRegister(env.EnvEntry{
	Key:         connectBackTimeoutKey,
	Type:        env.TypeDuration,
	Default:     connectBackTimeoutDefault.String(),
	Private:     true,
	Description: "Forked plugin start: how long the daemon waits for the plugin to connect back over TLS and authenticate",
})

// errConnectBackBound is the cause of the wait context's expiry when the
// connect-back bound passed, which tells it apart from a deadline the
// daemon's own context carried.
var errConnectBackBound = errors.New("the connect-back bound passed")

// errChildReapedBeforeConnectBack is the cause of the connect-back wait
// context's cancellation when the forked child was reaped before it connected
// back, telling an early child exit apart from a daemon stop or timeout.
var errChildReapedBeforeConnectBack = errors.New("child exited before TLS connect-back")

// childExitedBeforeConnectBack answers the error of a connect-back wait ended
// because the forked child exited before connecting back. It names the plugin
// and the recorded exit status and wraps errChildReapedBeforeConnectBack.
func childExitedBeforeConnectBack(name string, exit ProcessExit) error {
	return fmt.Errorf("plugin %s: %w (%s)", name, errChildReapedBeforeConnectBack, exit.String())
}

// connectBackTimeout answers the connect-back bound from
// ze.plugin.connect-back.timeout. A zero or negative value answers the
// default, as an unparsable one does (env.GetDuration records that one): a
// bound of nothing would fail every forked start before the plugin can run.
func connectBackTimeout() time.Duration {
	bound := env.GetDuration(connectBackTimeoutKey, connectBackTimeoutDefault)
	if bound <= 0 {
		return connectBackTimeoutDefault
	}
	return bound
}

// connectBackFailure answers the error of a connect-back wait that ended with
// waitErr. A wait the bound ended names the plugin, the bound, the elapsed time
// and the key that raises it, and keeps waitErr as its cause so errors.Is sees
// context.DeadlineExceeded. Every other end (a stop, the acceptor stopping, a
// deadline of the daemon's own context) keeps its one-line wrap.
func connectBackFailure(waitCtx context.Context, name string, waitErr error, bound, elapsed time.Duration) error {
	if !errors.Is(waitErr, context.DeadlineExceeded) {
		return fmt.Errorf("plugin %s: TLS connect-back: %w", name, waitErr)
	}
	if !errors.Is(context.Cause(waitCtx), errConnectBackBound) {
		// The daemon's own context expired first, so the bound did not end
		// the wait and raising it would change nothing.
		return fmt.Errorf("plugin %s: TLS connect-back: %w", name, waitErr)
	}
	var problem textbuf.Buffer
	problem.Str("plugin ").Str(name).
		Str(" did not connect back within ").Str(bound.String()).
		Str(" of its start (elapsed ").Float(elapsed.Seconds(), 1).Str("s)")
	return opererr.Wrap(waitErr,
		problem.String(),
		"the daemon waits "+connectBackTimeoutKey+" for a forked plugin to connect back, and a plugin still starting on a loaded host is given longer with it",
		"export "+connectBackTimeoutShell+"="+(2*bound).String(),
	)
}
