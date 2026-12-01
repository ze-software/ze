// Design: docs/architecture/doctor-and-health-checks.md -- a retained filter restore has both doctor routes.
// Related: register_restore_doctor.go -- the hub's pre-config and runtime declarations.

package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/zefs"
)

// VALIDATES: both registered checks read the storage dependency supplied by their route.
// PREVENTS: a malformed registration preventing boot or either doctor route missing a retained restore.
func TestFilterRestoreDoctorReportsRetainedIntent(t *testing.T) {
	store := storage.CreateMemory()
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	statestore.SetStore(store)
	t.Cleanup(func() { statestore.SetStore(nil) })

	offline := registeredFilterRestoreCheck(t, diagnostic.DoctorPhasePreConfig, "storage-filter-restore")
	live := registeredFilterRestoreCheck(t, diagnostic.DoctorPhaseRuntime, "storage-filter-restore-runtime")
	offlineCtx := diagnostic.DoctorCheckContext{Store: store, ConfigDir: t.TempDir()}
	liveCtx := diagnostic.DoctorCheckContext{}
	assert.Empty(t, offline.Check(offlineCtx))
	assert.Empty(t, live.Check(liveCtx))

	require.NoError(t, store.WriteKey(zefs.KeyConfigRestoreIntent.Key(), []byte(`{"config":"ze.conf"}`)))
	diskRows := offline.Check(offlineCtx)
	liveRows := live.Check(liveCtx)
	require.Len(t, diskRows, 1)
	require.Len(t, liveRows, 1)
	assert.Equal(t, offlineCtx.ConfigDir, diskRows[0].Path)
	for _, finding := range []diagnostic.Diagnostic{diskRows[0], liveRows[0]} {
		assert.Equal(t, codeDoctorFilterRestorePending, finding.Code)
		assert.Equal(t, diagnostic.SeverityError, finding.Severity)
		assert.Equal(t, "ze start", finding.Fix)
	}
}

func registeredFilterRestoreCheck(t *testing.T, phase diagnostic.DoctorCheckPhase, name string) diagnostic.DoctorCheck {
	t.Helper()
	for _, check := range diagnostic.DoctorChecksForPhase(phase) {
		if check.Name == name {
			require.Contains(t, check.Dependencies, "storage")
			require.Contains(t, check.Codes, codeDoctorFilterRestorePending)
			return check
		}
	}
	t.Fatalf("doctor has no %s check for %s", phase, name)
	return diagnostic.DoctorCheck{}
}
