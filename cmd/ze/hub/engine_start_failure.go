// Design: docs/architecture/hub-architecture.md -- hub CLI entry point
// Related: main.go -- the startup runner that marks the failure, and the print site

package hub

// pluginStartupFailure marks the error the plugin server's own startup
// answered (StartWithContext or WaitForStartupComplete), as the startup runner
// hands it to the plugin manager. Engine.Start then wraps it twice
// ("start plugins: plugin startup: "), and those prefixes name the call path,
// not anything an operator acts on: the server's error already says which
// plugin failed, at which stage, why, and the fix. `ze start` finds the mark
// with errors.AsType and prints its error through printPluginStartupFailure
// (main.go), the writer that prints a failed WaitForStartupComplete; any other
// Engine.Start failure keeps the stage it failed in.
type pluginStartupFailure struct{ err error }

func (f pluginStartupFailure) Error() string { return f.err.Error() }

func (f pluginStartupFailure) Unwrap() error { return f.err }
