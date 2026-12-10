//go:build ze_core

package main

import (
	"bytes"
	"strings"
	"testing"

	cli "github.com/ze-software/ze/internal/component/cli/client"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
)

// ensureLocalCommandsRegistered registers the cmd/ze-owned root and local
// commands (pipe, start, version, help, update serve) exactly once
// into the shared test-binary registry. registerLocalCommands runs from zeSetup
// in production, which `go test` never calls, so these roots are otherwise
// absent from the process-wide registry the cmd/ze tests share (see
// root_dispatch_test.go). The LookupRoot("start") guard keeps the call
// idempotent, so a second invocation (another test, or `go test -count=2`) never
// panics on MustRegisterRootHandler's duplicate check.
func ensureLocalCommandsRegistered() {
	if registry.LookupRoot("start") == nil {
		registerLocalCommands()
	}
}

// TestRootsRegistered proves the root namespace obeys the grammar after the
// rename: `pipe` and `traffic` resolve as roots, and none of the five old
// mis-named / hyphenated-namespace roots survive. The negative half is exactly
// what AC-2 and AC-9 rest on. The isis-decode / ospf-decode roots are gated
// behind ze_isis / ze_ospf, so their positive registration (isis / ospf) is
// asserted in the owning packages' tests (TestISISSubDispatch /
// TestOSPFSubDispatch); listing them here still proves the old names are gone in
// any build that had them.
func TestRootsRegistered(t *testing.T) {
	ensureLocalCommandsRegistered()

	for _, name := range []string{"pipe", "traffic"} {
		if registry.LookupRoot(name) == nil {
			t.Errorf("root %q must be registered", name)
		}
	}
	for _, name := range []string{"format", "traffic-control", "isis-decode", "ospf-decode", "update-serve"} {
		if registry.LookupRoot(name) != nil {
			t.Errorf("old root %q must be gone (no alias)", name)
		}
	}
}

// TestUpdateServeLocalRegistered proves `update serve` moved from the root
// registry to the local-handler registry: command.LookupLocal resolves the
// two-word path and returns the trailing flags unchanged, so
// `ze update serve --listen <addr>` reaches runUpdateServe with --listen intact
// (R-3). `update` is a YANG verb, so a root handler named `update` would be
// unreachable behind the isYANGVerb branch; the local registry is consulted
// first by RunCommand, which is why this is a local handler, not a root.
func TestUpdateServeLocalRegistered(t *testing.T) {
	ensureLocalCommandsRegistered()

	handler, rest, err := command.LookupLocal([]string{"update", "serve", "--listen", ":9999"}, cli.IsDeclaredCommand)
	if err != nil {
		t.Fatal(err)
	}
	if handler == nil {
		t.Fatal("`update serve` must resolve as a local handler")
	}
	want := []string{"--listen", ":9999"}
	if len(rest) != len(want) || rest[0] != want[0] || rest[1] != want[1] {
		t.Errorf("local handler remaining args = %v, want %v", rest, want)
	}
}

// TestVersionRootRefusesUnknownWord verifies that `ze version` and
// `ze version --extended` keep printing the running version while any unknown
// word such as `ze version list` is refused with exit 1 naming
// `ze show version list`.
//
// VALIDATES: spec-release-build AC-50.
// PREVENTS: `ze version list` silently ignoring "list" and printing the single
// running version with exit 0.
func TestVersionRootRefusesUnknownWord(t *testing.T) {
	ensureLocalCommandsRegistered()

	var calls []bool
	rctx := &registry.RuntimeContext{
		PrintVersion: func(extended bool) {
			calls = append(calls, extended)
		},
	}

	var stdout, stderr bytes.Buffer
	if code := dispatchVersionRoot(rctx, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("ze version exit = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	if code := dispatchVersionRoot(rctx, []string{"--extended"}, &stdout, &stderr); code != 0 {
		t.Fatalf("ze version --extended exit = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	if len(calls) != 2 || calls[0] || !calls[1] {
		t.Fatalf("PrintVersion calls = %v, want [false true]", calls)
	}

	for _, bad := range [][]string{{"list"}, {"uninstall", "26.48.61"}, {"--unknown"}} {
		stdout.Reset()
		stderr.Reset()
		before := len(calls)
		code := dispatchVersionRoot(rctx, bad, &stdout, &stderr)
		if code != 1 {
			t.Errorf("ze version %v exit = %d, want 1", bad, code)
		}
		if len(calls) != before {
			t.Errorf("ze version %v called PrintVersion unexpectedly", bad)
		}
		if !strings.Contains(stderr.String(), "ze show version list") {
			t.Errorf("ze version %v stderr %q does not name 'ze show version list'", bad, stderr.String())
		}
	}
}
