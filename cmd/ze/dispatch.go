// Design: docs/architecture/system-architecture.md -- unified binary dispatch infrastructure
//
// Shared dispatch infrastructure for all ze binaries. Build tags control which
// commands register. A binary whose exact basename names a root projects its
// complete argv through that root, which is how the le personality works.

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/cmd/ze/internal/helpfmt"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/earlyrole"
	"github.com/ze-software/ze/internal/core/seedinit"
	"github.com/ze-software/ze/internal/core/textbuf"
	zeversion "github.com/ze-software/ze/internal/core/version"
)

const (
	booleanTextTrue         = "true"
	commandModeOffline      = "offline"
	flagExtendedVersion     = "--extended-version"
	flagJSON                = "--json"
	helpMCPPortOption       = "--mcp <port>"
	helpOptionsSectionTitle = "Options"
	typeNameString          = "string"
)

// binarySetup is called before dispatch to perform personality-specific
// initialization (plugin server version stamp, diagnostics, command registration)
// and to parse personality-specific global flags from the arg list, returning
// the remaining args. When args is nil, the setup handled the request (e.g.
// --version) and the returned int is the exit code. Set by ze_core_dispatch.go
// for the ze personality.
var binarySetup func(args []string) ([]string, int)

// binaryDispatch, when non-nil, replaces the default dispatch loop entirely.
// Used by the ze personality which has YANG verbs, config file detection, and
// global flag state that the default registry-only dispatch cannot handle.
var binaryDispatch func(args []string) int

// binaryUsage, when non-nil, replaces the default usage printer with a
// personality-specific one (e.g., ze's full help page with YANG verbs and
// options sections). Its error is a page that could not be built, such as a
// refused YANG command schema.
var binaryUsage func() error

func flushCrashlog() {
	crashlog.Flush()
}

func isHelpArg(s string) bool {
	return s == "help" || s == "-h" || s == "--help" //nolint:goconst // consistent pattern across cmd files
}

// printUsage prints the usage page and answers code, the exit code the caller
// chose. A page that cannot be built answers 1 with its error on stderr.
func printUsage(code int) int {
	if binaryUsage == nil {
		defaultUsage()
		return code
	}
	if err := binaryUsage(); err != nil {
		var tb textbuf.Buffer
		tb.Str("error: ").Err(err).Byte('\n').StdErr() //nolint:errcheck // one-shot error to stderr
		return 1
	}
	return code
}

func defaultUsage() {
	roots := registry.ListRoot()
	name := binaryName()

	if len(roots) == 0 {
		fmt.Fprintf(os.Stderr, "Usage: %s <command> [options]\n", name) //nolint:errcheck // help output
		return
	}

	entries := make([]helpfmt.HelpEntry, len(roots))
	for i, rc := range roots {
		entries[i] = helpfmt.HelpEntry{Name: rc.Name, Desc: rc.Meta.ShortHelp}
	}

	var tb textbuf.Buffer
	tb.Str(name).Str(" <command> [options]")

	p := helpfmt.Page{
		Command: name,
		Usage:   []string{tb.String()},
		Sections: []helpfmt.HelpSection{
			{Title: "Commands", Entries: entries},
		},
	}
	p.WriteErr()
}

// defaultDispatch handles registry-only personalities. An exact basename root
// receives the full argv before generic help handling, so a cmd/ze artifact
// named le behaves as `le <tool>` while an artifact named ze stays unchanged.
func defaultDispatch(args []string) int {
	rctx := &registry.RuntimeContext{}
	if handler := registry.LookupRoot(binaryName()); handler != nil {
		return handler(rctx, args)
	}

	if len(args) == 0 {
		return printUsage(1)
	}

	arg := args[0]
	if isHelpArg(arg) {
		return printUsage(0)
	}

	if handler := registry.LookupRoot(arg); handler != nil {
		return handler(rctx, args[1:])
	}

	fmt.Fprintf(os.Stderr, "unknown command: %s\n", arg)
	return printUsage(1)
}

func binaryName() string {
	base := filepath.Base(os.Args[0])
	base = strings.TrimSuffix(base, ".exe")
	base = strings.TrimSuffix(base, ".test")
	return base
}

// dispatchMain is the unified entry point called by main(). Returns exit code.
func dispatchMain(args []string) int {
	// A role its owner registered under an environment key replaces the whole
	// command line. It runs first: before the seed role, crash logging and
	// every flag, because the process is then another program's child and
	// none of ze's own startup applies to it.
	if handled, code := earlyrole.Dispatch(); handled {
		return code
	}
	if handled, code := seedinit.Dispatch(args); handled {
		return code
	}
	zeversion.Stamp(version, buildDate)
	zeversion.SetCommit(commit)

	// A binary that is not the build the caller named answers nothing. See
	// le_build_name.go for what the root launcher's --name option promises.
	if code := refuseWrongBuildName(); code != 0 {
		return code
	}

	// Handle universal flags before personality setup.
	if len(args) > 0 {
		switch args[0] {
		case "--version", "-V":
			rw := helpfmt.NewRenderWriter(os.Stdout)
			rw.Line(zeversion.Short())
			return rw.ExitCode()
		case flagExtendedVersion:
			rw := helpfmt.NewRenderWriter(os.Stdout)
			rw.Line(zeversion.Extended())
			return rw.ExitCode()
		}
	}

	origArgs := args
	// Run personality-specific setup (ze: global flag parsing into env CLI
	// layer, plugin init) before crashlog.Init so CLI overrides such as
	// --log-destination and --log-source-address apply to crash capture.
	if binarySetup != nil {
		var code int
		args, code = binarySetup(args)
		if args == nil {
			return code
		}
	}

	if !crashlog.ShouldSkipInit(binaryName(), origArgs) {
		crashlog.Init()
	}

	// Personality-specific dispatch or default registry dispatch.
	if binaryDispatch != nil {
		return binaryDispatch(args)
	}
	return defaultDispatch(args)
}
