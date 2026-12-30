// Design: docs/architecture/hub-architecture.md -- single rescue refusal gate and exit path.

package hub

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// VALIDATES: during rescue, Now, Confirmed, and WriteOutside enforce write
// kinds before any comparison or window check, never mention "rescue" or any
// refused value, keep pending state untouched, allow stored replacements and
// hub pushes, update Mark on refused signal reloads, and clear cleanly when an
// accepted configuration ends rescue.
// PREVENTS: an edit overwriting refused configuration text, a secret leaking
// into a refusal message, or a rescue staying stuck after an accepted reload.
func TestRescueRefusesEveryCommit(t *testing.T) {
	const secretVal = "s3cr3t-bad-val"

	origRescue := ActiveRescue()
	origWindow := daemonConfirmWindow.Load()
	t.Cleanup(func() {
		SetActiveRescue(origRescue)
		daemonConfirmWindow.Store(origWindow)
		SetOnRescueEnded(nil)
	})

	t.Run("WriteKindUnspecified refused", func(t *testing.T) {
		err := confirm.WriteOutside(nil, confirm.WriteKindUnspecified, func() error { return nil })
		if !errors.Is(err, confirm.ErrWriteKindUnspecified) {
			t.Fatalf("err = %v, want ErrWriteKindUnspecified", err)
		}
	})

	for _, mode := range []struct {
		name           string
		sourceMode     storage.ConfigSource
		wantReplaceErr bool
		wantFixSubstr  string
	}{
		{name: "explicit file", sourceMode: storage.ConfigSourceFile, wantReplaceErr: true, wantFixSubstr: "ze signal reload"},
		{name: "stored config", sourceMode: storage.ConfigSourceStored, wantReplaceErr: false, wantFixSubstr: "ze config import"},
	} {
		t.Run(mode.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "router.conf")
			raw, err := storage.Create(dir)
			if err != nil {
				t.Fatalf("create store: %v", err)
			}
			t.Cleanup(func() { raw.Close() }) //nolint:errcheck // test cleanup
			bound := storage.BindConfigSource(raw, path, mode.sourceMode)

			running := []byte("system { log { level warn; } }\n")
			refused := []byte("policy { route bad { rule first { then { table " + secretVal + "; accept; } } } }\n")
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
			// Open a pending window first to confirm rescue gate runs before window owner refusal.
			if err := window.Confirmed("alice", time.Minute, false, confirm.Commit{
				Snapshot: func() ([]byte, error) { return running, nil },
				Apply:    func() error { return nil },
			}); err != nil {
				t.Fatalf("open pre-rescue window: %v", err)
			}
			window.SetRescueGate(newRescueGate(bound))

			assertRefusal := func(label string, err error) {
				t.Helper()
				if err == nil {
					t.Fatalf("%s: expected refusal, got nil", label)
				}
				refusal, ok := confirm.RescueRefusal(err)
				if !ok {
					t.Fatalf("%s: err = %v, want rescue refusal", label, err)
				}
				text := refusal.Error()
				// Strip the temp directory path, which embeds this test's own name.
				prose := strings.ReplaceAll(text, path, "<path>")
				if strings.Contains(strings.ToLower(prose), "rescue") {
					t.Fatalf("%s: refusal leaks word rescue: %q", label, text)
				}
				if strings.Contains(text, secretVal) {
					t.Fatalf("%s: refusal leaks secret value: %q", label, text)
				}
				if !strings.Contains(text, "earlier configuration") {
					t.Fatalf("%s: refusal missing 'earlier configuration': %q", label, text)
				}
				if !strings.Contains(text, "table") || !strings.Contains(text, "14") {
					t.Fatalf("%s: refusal missing setting/line: %q", label, text)
				}
				if !strings.Contains(text, mode.wantFixSubstr) {
					t.Fatalf("%s: refusal missing fix %q: %q", label, mode.wantFixSubstr, text)
				}
			}

			applied := false
			assertRefusal("Now", window.Now("alice", confirm.Commit{Apply: func() error { applied = true; return nil }}))
			assertRefusal("Confirmed", window.Confirmed("bob", time.Minute, false, confirm.Commit{
				Snapshot: func() ([]byte, error) { applied = true; return nil, nil },
				Apply:    func() error { applied = true; return nil },
			}))
			assertRefusal("WriteChange", confirm.WriteOutside(window, confirm.WriteChange, func() error { applied = true; return nil }))
			if applied {
				t.Fatal("refused commit ran callback")
			}

			// Verify pre-existing pending window stayed untouched.
			if status, open := window.Status(); !open || status.User != "alice" {
				t.Fatalf("pending window = (%v, %v), want open for alice", status, open)
			}
			// Clear the open window for replacement/hub push admission tests.
			if err := window.Accept("alice"); err != nil {
				t.Fatalf("window.Accept: %v", err)
			}

			replaceRan := false
			replaceErr := confirm.WriteOutside(window, confirm.WriteReplacement, func() error { replaceRan = true; return nil })
			if mode.wantReplaceErr {
				assertRefusal("WriteReplacement", replaceErr)
				if replaceRan {
					t.Fatal("explicit file replacement ran during rescue")
				}
			} else if replaceErr != nil || !replaceRan {
				t.Fatalf("stored WriteReplacement = (ran=%v, err=%v), want allowed", replaceRan, replaceErr)
			}

			pushRan := false
			pushErr := confirm.WriteOutside(window, confirm.WriteHubPush, func() error { pushRan = true; return nil })
			if pushErr != nil || !pushRan {
				t.Fatalf("WriteHubPush = (ran=%v, err=%v), want allowed", pushRan, pushErr)
			}

			// Verify configMutationOwner.Upload passes rescue refusal unchanged on explicit file,
			// even when the candidate would otherwise trigger a management lockout.
			if mode.sourceMode == storage.ConfigSourceFile {
				var owner configMutationOwner
				if err := owner.bind(bound, path, window, func(context.Context) error { return nil }); err != nil {
					t.Fatalf("owner.bind: %v", err)
				}
				err := owner.Upload(context.Background(), running)
				if err == nil || !strings.Contains(err.Error(), "earlier configuration") || !strings.Contains(err.Error(), path) {
					t.Fatalf("owner.Upload on explicit file during rescue = %v, want rescue refusal naming file", err)
				}
				lockoutCtx := sourceaccess.WithCommitOrigin(context.Background(),
					sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "198.51.100.7:54321", false, false))
				lockoutCfg := []byte("environment {\n\tssh {\n\t\tallow-from [ 192.0.2.1 ];\n\t}\n}\n")
				err = owner.Upload(lockoutCtx, lockoutCfg)
				if err == nil || !strings.Contains(err.Error(), "earlier configuration") || strings.Contains(err.Error(), "198.51.100.7") {
					t.Fatalf("owner.Upload lockout candidate during rescue = %v, want rescue refusal first", err)
				}
			}
		})
	}

	t.Run("refused reload updates mark and accepted reload ends rescue", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "router.conf")
		raw, err := storage.Create(dir)
		if err != nil {
			t.Fatalf("create store: %v", err)
		}
		t.Cleanup(func() { raw.Close() }) //nolint:errcheck // test cleanup
		bound := storage.BindConfigSource(raw, path, storage.ConfigSourceStored)

		running := []byte("environment { log { level warn; } }\n")
		accepted := []byte("environment { log { level info; } }\n")
		if _, err := storage.WriteCandidateVersion(bound, path, running, time.Now().Add(-time.Hour)); err != nil {
			t.Fatalf("stage running: %v", err)
		}
		if err := storage.PromoteCandidate(bound, path); err != nil {
			t.Fatalf("promote running: %v", err)
		}
		if err := storage.SetRescueRunning(bound, path, running, time.Now().Add(-time.Hour)); err != nil {
			t.Fatalf("SetRescueRunning: %v", err)
		}

		window := confirm.NewWindow(func([]byte) error { return nil }, confirmNopRecorder{})
		t.Cleanup(window.Stop)
		daemonConfirmWindow.Store(window)
		SetActiveRescue(&RescueState{
			Mark:         RescueMark{ConfigPath: path, Reason: RescueReasonLoadConfig, SettingPath: "table", Line: 10},
			RunningData:  running,
			RunningStamp: time.Now().Add(-time.Hour),
		})
		window.SetRescueGate(newRescueGate(bound))

		// Contention errors do not overwrite the current refusal mark.
		updateRescueMarkOnRefusal(path, storage.ErrCandidateExists)
		if ActiveRescue().Mark.Line != 10 {
			t.Fatalf("mark line changed on ErrCandidateExists: got %d, want 10", ActiveRescue().Mark.Line)
		}

		// A new refusal updates the mark without leaking its value.
		newErr := &yang.ValidationError{
			Path:       "preference",
			LineNumber: 22,
			Message:    "invalid uint32: \"" + secretVal + "\"",
		}
		updateRescueMarkOnRefusal(path, newErr)
		updated := ActiveRescue().Mark
		if updated.Line != 22 || updated.SettingPath != "preference" {
			t.Fatalf("updated mark = %+v, want line 22 preference", updated)
		}

		// Accepting a reload ends rescue, invokes callback, clears gate & overlay, and moves recovery pointer.
		ended := false
		SetOnRescueEnded(func() { ended = true })
		if _, err := storage.WriteCandidateVersion(bound, path, accepted, time.Now()); err != nil {
			t.Fatalf("stage accepted: %v", err)
		}
		if err := promoteReloadCandidate(reloadSourceSignal, bound, path); err != nil {
			t.Fatalf("promoteReloadCandidate: %v", err)
		}
		if !ended {
			t.Fatal("onRescueEnded callback did not run")
		}
		if ActiveRescue() != nil {
			t.Fatal("activeRescue still set after accepted reload")
		}
		gotActive, err := storage.ReadActiveConfig(bound, path)
		if err != nil || !bytes.Equal(gotActive, accepted) {
			t.Fatalf("active after exit = (%q, %v), want %q", gotActive, err, accepted)
		}
		gotRec, _, ok, err := storage.ReadRecoveryConfig(bound, path)
		if err != nil || !ok || !bytes.Equal(gotRec, accepted) {
			t.Fatalf("recovery after exit = (%q, %v, %v), want %q", gotRec, ok, err, accepted)
		}
		// Commits are allowed again after rescue ends.
		if err := window.Now("alice", confirm.Commit{Apply: func() error { return nil }}); err != nil {
			t.Fatalf("Now after rescue ended = %v, want nil", err)
		}
	})
}
