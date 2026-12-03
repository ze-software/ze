// Design: docs/architecture/api/process-protocol.md -- failure-policy ignore lifecycle test plugin
// VALIDATES: fakelifecycleignore counts generations across restarts, serves status/exit commands,
// and fires its exit trigger once without blocking the command response.
// PREVENTS: generation counter drift or duplicate exit triggers across internal and forked tests.

package fakelifecycleignore

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestRegistrationAndCommandsMatch(t *testing.T) {
	reg := registry.Lookup(Name)
	if reg == nil {
		t.Fatalf("plugin %q not registered", Name)
	}
	if reg.RunEngine == nil {
		t.Fatalf("plugin %q has nil RunEngine", Name)
	}
	if reg.CLIHandler == nil {
		t.Fatalf("plugin %q has nil CLIHandler", Name)
	}
	want := commandDecls()
	if len(reg.Commands) != len(want) {
		t.Fatalf("registered command count = %d, want %d", len(reg.Commands), len(want))
	}
	for i := range want {
		if reg.Commands[i].Name != want[i].Name {
			t.Errorf("command[%d] = %q, want %q", i, reg.Commands[i].Name, want[i].Name)
		}
	}
}

func TestCommandHandlerGenerationsAndExit(t *testing.T) {
	t.Chdir(t.TempDir())

	var exitCalls atomic.Int32
	gen1 := &commandHandler{
		generation: sync.OnceValues(nextGeneration),
		trigger: func() {
			exitCalls.Add(1)
		},
	}

	status, data, err := gen1.dispatch("", StatusCommand, nil, "", nil)
	if err != nil {
		t.Fatalf("status command failed: %v", err)
	}
	if status != rpc.StatusDone {
		t.Fatalf("status = %q, want %q", status, rpc.StatusDone)
	}
	payload, ok := data.(map[string]any)
	if !ok {
		t.Fatalf("data type = %T, want map[string]any", data)
	}
	if got := payload[generationKey]; got != "lifecycle-ignore-1" {
		t.Fatalf("generation = %v, want lifecycle-ignore-1", got)
	}

	status, data, err = gen1.dispatch("", ExitCommand, nil, "", nil)
	if err != nil {
		t.Fatalf("exit command failed: %v", err)
	}
	if status != rpc.StatusDone {
		t.Fatalf("exit status = %q, want %q", status, rpc.StatusDone)
	}
	if exitCalls.Load() != 1 {
		t.Fatalf("exitCalls = %d, want 1", exitCalls.Load())
	}
	exitPayload, ok := data.(map[string]any)
	if !ok {
		t.Fatalf("exit data type = %T, want map[string]any", data)
	}
	if got := exitPayload[messageKey]; got != "lifecycle-ignore generation 1 exiting" {
		t.Fatalf("exit message = %v, want lifecycle-ignore generation 1 exiting", got)
	}

	gen2 := &commandHandler{
		generation: sync.OnceValues(nextGeneration),
		trigger:    func() {},
	}
	_, data2, err := gen2.dispatch("", StatusCommand, nil, "", nil)
	if err != nil {
		t.Fatalf("generation 2 status failed: %v", err)
	}
	payload2, ok := data2.(map[string]any)
	if !ok {
		t.Fatalf("generation 2 data type = %T, want map[string]any", data2)
	}
	if got := payload2[generationKey]; got != "lifecycle-ignore-2" {
		t.Fatalf("generation 2 = %v, want lifecycle-ignore-2", got)
	}
}
