// Design: docs/architecture/l2tp/bng-5-pppoe.md -- a reload after a start that PPPoE refused
// Related: subsystem_reload.go -- Reload, the code under test
// Related: subsystem_refused_start_linux_test.go -- the corrected reload that starts discovery

package pppoe

import (
	"context"
	"errors"
	"testing"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
	"github.com/ze-software/ze/internal/core/opererr"
)

// absentAccess is the access interface no test host has.
const absentAccess = "zeabsent0"

// requireAbsentAccessRefusal fails the test unless err is the refusal of
// absentAccess by name, with the command that removes it.
func requireAbsentAccessRefusal(t *testing.T, err, cause error) {
	t.Helper()
	if !errors.Is(err, cause) {
		t.Fatalf("error = %v, want the cause %v", err, cause)
	}
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("error = %v, want an operator error", err)
	}
	if want := `PPPoE access interface "` + absentAccess + `" could not be prepared`; refusal.Problem() != want {
		t.Errorf("problem = %q, want %q", refusal.Problem(), want)
	}
	if want := "delete pppoe interface " + absentAccess; refusal.Fix() != want {
		t.Errorf("fix = %q, want %q", refusal.Fix(), want)
	}
}

// VALIDATES: after a refused Start, a reload tries the start again: it is
// refused by the name of the access interface while that interface still cannot
// be prepared, and applied once the configuration stops asking for PPPoE.
// PREVENTS: every commit on a running ze being refused with "subsystem not
// started" because PPPoE was left down, and a corrected block that only a
// restart applies.
// MUTATION: dropping the startRefused case of Reload turns this red.
func TestPPPoEReloadAfterRefusedStart(t *testing.T) {
	ctx := context.Background()
	cause := errors.New("no such device")
	selectAccessConfigurationBackend(t, accessConfigurationBackend(t,
		func(context.Context, string) (dataplane.Access, error) { return nil, cause }))

	sub := NewSubsystem(Parameters{Enabled: true, Interfaces: []InterfaceConfig{{Name: absentAccess}}})
	requireAbsentAccessRefusal(t, sub.Start(ctx, nil, nil), cause)

	cp := zeconfig.NewProvider()
	cp.SetRoot(SubsystemName, map[string]any{
		"enabled":   "true",
		"interface": map[string]any{absentAccess: map[string]any{}},
	})
	requireAbsentAccessRefusal(t, sub.Reload(ctx, cp), cause)

	cp.SetRoot(SubsystemName, map[string]any{"enabled": "false"})
	if err := sub.Reload(ctx, cp); err != nil {
		t.Fatalf("Reload with PPPoE disabled: %v", err)
	}
	if !sub.started {
		t.Error("the subsystem is not started and idle after an applied reload")
	}
	if err := sub.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}
