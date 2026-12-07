package hub

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
)

const (
	testGuardUser     = "sshd"
	testGuardStoreDir = "/etc/ze"
)

// TestRefuseLateDropWithRootOwnedDiskStore verifies guardLatePrivilegeDrop
// refuses to switch away from root when a disk store is already open, while
// permitting a pre-joinDeclaredPlugins drop for nil/memory stores and remaining
// a no-op when already non-root or when no user is configured.
//
// VALIDATES: spec-ze-user-store-ownership-and-drop-order AC-3, Wiring Test.
// PREVENTS: switching UID under an already-open root-owned disk store and
// failing every subsequent secureNode write with ErrPermissions.
func TestRefuseLateDropWithRootOwnedDiskStore(t *testing.T) {
	t.Run("root with open disk store and configured user refuses without calling dropFn", func(t *testing.T) {
		called := false
		dropFn := func(privilege.DropConfig) error {
			called = true
			return nil
		}

		err := guardLatePrivilegeDrop(0, privilege.DropConfig{User: testGuardUser}, true, testGuardStoreDir, dropFn)
		if called {
			t.Fatal("dropFn was invoked despite open root-owned disk store")
		}
		if err == nil {
			t.Fatal("guardLatePrivilegeDrop returned nil, want refusal error")
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("error %T is not *opererr.Error: %v", err, err)
		}
		rendered := opErr.Error()
		lower := strings.ToLower(rendered)
		if !strings.Contains(rendered, testGuardUser) {
			t.Errorf("error %q does not name target user %q", rendered, testGuardUser)
		}
		if !strings.Contains(rendered, testGuardStoreDir) {
			t.Errorf("error %q does not name store directory %q", rendered, testGuardStoreDir)
		}
		if !strings.Contains(lower, "ownership") {
			t.Errorf("error %q does not mention ownership transfer", rendered)
		}
		if !strings.Contains(rendered, "ZE_USER") {
			t.Errorf("error %q does not mention ZE_USER", rendered)
		}
	})

	t.Run("root without disk store invokes dropFn once and propagates result", func(t *testing.T) {
		wantCfg := privilege.DropConfig{User: testGuardUser, Group: "staff"}
		calls := 0
		var gotCfg privilege.DropConfig
		dropFn := func(cfg privilege.DropConfig) error {
			calls++
			gotCfg = cfg
			return nil
		}

		if err := guardLatePrivilegeDrop(0, wantCfg, false, "", dropFn); err != nil {
			t.Fatalf("guardLatePrivilegeDrop returned unexpected error: %v", err)
		}
		if calls != 1 {
			t.Fatalf("dropFn called %d times, want 1", calls)
		}
		if gotCfg != wantCfg {
			t.Fatalf("dropFn received %+v, want %+v", gotCfg, wantCfg)
		}

		dropErr := errors.New("drop failed")
		calls = 0
		err := guardLatePrivilegeDrop(0, wantCfg, false, "", func(privilege.DropConfig) error {
			calls++
			return dropErr
		})
		if calls != 1 {
			t.Fatalf("dropFn called %d times, want 1", calls)
		}
		if !errors.Is(err, dropErr) {
			t.Fatalf("got error %v, want %v", err, dropErr)
		}
	})

	t.Run("non-root is a no-op", func(t *testing.T) {
		called := false
		dropFn := func(privilege.DropConfig) error {
			called = true
			return nil
		}

		if err := guardLatePrivilegeDrop(1000, privilege.DropConfig{User: testGuardUser}, true, testGuardStoreDir, dropFn); err != nil {
			t.Fatalf("guardLatePrivilegeDrop returned unexpected error: %v", err)
		}
		if called {
			t.Fatal("dropFn was invoked for non-root uid")
		}
	})

	t.Run("root with empty user is a no-op", func(t *testing.T) {
		called := false
		dropFn := func(privilege.DropConfig) error {
			called = true
			return nil
		}

		if err := guardLatePrivilegeDrop(0, privilege.DropConfig{}, true, testGuardStoreDir, dropFn); err != nil {
			t.Fatalf("guardLatePrivilegeDrop returned unexpected error: %v", err)
		}
		if called {
			t.Fatal("dropFn was invoked with empty user")
		}
	})
}
