//go:build ze_ssh

// Design: docs/architecture/hub-architecture.md -- Starting from an earlier accepted configuration
// Design: docs/architecture/appliance/remote-operations.md -- Live configuration upload
// Related: rescue_refusal_test.go -- always-on rescue refusal tests

package hub

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// VALIDATES: configMutationOwner.Upload on an explicit file during rescue
// returns the rescue refusal before checking management SSH lockout.
// PREVENTS: a remote SSH upload of a lockout candidate reporting lockout
// instead of the earlier-configuration refusal while rescue is active.
//
// It parses an ssh block, which only a build with ze_ssh has a schema for.
func TestRescueRefusesUploadLockoutCandidate(t *testing.T) {
	origRescue := ActiveRescue()
	origWindow := daemonConfirmWindow.Load()
	t.Cleanup(func() {
		SetActiveRescue(origRescue)
		daemonConfirmWindow.Store(origWindow)
		SetOnRescueEnded(nil)
	})

	dir := t.TempDir()
	path := filepath.Join(dir, "router.conf")
	raw, err := storage.Create(dir)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	t.Cleanup(func() { raw.Close() }) //nolint:errcheck // test cleanup
	bound := storage.BindConfigSource(raw, path, storage.ConfigSourceFile)

	running := []byte("system { log { level warn; } }\n")
	refused := []byte("policy { route bad { rule first { then { table s3cr3t-bad-val; accept; } } } }\n")
	if err := os.WriteFile(path, refused, 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if _, err := storage.WriteCandidateVersion(bound, path, running, time.Now().Add(-time.Hour)); err != nil {
		t.Fatalf("stage running: %v", err)
	}
	if err := storage.PromoteCandidate(bound, path); err != nil {
		t.Fatalf("promote running: %v", err)
	}
	if _, err := storage.RecordActiveAsRecovery(bound, path); err != nil {
		t.Fatalf("record recovery: %v", err)
	}
	if err := storage.SetRescueRunning(bound, path, running, time.Now().Add(-time.Hour)); err != nil {
		t.Fatalf("SetRescueRunning: %v", err)
	}
	t.Cleanup(func() { storage.ClearRescueRunning(bound) })

	mark := RescueMark{
		ConfigPath:  path,
		Reason:      RescueReasonLoadConfig,
		SettingPath: "table",
		Line:        14,
	}
	SetActiveRescue(&RescueState{Mark: mark, RunningData: running, RunningStamp: time.Now().Add(-time.Hour)})

	window := confirm.NewWindow(func([]byte) error { return nil }, confirmNopRecorder{})
	t.Cleanup(window.Stop)
	window.SetRescueGate(newRescueGate(bound))

	var owner configMutationOwner
	if err := owner.bind(bound, path, window, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("owner.bind: %v", err)
	}
	lockoutCtx := sourceaccess.WithCommitOrigin(context.Background(),
		sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:54321", false, false))
	lockoutCfg := []byte("environment {\n\tssh {\n\t\tallow-from [ 192.0.2.1 ];\n\t}\n}\n")
	err = owner.Upload(lockoutCtx, lockoutCfg)
	if err == nil || !strings.Contains(err.Error(), "earlier configuration") || strings.Contains(err.Error(), "198.51.100.7") {
		t.Fatalf("owner.Upload lockout candidate during rescue = %v, want rescue refusal first", err)
	}
}
