// Design: docs/architecture/cli/output-and-pipes.md -- offline ze pipe Stage 2 operators and TTY width options.

//go:build ze_core

package main

import (
	"strings"
	"testing"
)

const zePipeStage2Peers = `{"peers":[` +
	`{"address":"192.0.2.10","asn":65001,"description":"upstream-transit-west","peer":"edge1","prefixes":1200,"state":"established"},` +
	`{"address":"192.0.2.20","asn":65002,"description":"upstream-transit-east","peer":"edge2","prefixes":3400,"state":"idle"}` +
	`]}`

// TestZePipeAcceptsSelectAndWidthOptions proves offline `ze pipe` executes
// Stage 2 operators (select, hide, where, exclude, sort, get, transpose,
// vertical, wide, depth, recursive), refuses legacy display, forwards TTY
// stdout width into human rendering while keeping json invariant, and prints
// `ze pipe select` in pipeUsage.
//
// VALIDATES: AC-1, AC-2, AC-3, AC-5, AC-6 offline ze pipe path.
// PREVENTS: ze pipe dropping TTY stdout width or leaving display in usage.
func TestZePipeAcceptsSelectAndWidthOptions(t *testing.T) {
	restore := pipeStdoutWidth
	t.Cleanup(func() { pipeStdoutWidth = restore })
	pipeStdoutWidth = func() int { return 0 }

	t.Run("select, where, sort, hide, exclude, and get", func(t *testing.T) {
		stdout, stderr, code := runPipeCaptured(t, zePipeStage2Peers,
			strings.Fields("where state == established | select peer address | json compact"))
		if code != 0 || stderr != "" {
			t.Fatalf("runPipe select/where failed: code=%d stderr=%q stdout=%q", code, stderr, stdout)
		}
		if !strings.Contains(stdout, `"peer":"edge1"`) || !strings.Contains(stdout, `"address":"192.0.2.10"`) ||
			strings.Contains(stdout, `"edge2"`) || strings.Contains(stdout, `"state"`) {
			t.Fatalf("unexpected select/where output: %q", stdout)
		}

		stdout, stderr, code = runPipeCaptured(t, zePipeStage2Peers,
			strings.Fields("sort prefixes desc | hide description state | first 1 | json compact"))
		if code != 0 || stderr != "" {
			t.Fatalf("runPipe sort/hide failed: code=%d stderr=%q stdout=%q", code, stderr, stdout)
		}
		if !strings.Contains(stdout, `"peer":"edge2"`) || strings.Contains(stdout, `"description"`) {
			t.Fatalf("unexpected sort/hide output: %q", stdout)
		}

		stdout, stderr, code = runPipeCaptured(t, zePipeStage2Peers,
			strings.Fields("exclude idle | count | json compact"))
		if code != 0 || stderr != "" || !strings.Contains(stdout, `"count":1`) {
			t.Fatalf("runPipe exclude/count: code=%d stderr=%q stdout=%q", code, stderr, stdout)
		}

		stdout, stderr, code = runPipeCaptured(t, zePipeStage2Peers,
			strings.Fields("get peers | count | json compact"))
		if code != 0 || stderr != "" || !strings.Contains(stdout, `"count":2`) {
			t.Fatalf("runPipe get/count: code=%d stderr=%q stdout=%q", code, stderr, stdout)
		}
	})

	t.Run("legacy display refused", func(t *testing.T) {
		_, stderr, code := runPipeCaptured(t, zePipeStage2Peers, strings.Fields("display peer"))
		if code == 0 || !strings.Contains(stderr, "display") {
			t.Fatalf("expected legacy display refusal, got code=%d stderr=%q", code, stderr)
		}
	})

	t.Run("TTY width adapts text layout and leaves json invariant", func(t *testing.T) {
		pipeStdoutWidth = func() int { return 0 }
		unbounded, stderr, code := runPipeCaptured(t, zePipeStage2Peers, []string{"text"})
		if code != 0 || stderr != "" {
			t.Fatalf("unbounded text failed: code=%d stderr=%q", code, stderr)
		}
		firstLine, _, _ := strings.Cut(unbounded, "\n")
		if !strings.Contains(firstLine, "address") || !strings.Contains(firstLine, "description") {
			t.Fatalf("expected horizontal columns when width=0, got:\n%s", unbounded)
		}

		pipeStdoutWidth = func() int { return 62 }
		transposed, stderr, code := runPipeCaptured(t, zePipeStage2Peers, []string{"text"})
		if code != 0 || stderr != "" {
			t.Fatalf("transposed text failed: code=%d stderr=%q", code, stderr)
		}
		transposedFirst, _, _ := strings.Cut(transposed, "\n")
		if !strings.Contains(transposedFirst, "192.0.2.10") || !strings.Contains(transposedFirst, "192.0.2.20") {
			t.Fatalf("expected auto-transposed layout at width=62, got:\n%s", transposed)
		}

		pipeStdoutWidth = func() int { return 40 }
		vertical, stderr, code := runPipeCaptured(t, zePipeStage2Peers, []string{"text"})
		if code != 0 || stderr != "" {
			t.Fatalf("vertical text failed: code=%d stderr=%q", code, stderr)
		}
		if len(strings.Split(strings.TrimSpace(vertical), "\n\n")) != 2 {
			t.Fatalf("expected 2 stacked vertical blocks at width=40, got:\n%s", vertical)
		}

		wideOut, stderr, code := runPipeCaptured(t, zePipeStage2Peers, strings.Fields("wide | text"))
		if code != 0 || stderr != "" || wideOut != unbounded {
			t.Fatalf("wide | text must override narrow width: code=%d stderr=%q got=%q", code, stderr, wideOut)
		}

		narrowJSON, stderr, code := runPipeCaptured(t, zePipeStage2Peers, []string{"json"})
		if code != 0 || stderr != "" {
			t.Fatalf("narrow json failed: code=%d stderr=%q", code, stderr)
		}
		pipeStdoutWidth = func() int { return 120 }
		wideJSON, stderr, code := runPipeCaptured(t, zePipeStage2Peers, []string{"json"})
		if code != 0 || stderr != "" || narrowJSON != wideJSON {
			t.Fatalf("json must be invariant across widths")
		}
	})

	t.Run("depth and recursive", func(t *testing.T) {
		const nested = `{"router":"r1","outer":{"mid":{"a":1,"b":2,"c":3,"deep":"found-at-3"}}}`
		pipeStdoutWidth = func() int { return 0 }
		defaultOut, stderr, code := runPipeCaptured(t, nested, []string{"text"})
		if code != 0 || stderr != "" || strings.Contains(defaultOut, "found-at-3") {
			t.Fatalf("default depth should summarize level 2: code=%d stderr=%q out=%q", code, stderr, defaultOut)
		}
		depthOut, stderr, code := runPipeCaptured(t, nested, strings.Fields("depth 3 | text"))
		if code != 0 || stderr != "" || !strings.Contains(depthOut, "found-at-3") {
			t.Fatalf("depth 3 should reveal nested leaf: code=%d stderr=%q out=%q", code, stderr, depthOut)
		}
		recOut, stderr, code := runPipeCaptured(t, nested, strings.Fields("recursive | text"))
		if code != 0 || stderr != "" || !strings.Contains(recOut, "found-at-3") {
			t.Fatalf("recursive should reveal nested leaf: code=%d stderr=%q out=%q", code, stderr, recOut)
		}
	})

	t.Run("pipeUsage uses select instead of display", func(t *testing.T) {
		usage := captureStderr(t, pipeUsage)
		if !strings.Contains(usage, "ze pipe select address state") {
			t.Fatalf("pipeUsage missing updated select example:\n%s", usage)
		}
		if strings.Contains(usage, "ze pipe display") {
			t.Fatalf("pipeUsage still contains legacy display example:\n%s", usage)
		}
	})
}
