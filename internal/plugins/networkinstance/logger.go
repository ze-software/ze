// Design: docs/architecture/cli/command-namespacing.md -- network-instance plugin logger

package networkinstance

import (
	"log/slog"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/slogutil"
)

var loggerPtr atomic.Pointer[slog.Logger]

// logger returns the plugin's logger, which discards until setLogger runs.
func logger() *slog.Logger {
	if l := loggerPtr.Load(); l != nil {
		return l
	}
	return slogutil.DiscardLogger()
}

func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}
