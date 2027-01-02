// Design: docs/architecture/vpp-direct-start.md -- how long a ze waits for an old VPP, and what ends one.
package vpp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"go.fd.io/govpp/api"
)

// holdLock makes the old VPP the holder of the start lock for as long as it runs.
func (r *oldVPPRig) holdLock(t *testing.T) {
	t.Helper()
	holder := startLockHolderFn
	t.Cleanup(func() { startLockHolderFn = holder })
	startLockHolderFn = func(string) (int, error) {
		if r.old.isDead() {
			return 0, nil
		}
		return oldVPPPID, nil
	}
}

func (r *oldVPPRig) forgetRecord(t *testing.T) {
	t.Helper()
	if err := os.Remove(r.files.path(vppStartRecordFile)); err != nil {
		t.Fatal(err)
	}
}

// recordAfter writes the start record as a start command does once VPP is loaded.
func (r *oldVPPRig) recordAfter(t *testing.T, load time.Duration, digest string) {
	t.Helper()
	time.AfterFunc(load, func() {
		record := StartRecord{PID: oldVPPPID, PidfdInode: checkTestInode, ManifestSHA256: digest}
		if err := writeStartRecordAtomic(r.files.path(vppStartRecordFile), record); err != nil {
			t.Error(err)
		}
	})
}

// VALIDATES: AC-26: a VPP that still loads has no start record, and the start lock finds
// it. Ze waits for its record and then decides as for every other one. Without a record and
// without an answer it is ended after the limits. One that answers and whose record cannot
// be read stays.
// PREVENTS: a second VPP beside one that loads.
func TestLoadingVPPIsNoSecondStart(t *testing.T) {
	const load = 4 * time.Second
	t.Run("this release", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newOldVPPRig(t)
			rig.holdLock(t)
			rig.forgetRecord(t)
			rig.recordAfter(t, load, oldVPPDigest)
			rig.silentUntil = time.Now().Add(load + 2*time.Second)
			used, err := rig.m.settleOldVPP(t.Context())
			if err != nil || !used {
				t.Errorf("a VPP that loaded gives %v and %v, want that it is used", used, err)
			}
			rig.requireUntouched(t)
			rig.m.connector.Close()
		})
	})
	t.Run("another release", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newOldVPPRig(t)
			rig.holdLock(t)
			rig.forgetRecord(t)
			rig.recordAfter(t, load, strings.Repeat("b", 64))
			rig.silentUntil = time.Now().Add(time.Hour)
			begun := time.Now()
			_, err := rig.start(t)
			rig.requireStartAfterTheEnd(t, err)
			if waited := time.Since(begun); waited > load+time.Second {
				t.Errorf("Ze waited %s, and the record was there after %s", waited, load)
			}
		})
	})
	t.Run("never ready", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newOldVPPRig(t)
			rig.holdLock(t)
			rig.forgetRecord(t)
			rig.silentUntil = time.Now().Add(time.Hour)
			_, err := rig.start(t)
			rig.requireStartAfterTheEnd(t, err)
			if got := rig.old.kills.Load(); got != 1 {
				t.Errorf("Ze signaled it %d times, want once", got)
			}
		})
	})
	t.Run("unreadable record", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newOldVPPRig(t)
			rig.holdLock(t)
			if err := os.WriteFile(rig.files.path(vppStartRecordFile), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
			rig.silentUntil = time.Now().Add(load)
			answered, err := rig.m.settleOldVPP(t.Context())
			if err != nil || !answered {
				t.Errorf("a VPP that answers gives %v and %v", answered, err)
			}
			rig.requireUntouched(t)
			rig.m.connector.Close()
		})
	})
}

