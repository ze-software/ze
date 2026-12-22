// Design: docs/architecture/cli/plugin-modes.md — ze install: action-first dispatch

package install

import "github.com/ze-software/ze/internal/core/subdispatch"

var dispatcher = subdispatch.New("install", "Set up a placed ze on this host, its systemd service, or remote devices")

// Register adds an install action, and makes `install` a root command the
// first time one is added (registerRoot).
func Register(name string, handler func([]string) int, meta subdispatch.SubMeta) {
	registerRoot()
	dispatcher.Register(name, handler, meta)
}

// RegisterDefault gives the native installer ownership of the bare command,
// and makes `install` a root command like Register does.
func RegisterDefault(handler func([]string) int, meta subdispatch.SubMeta) {
	registerRoot()
	dispatcher.RegisterDefault(handler, meta)
}

func Dispatch(args []string) int { return dispatcher.Dispatch(args) }
func Subcommands() string        { return dispatcher.Subcommands() }
