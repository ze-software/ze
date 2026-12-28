//go:build ze_vpp

// Design: docs/architecture/plugin/plugin-system.md -- VPP reload conformance emulator wiring

package all

import (
	"context"
	"testing"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/test/vppstub"
)

func registerVPPConformanceEmulator(t *testing.T) {
	t.Helper()
	restore := vppcomp.RegisterConformanceEmulatorStarter(func(ctx context.Context, initialIPTables ...uint32) (vppcomp.ConformanceEmulator, error) {
		return vppstub.Start(ctx, vppstub.Options{
			Strict:          true,
			InitialIPTables: initialIPTables,
		})
	})
	t.Cleanup(restore)
}