// VALIDATES: AC-26: the holder of the start lock is proven by asking twice. A holder that
// ended in between is looked for again, and one that Ze cannot see is an error and not "no
// VPP".
// PREVENTS: a signal to a process that got the PID of the holder.
func TestLockHolderIsProvenTwice(t *testing.T) {
	rig := newOldVPPRig(t)
	holder := startLockHolderFn
	t.Cleanup(func() { startLockHolderFn = holder })
	record := rig.files.path(vppStartRecordFile)
	for name, tc := range map[string]struct {
		answers []int
		pid     int
	}{
		"the same twice":       {answers: []int{oldVPPPID, oldVPPPID}, pid: oldVPPPID},
		"ended in between":     {answers: []int{oldVPPPID, 0, 0}},
		"another one after it": {answers: []int{oldVPPPID, 9, oldVPPPID, oldVPPPID}, pid: oldVPPPID},
	} {
		t.Run(name, func(t *testing.T) {
			left := slices.Clone(tc.answers)
			startLockHolderFn = func(string) (int, error) {
				if len(left) == 0 {
					t.Fatal("Ze asks once more than it needs")
				}
				pid := left[0]
				left = left[1:]
				return pid, nil
			}
			process, pid, err := lockedVPP(record)
			if err != nil {
				t.Fatal(err)
			}
			if pid != tc.pid || (process != nil) != (tc.pid != 0) {
				t.Errorf("the holder is %v with the PID %d, want the PID %d", process, pid, tc.pid)
			}
			if process != nil {
				_ = process.release()
			}
		})
	}
	unseen := errors.New("a process that this ze cannot see")
	startLockHolderFn = func(string) (int, error) { return 0, unseen }
	if _, _, err := lockedVPP(record); !errors.Is(err, unseen) {
		t.Errorf("a holder that Ze cannot see gives %v", err)
	}
}

// VALIDATES: AC-26, R-16: a VPP that needs 5 seconds for one answer is used, because it has
// alive-time for it, as it has while ze runs.
// PREVENTS: the end of a VPP that forwards and is only slow.
func TestSlowVPPIsUsed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newOldVPPRig(t)
		connectVPPOnceFn = func(ctx context.Context, socket string) (connectorConnection, error) {
			if err := realWaitDuration(ctx, 5*time.Second); err != nil {
				return nil, err
			}
			return rig.connect(ctx, socket)
		}
		used, err := rig.m.settleOldVPP(t.Context())
		if err != nil || !used {
			t.Errorf("a slow VPP gives %v and %v, want that it is used", used, err)
		}
		rig.requireUntouched(t)
		rig.m.connector.Close()
	})
}

// VALIDATES: AC-26, R-16: Ze ends an old VPP only when VPP caused the failure of every try: a
// timeout, nobody that listens, no socket, or a connection that VPP closed. A failure of Ze
// itself ends none, and is a refusal that the manager tries again.
// PREVENTS: an outage because ze has too many open files.
func TestFailureOfZeEndsNoVPP(t *testing.T) {
	dial := func(err error) error {
		return &net.OpError{Op: "dial", Net: "unix", Err: os.NewSyscallError("connect", err)}
	}
	for name, tc := range map[string]struct {
		err    error
		silent bool
	}{
		"timeout of the answer":  {err: &net.OpError{Op: "read", Net: "unix", Err: os.ErrDeadlineExceeded}, silent: true},
		"timeout of the try":     {err: context.DeadlineExceeded, silent: true},
		"full queue of the VPP":  {err: dial(syscall.EAGAIN), silent: true},
		"nobody listens":         {err: dial(syscall.ECONNREFUSED), silent: true},
		"no socket":              {err: &os.PathError{Op: "stat", Path: "/api.sock", Err: syscall.ENOENT}, silent: true},
		"too many open files":    {err: dial(syscall.EMFILE)},
		"no permission":          {err: dial(syscall.EACCES)},
		"failed witness":         {err: errors.New("vpp: cannot retain the Unix peer process")},
		"retained process limit": {err: errors.New("vpp: retained process limit reached")},
		"connection closed":      {err: io.EOF, silent: true},
		"half an answer":         {err: io.ErrUnexpectedEOF, silent: true},
		"connection reset":       {err: &net.OpError{Op: "read", Net: "unix", Err: syscall.ECONNRESET}, silent: true},
		"broken pipe":            {err: &net.OpError{Op: "write", Net: "unix", Err: syscall.EPIPE}, silent: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newOldVPPRig(t)
				connectVPPOnceFn = func(context.Context, string) (connectorConnection, error) { return nil, tc.err }
				_, err := rig.m.settleOldVPP(t.Context())
				if tc.silent {
					if err != nil || rig.old.kills.Load() != 1 {
						t.Errorf("a silent VPP gives %v and %d signals, want one signal", err, rig.old.kills.Load())
					}
					return
				}
				if refusal, ok := errors.AsType[*bundleRefusalError](err); !ok || refusal.Code != codeDoctorVPPProcess {
					t.Errorf("got %v, want a refusal with %s", err, codeDoctorVPPProcess)
				}
				rig.requireUntouched(t)
			})
		})
	}
}

