// Design: docs/architecture/api/commands.md -- plugin PipeDecl.Keys parity gate.
// Related: plugindeclarations.go -- Check compares every field of Pipes entries.

package plugindeclarations

import (
	"strings"
	"testing"
)

// TestCheckDetectsPipeKeysParityMismatch proves Check enforces exact parity of
// PipeDecl.Keys between registry.Registration.Pipes and sdk.Registration.Pipes.
//
// VALIDATES: spec-show-bgp-structured-tree AC-11.
// PREVENTS: a plugin declaring | limit keys to Stage 1 without matching
// registry.Registration.Pipes, leaving offline catalog and completion out of sync.
func TestCheckDetectsPipeKeysParityMismatch(t *testing.T) {
	t.Run("divergent keys", func(t *testing.T) {
		tree := writeFixture(t, "keyed", `
func init() {
	_ = registry.Register(registry.Registration{
		Name:      "keyed",
		RunEngine: runKeyed,
		Commands:  commandDecls(),
		Pipes: []sdk.PipeDecl{
			{Command: "show keyed status", Name: "limit", Argument: "text", Keys: []string{"peer"}},
		},
	})
}

func commandDecls() []sdk.CommandDecl { return []sdk.CommandDecl{{Name: "show keyed status"}} }

func runKeyed(conn net.Conn) int {
	var p sdk.Plugin
	_ = p.Run(nil, sdk.Registration{
		Commands: commandDecls(),
		Pipes: []sdk.PipeDecl{
			{Command: "show keyed status", Name: "limit", Argument: "text", Keys: []string{"peer", "prefix"}},
		},
	})
	return 0
}
`)

		findings, err := Check(tree, 0)
		if err != nil {
			t.Fatalf("check: %v", err)
		}
		if len(findings) != 1 {
			t.Fatalf("divergent PipeDecl.Keys answered %d finding(s): %+v", len(findings), findings)
		}
		if findings[0].Command != "show keyed status | limit" {
			t.Errorf("finding command = %q, want %q", findings[0].Command, "show keyed status | limit")
		}
		if !strings.Contains(findings[0].Reason, "different fields") {
			t.Errorf("finding reason = %q, want mention of different fields", findings[0].Reason)
		}
	})

	t.Run("keys missing from registration", func(t *testing.T) {
		tree := writeFixture(t, "keyless", `
func init() {
	_ = registry.Register(registry.Registration{
		Name:      "keyless",
		RunEngine: runKeyless,
		Commands:  commandDecls(),
		Pipes: []sdk.PipeDecl{
			{Command: "show keyless status", Name: "limit", Argument: "text"},
		},
	})
}

func commandDecls() []sdk.CommandDecl { return []sdk.CommandDecl{{Name: "show keyless status"}} }

func runKeyless(conn net.Conn) int {
	var p sdk.Plugin
	_ = p.Run(nil, sdk.Registration{
		Commands: commandDecls(),
		Pipes: []sdk.PipeDecl{
			{Command: "show keyless status", Name: "limit", Argument: "text", Keys: []string{"peer"}},
		},
	})
	return 0
}
`)

		findings, err := Check(tree, 0)
		if err != nil {
			t.Fatalf("check: %v", err)
		}
		if len(findings) != 1 {
			t.Fatalf("missing registration Keys answered %d finding(s): %+v", len(findings), findings)
		}
		if findings[0].Command != "show keyless status | limit" {
			t.Errorf("finding command = %q, want %q", findings[0].Command, "show keyless status | limit")
		}
		if !strings.Contains(findings[0].Reason, "different fields") {
			t.Errorf("finding reason = %q, want mention of different fields", findings[0].Reason)
		}
	})

	t.Run("matching keys via shared helper", func(t *testing.T) {
		tree := writeFixture(t, "keyedok", `
func init() {
	_ = registry.Register(registry.Registration{
		Name:      "keyedok",
		RunEngine: runKeyedOK,
		Commands:  commandDecls(),
		Pipes:     pipeDecls(),
	})
}

func commandDecls() []sdk.CommandDecl { return []sdk.CommandDecl{{Name: "show keyedok status"}} }

func pipeDecls() []sdk.PipeDecl {
	return []sdk.PipeDecl{
		{Command: "show keyedok status", Name: "limit", Argument: "text", Keys: []string{"peer", "prefix"}},
	}
}

func runKeyedOK(conn net.Conn) int {
	var p sdk.Plugin
	_ = p.Run(nil, sdk.Registration{
		Commands: commandDecls(),
		Pipes:    pipeDecls(),
	})
	return 0
}
`)

		findings, err := Check(tree, 0)
		if err != nil {
			t.Fatalf("check: %v", err)
		}
		if len(findings) != 0 {
			t.Fatalf("matching PipeDecl.Keys answered %d finding(s): %+v", len(findings), findings)
		}
	})
}
