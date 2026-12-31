// Design: docs/architecture/cli/README.md -- ze cli local-render session entrypoint
// Related: ../localclient/local_session.go -- shared local interactive session runner.

package client

import "github.com/ze-software/ze/internal/component/cli/localclient"

// LocalSessionOptions configures one locally rendered interactive CLI session
// backed by the daemon's ze-cli SSH subsystem.
type LocalSessionOptions = localclient.LocalSessionOptions

// RunLocalInteractiveSession opens the ze-cli SSH subsystem and runs a local
// cli.Model session on /dev/tty.
var RunLocalInteractiveSession = localclient.RunLocalInteractiveSession