// VALIDATES: AC-26, R-16: one try that failed in Ze itself leaves the old VPP alone, whatever
// the others met and wherever that try comes: VPP could have answered it.
// PREVENTS: the end of a VPP that dropped one connection at the very end of the limit.
func TestOneFailureOfZeEndsNoVPP(t *testing.T) {
	failureOfZe := &net.OpError{Op: "dial", Net: "unix", Err: os.NewSyscallError("connect", syscall.EMFILE)}
	for name, failure := range map[string]func(begun time.Time) error{
		"first": func(begun time.Time) error {
			if time.Since(begun) < time.Second {
				return failureOfZe
			}
			return io.EOF
		},
		"all but the last": func(begun time.Time) error {
			if time.Since(begun) < 29*time.Second {
				return failureOfZe
			}
			return io.EOF
		},
		"last": func(begun time.Time) error {
			if time.Since(begun) < 29*time.Second {
				return io.EOF
			}
			return failureOfZe
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newOldVPPRig(t)
				begun := time.Now()
				met := map[error]int{}
				connectVPPOnceFn = func(context.Context, string) (connectorConnection, error) {
					err := failure(begun)
					met[err]++
					return nil, err
				}
				_, err := rig.m.settleOldVPP(t.Context())
				if refusal, ok := errors.AsType[*bundleRefusalError](err); !ok || refusal.Code != codeDoctorVPPProcess {
					t.Errorf("got %v, want a refusal with %s", err, codeDoctorVPPProcess)
				}
				rig.requireUntouched(t)
				if len(met) != 2 {
					t.Errorf("the tries met %v, want failures of both kinds", met)
				}
			})
		})
	}
}

// VALIDATES: an absent API socket is told apart from every other failure.
// PREVENTS: a VPP without a socket that Ze never ends, because GoVPP gives a text alone.
func TestAbsentSocketIsNamed(t *testing.T) {
	_, err := connectVPPOnce(t.Context(), filepath.Join(t.TempDir(), "api.sock"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a socket that is not there gives %v", err)
	}
}

// VALIDATES: the log names the socket on which the old VPP did not answer.
func TestSilentVPPLogNamesTheSocket(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newOldVPPRig(t)
		before := logger()
		t.Cleanup(func() { setVPPLogger(before) })
		var log bytes.Buffer
		setVPPLogger(slog.New(slog.NewTextHandler(&log, nil)))
		rig.silentUntil = time.Now().Add(time.Hour)
		if _, err := rig.m.settleOldVPP(t.Context()); err != nil {
			t.Fatal(err)
		}
		if want := "did not answer on " + rig.m.settings.APISocket + " within 30 seconds"; !strings.Contains(log.String(), want) {
			t.Errorf("the log does not say %q:\n%s", want, log.String())
		}
	})
}

