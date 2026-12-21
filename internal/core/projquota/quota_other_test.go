// Design: docs/architecture/appliance/on-device-installer.md -- no project quota off Linux
// Related: quota_other.go -- the non-Linux stubs under test

//go:build !linux

package projquota_test

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/projquota"
)

// TestReadProjectUnsupportedOffLinux proves ReadProject returns 0 and
// ErrUnsupported on non-Linux platforms.
//
// VALIDATES: spec-container-8-capped-storage non-Linux build compatibility.
// PREVENTS: ReadProject silently returning 0, nil off Linux and reading as unassigned.
func TestReadProjectUnsupportedOffLinux(t *testing.T) {
	id, err := projquota.ReadProject(t.TempDir())
	if id != 0 {
		t.Errorf("ReadProject id = %d, want 0", id)
	}
	if !errors.Is(err, projquota.ErrUnsupported) {
		t.Errorf("ReadProject err = %v, want ErrUnsupported", err)
	}
}
