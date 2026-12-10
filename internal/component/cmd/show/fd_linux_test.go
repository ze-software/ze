//go:build linux

package show

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
)

func TestCategorizeFDTarget(t *testing.T) {
	tests := []struct {
		target string
		want   string
	}{
		{"socket:[12345]", "socket"},
		{"pipe:[67890]", "pipe"},
		{"anon_inode:[eventpoll]", "anon_inode"},
		{"/dev/null", "device"},
		{"/etc/ze/config.conf", "file"},
		{"(unknown)", "unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.target, func(t *testing.T) {
			got := categorizeFDTarget(tt.target)
			if got != tt.want {
				t.Errorf("categorizeFDTarget(%q) = %q, want %q", tt.target, got, tt.want)
			}
		})
	}
}

func TestParseProcSelfLimits(t *testing.T) {
	soft, hard := readFDLimits()
	if soft <= 0 {
		t.Errorf("soft limit = %d, expected > 0", soft)
	}
	if hard <= 0 {
		t.Errorf("hard limit = %d, expected > 0", hard)
	}
	if hard < soft {
		t.Errorf("hard limit %d < soft limit %d", hard, soft)
	}
}

// VALIDATES: `| recursive` adds one row per open descriptor under "fds", the
// bare command and `| summary` answer the totals alone, and a positional word
// (the retired `detail`) is refused with the pipe form as its fix.
// PREVENTS: `| recursive` silently answering the summary because the handler
// read only a positional `detail` token the model never declared.
func TestShowSystemFDRecursivePipe(t *testing.T) {
	fdsOf := func(ops []command.PipeOperation) (any, bool) {
		t.Helper()
		resp, err := handleShowSystemFD(nil, commandtest.Args().WithPipeOperations(ops))
		if err != nil {
			t.Fatal(err)
		}
		if resp.Status != plugin.StatusDone {
			t.Fatalf("status %q, want done: %s", resp.Status, resp.Error)
		}
		data, ok := resp.Data.(plugin.Map)
		if !ok {
			t.Fatalf("expected map response, got %T", resp.Data)
		}
		fds, present := data["fds"]
		return fds, present
	}

	fds, present := fdsOf([]command.PipeOperation{{Name: pipeOpRecursive}})
	if !present {
		t.Fatal("| recursive answered no per-descriptor rows")
	}
	rows, ok := fds.([]map[string]any)
	if !ok || len(rows) == 0 {
		t.Fatalf("| recursive answered fds %T with %v, want at least one row (this test holds open files)", fds, fds)
	}
	if _, present := fdsOf(nil); present {
		t.Error("the bare command answered per-descriptor rows")
	}
	if _, present := fdsOf([]command.PipeOperation{{Name: pipeOpSummary}}); present {
		t.Error("| summary answered per-descriptor rows")
	}

	resp, err := handleShowSystemFD(nil, commandtest.Args("detail"))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != plugin.StatusError {
		t.Fatalf("a positional detail answered status %q, want a refusal", resp.Status)
	}
	if !strings.Contains(resp.Error, "| recursive") {
		t.Errorf("the refusal does not name the pipe form: %q", resp.Error)
	}
}

// VALIDATES: `| summary | recursive` is refused, naming the pipe form that
// answers the per-descriptor rows as its fix.
// PREVENTS: the declared `| summary` going unread, so `| summary | recursive`
// silently answers the per-descriptor rows the summary view excludes.
func TestShowSystemFDSummaryConflictsWithRecursive(t *testing.T) {
	ops := []command.PipeOperation{{Name: pipeOpSummary}, {Name: pipeOpRecursive}}
	resp, err := handleShowSystemFD(nil, commandtest.Args().WithPipeOperations(ops))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != plugin.StatusError {
		t.Fatalf("| summary | recursive answered status %q, want a refusal", resp.Status)
	}
	if !strings.Contains(resp.Error, "fix: ze show system file-descriptors | recursive") {
		t.Errorf("the refusal does not name the pipe form: %q", resp.Error)
	}
}

func TestShowSystemFD_Wiring(t *testing.T) {
	resp, err := handleShowSystemFD(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: pipeOpSummary}}))
	if err != nil {
		t.Fatal(err)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatal("expected map response")
	}
	if _, exists := data["total"]; !exists {
		t.Error("missing total field")
	}
	if _, exists := data["by-type"]; !exists {
		t.Error("missing by-type field")
	}
	if _, exists := data["soft-limit"]; !exists {
		t.Error("missing soft-limit field")
	}
}