// VALIDATES: the warning before Ze ends a silent VPP that only the start lock proves names
// the process that holds the lock, also beside the start record of a VPP that ended.
// PREVENTS: a warning about the process 0, or about one that is long gone.
func TestSilentVPPLogNamesTheLockHolder(t *testing.T) {
	for name, stale := range map[string]bool{"without a record": false, "beside an old record": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newOldVPPRig(t)
				rig.holdLock(t)
				rig.forgetRecord(t)
				if stale {
					ended := StartRecord{PID: oldVPPPID + 1, PidfdInode: checkTestInode + 1, ManifestSHA256: oldVPPDigest}
					if err := writeStartRecordAtomic(rig.files.path(vppStartRecordFile), ended); err != nil {
						t.Fatal(err)
					}
				}
				before := logger()
				t.Cleanup(func() { setVPPLogger(before) })
				var log bytes.Buffer
				setVPPLogger(slog.New(slog.NewTextHandler(&log, nil)))
				rig.silentUntil = time.Now().Add(time.Hour)
				if _, err := rig.m.settleOldVPP(t.Context()); err != nil {
					t.Fatal(err)
				}
				if want := "(process 4711) did not answer"; !strings.Contains(log.String(), want) {
					t.Errorf("the log does not say %q:\n%s", want, log.String())
				}
			})
		})
	}
}

// VALIDATES: AC-26: the plugin waits 60 seconds for old VPPs in all, however often its
// manager looks at one.
// PREVENTS: a ze that does not start, because each look gives the wait a new 60 seconds.
func TestOldVPPWaitHasOneEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newOldVPPRig(t)
		lifecycle := newVPPLifecycle(t.Context(), func(ctx context.Context, _ *VPPSettings, _ *startupRequirements, _ bool, _ chan<- startupSignal) error {
			clock, ok := ctx.Value(startClockContextKey{}).(chan<- bool)
			if !ok {
				t.Error("the lifecycle gives its manager no clock")
				return nil
			}
			clock <- true
			time.Sleep(40 * time.Second)
			clock <- false
			clock <- true
			<-ctx.Done()
			return nil
		})
		begun := time.Now()
		if err := errors.Join(lifecycle.Install(rig.m.settings), lifecycle.Start()); err != nil {
			t.Error(err)
		}
		if took := time.Since(begun); took != oldVPPWaitMax {
			t.Errorf("the start of the plugin took %s, want %s", took, oldVPPWaitMax)
		}
		if err := lifecycle.Stop(); err != nil {
			t.Error(err)
		}
	})
}

// VALIDATES: AC-26: a unit of another release that does not stop is a refusal, which ends
// the wait of the plugin, and the manager tries again with a growing pause.
// PREVENTS: 20 tries each second to stop a unit that does not stop.
func TestUnitThatDoesNotStopIsARefusal(t *testing.T) {
	m := newLifecycleTestManager(t, testRecoverySettings())
	t.Cleanup(clearStartRefusalReports)
	receipt := make(chan startupSignal, 1)
	m.startup = receipt
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var pauses []time.Duration
	err := m.runLifecycleWithOps(ctx, "", lifecycleOps{
		now: time.Now,
		waitDuration: func(_ context.Context, pause time.Duration) error {
			pauses = append(pauses, pause)
			if len(pauses) < 3 {
				return nil
			}
			cancel()
			return ctx.Err()
		},
		probeExistingSocket: func(context.Context) (*socketPeerProbe, error) {
			return &socketPeerProbe{classification: peerIdentityClassification{verdict: peerIdentityOtherRelease, otherUnit: commitTestOldUnit}}, nil
		},
		stopOtherReleaseUnit: func(context.Context, string, *ProcessLease) (stopUnitResult, error) {
			return stopUnitResult{}, errors.New("systemd refused")
		},
		startVPP: func(context.Context, string, string) (*activeVPPInstance, error) {
			t.Error("Ze starts VPP beside the one of the other release")
			return nil, errStartAsked
		},
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("the manager ends with %v", err)
	}
	if want := []time.Duration{time.Second, time.Second, 2 * time.Second}; !slices.Equal(pauses, want) {
		t.Errorf("the pauses are %v, want %v", pauses, want)
	}
	sig := <-receipt
	retrying, ok := sig.(startupRetrying)
	if !ok {
		t.Fatalf("receipt = %#v, want startupRetrying", sig)
	}
	refusal := refusalOf(t, retrying.err)
	if refusal.Code != codeDoctorVPPProcess || refusal.Fix != "systemctl status "+commitTestOldUnit {
		t.Errorf("the plugin gets %+v", refusal)
	}
}

// VALIDATES: AC-26: every stop of ze without systemd also ends a VPP that its manager did
// not use yet. A planned restart with systemd, and a configuration without VPP, end none.
// PREVENTS: a VPP that outlives a normal stop, because ze still waited for it.
func TestNormalStopEndsTheVPPThatWasNotUsedYet(t *testing.T) {
	for name, tc := range map[string]struct {
		systemd, disabled bool
		signals           int32
	}{
		"without systemd":      {signals: 1},
		"restart with systemd": {systemd: true},
		"VPP disabled":         {disabled: true},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newOldVPPRig(t)
			setupTestRunDir(t, rig.files.dir)
			if tc.systemd {
				newUnitHost(t)
			}
			rig.m.settings.Enabled = !tc.disabled
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			lifecycle := newVPPLifecycle(ctx, func(ctx context.Context, _ *VPPSettings, _ *startupRequirements, _ bool, ready chan<- startupSignal) error {
				ready <- startupReady{}
				<-ctx.Done()
				return nil
			})
			lifecycle.endLeftVPP = endVPPLeftByManager(func() bool { return tc.systemd })
			if err := errors.Join(lifecycle.Install(rig.m.settings), lifecycle.Start()); err != nil {
				t.Fatal(err)
			}
			cancel() // The signal that stops ze comes before the stop of the plugin.
			if err := lifecycle.Stop(); err != nil {
				t.Error(err)
			}
			if got := rig.old.kills.Load(); got != tc.signals {
				t.Errorf("that VPP got %d signals, want %d", got, tc.signals)
			}
		})
	}
}

// VALIDATES: AC-30: nobody reads that LCP is on while Ze is connected to a VPP that is
// known to lack the plugin. With a list that is known before the connection, and without
// one right after the answer of VPP.
// PREVENTS: an LCP command to a VPP without LCP.
func TestLCPIsOffBeforeOthersUseTheVPP(t *testing.T) {
	for name, listed := range map[string]bool{"with a list": true, "without a list": false} {
		t.Run(name, func(t *testing.T) {
			rig := newOldVPPRig(t)
			rig.m.settings.LCP.Enabled = true
			rig.give(t, pluginLinuxCP)
			if !listed {
				if err := os.Remove(rig.files.path(vppStartModulesFile)); err != nil {
					t.Fatal(err)
				}
				rig.apiAnswer = func() error {
					return &api.CompatibilityError{IncompatibleMessages: []string{"request", "reply"}}
				}
			}
			setActiveLCPSettings(rig.m.settings.LCP, true)
			t.Cleanup(func() { setActiveLCPSettings(LCPSettings{}, false) })
			atConnection := true
			connectVPPOnceFn = func(ctx context.Context, socket string) (connectorConnection, error) {
				settings, _ := GetActiveLCPSettings()
				atConnection = settings.Enabled
				return rig.connect(ctx, socket)
			}
			used, err := rig.m.settleOldVPP(t.Context())
			if err != nil || !used {
				t.Fatalf("a VPP without LCP gives %v and %v, want that it is used", used, err)
			}
			if listed && atConnection {
				t.Error("LCP is on when Ze connects")
			}
			if settings, _ := GetActiveLCPSettings(); settings.Enabled {
				t.Error("LCP is on after Ze knows that VPP lacks it")
			}
			rig.m.connector.Close()
		})
	}
}
