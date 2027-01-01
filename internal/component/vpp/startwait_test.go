// Design: docs/architecture/vpp-direct-start.md -- how Ze waits for a VPP it started, and what it does with one it finds.
package vpp

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/memclnt"

	"github.com/ze-software/ze/internal/core/systemdunit"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

// VALIDATES: without systemd, the manager that finds a VPP of another Ze release on the
// socket goes on to its start and does not wait for that VPP to leave by itself, and
// settleOldVPP ends that VPP through its pidfd.
// The stand-in for startVPP calls settleOldVPP itself, so this test does not prove that Ze
// makes that call before a start. TestOwnerlessVPPOfAnotherReleaseIsReplacedOnce proves it,
// with the real startVPPInstance.
// PREVENTS: a plugin that stays down for good after ze died once.
func TestOwnerlessVPPIsEndedBeforeTheStart(t *testing.T) {
	events := captureVPPEvents(t)
	m := newLifecycleTestManager(t, testRecoverySettings())
	m.manifestSHA256 = strings.Repeat("a", 64)
	m.startRecordPath = filepath.Join(m.confDir, vppStartRecordFile)
	if err := writeStartRecordAtomic(m.startRecordPath, StartRecord{PID: 42, PidfdInode: checkTestInode, ManifestSHA256: strings.Repeat("b", 64)}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.settings.APISocket, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	left := &signalTestDescriptor{identity: processIdentity{device: 1, inode: checkTestInode}}
	peer, err := newProcessWitness(left)
	if err != nil {
		t.Fatal(err)
	}
	connect, open := connectVPPOnceFn, openProcessFn
	t.Cleanup(func() {
		connectVPPOnceFn, openProcessFn = connect, open
		_ = peer.release()
	})
	openProcessFn = func(int) (*processWitness, error) { return newProcessWitness(left) }
	connectVPPOnceFn = func(context.Context, string) (connectorConnection, error) {
		if left.isDead() {
			return nil, errors.New("nobody listens")
		}
		return &identityWitnessedConnection{connectorConnection: &recordingConnection{}, peer: peer}, nil
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ops := m.defaultLifecycleOps()
	endedFirst := false
	ops.startVPP = func(ctx context.Context, _, readyEvent string) (*activeVPPInstance, error) {
		if _, err := m.settleOldVPP(ctx); err != nil {
			return nil, err
		}
		endedFirst = left.isDead()
		m.emitEvent(readyEvent)
		lease, _ := newSignalTestLease(t, checkTestInode+1)
		return &activeVPPInstance{lease: lease, lossCh: make(chan error, 1)}, nil
	}
	ops.checkRecoveryEnd = func(context.Context, *activeVPPInstance) (bool, string) { return false, "" }
	ops.checkPresence = nil
	ended := make(chan error, 1)
	go func() { ended <- m.runLifecycleWithOps(ctx, "", ops) }()
	waitUntilCondition(t, func() bool { return slices.Contains(eventNames(events()), vppevents.EventConnected) })
	cancel()
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	if !endedFirst {
		t.Error("Ze started VPP while the one of an earlier ze still ran")
	}
}

// VALIDATES: AC-26: a VPP that Ze cannot end, of another release or silent, is a failed
// start that Ze reports with the text of the spec's example 13 and tries again. No second
// VPP is started beside it.
// PREVENTS: a start error that ends the VPP plugin, and two VPPs on one set of sockets
// and network cards.
func TestOwnerlessVPPThatStaysStopsTheStart(t *testing.T) {
	refused := errors.New("operation not permitted")
	for name, prepare := range map[string]func(*testing.T, *oldVPPRig) string{
		"another release, signal refused": func(t *testing.T, rig *oldVPPRig) string {
			rig.record(t, strings.Repeat("b", 64))
			rig.old.killErr = refused
			return "Linux refused the signal: operation not permitted"
		},
		"silent, signal refused": func(_ *testing.T, rig *oldVPPRig) string {
			rig.silentUntil = time.Now().Add(time.Hour)
			rig.old.killErr = refused
			return "Linux refused the signal: operation not permitted"
		},
		"silent, signal without effect": func(_ *testing.T, rig *oldVPPRig) string {
			rig.silentUntil = time.Now().Add(time.Hour)
			rig.process = stubbornDescriptor{rig.old}
			return "The process did not end within 5s"
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newOldVPPRig(t)
				why := prepare(t, rig)
				_, err := rig.start(t)
				refusal, ok := errors.AsType[*bundleRefusalError](err)
				if !ok || refusal.Code != codeDoctorVPPProcess {
					t.Fatalf("got %v, want a refusal with %s", err, codeDoctorVPPProcess)
				}
				want := bundleRefusalError{
					Code:    codeDoctorVPPProcess,
					Message: "VPP cannot start: Ze cannot end the VPP that an earlier ze left running (process 4711)",
					Why:     why + ". Ze starts no second VPP beside it, and goes on trying",
					Fix:     "sudo kill -KILL 4711",
					Cause:   refusal.Cause,
				}
				if *refusal != want {
					t.Errorf("the refusal is %+v\nwant %+v", *refusal, want)
				}
				if got := rig.starts.Load(); got != 0 {
					t.Errorf("Ze started %d VPPs beside the one that stays", got)
				}
			})
		})
		t.Run(name+", tried again", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Longer than one try, which takes 35 seconds at most, and the longest pause.
				const tries = 3 * time.Minute
				rig := newOldVPPRig(t)
				why := prepare(t, rig)
				rig.run(t)
				time.Sleep(tries)
				signals := rig.old.kills.Load()
				if signals < 2 {
					t.Errorf("the manager tried %d times in %s to end that VPP, want at least 2", signals, tries)
				}
				time.Sleep(tries)
				if got := rig.old.kills.Load(); got <= signals {
					t.Errorf("the manager made %d tries and no other one in the next %s, so it runs no more", got, tries)
				}
				if got := rig.starts.Load(); got != 0 {
					t.Errorf("Ze started %d VPPs beside the one that stays", got)
				}
				if got, found := startFailureReport(); !found || got.Fix != "sudo kill -KILL 4711" || !strings.Contains(got.Message, why) {
					t.Errorf("the report is %+v, want the reason %q and the command that ends that VPP", got, why)
				}
			})
		})
	}
}

// VALIDATES: the host is asked for a start from memory only where a unit is started:
// one that runs is adopted although the host would refuse a start now, and one that
// does not run is refused before systemd is asked.
// PREVENTS: a VPP that forwards and that Ze does not use.
func TestOnlyAStartAsksTheHostForMemory(t *testing.T) {
	show, start := showVPPUnitPropsFn, startVPPUnitFn
	t.Cleanup(func() { showVPPUnitPropsFn, startVPPUnitFn = show, start })
	started := false
	startVPPUnitFn = func(context.Context, string) error { started = true; return nil }
	refused := &bundleRefusalError{Code: doctorVPPMemoryRefusedCode, Message: "no"}
	m := newLifecycleTestManager(t, testRecoverySettings())
	m.unitName = "ze-vpp@26.53.41.service"
	m.startsFromMemory = func() error { return refused }
	for state, want := range map[string]error{
		"ActiveState=active\nSubState=running\n":                        nil,
		"ActiveState=inactive\nSubState=dead\n":                         refused,
		"ActiveState=failed\nSubState=failed\nResult=start-limit-hit\n": refused,
	} {
		showVPPUnitPropsFn = func(context.Context, string, ...string) (systemdunit.Properties, error) {
			return systemdunit.ParseProperties([]byte(state)), nil
		}
		if _, err := m.prepareSystemdUnitForConnect(t.Context(), false, ""); !errors.Is(err, want) {
			t.Errorf("%q answers %v, want %v", state, err, want)
		}
	}
	if started {
		t.Error("a unit was started on a host that refuses it")
	}
}

// VALIDATES: a connection that is lost during the check is a failed start under
// doctor-vpp-process. Ze stops that VPP, and stores neither a result nor a refusal. A
// VPP that answers and refuses the command is still one that cannot be checked.
// PREVENTS: a report that a file of VPP is missing when VPP crashed.
func TestLostConnectionIsNoMissingModule(t *testing.T) {
	for name, tc := range map[string]struct {
		receive func(api.Message) (api.Message, error)
		code    string
		stored  bool
	}{
		"lost": {
			receive: func(api.Message) (api.Message, error) { return nil, io.EOF },
			code:    codeDoctorVPPProcess,
		},
		"command refused": {
			receive: func(request api.Message) (api.Message, error) {
				if _, ping := request.(*memclnt.ControlPing); ping {
					return &memclnt.ControlPingReply{}, nil
				}
				return &startupCLIReply{Retval: -1, Reply: "unknown command"}, nil
			},
			code:   doctorVPPModuleMissingCode,
			stored: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newCheckRig(t, nil)
			rig.giveModules(t, checkTestInode, realModules())
			rig.manager.connector.conn = &recordingConnection{open: func(ctx context.Context) (api.Stream, error) {
				stream := &startupCLITestStream{ctx: ctx}
				stream.receive = func() (api.Message, error) { return tc.receive(stream.request) }
				return stream, nil
			}}
			stopped, events, err := startUnitVPP(t, rig)
			refusal, ok := errors.AsType[*bundleRefusalError](err)
			if !ok || refusal.Code != tc.code {
				t.Fatalf("the start answers %v, want %s", err, tc.code)
			}
			if !stopped {
				t.Error("that VPP was not stopped")
			}
			if len(events) != 0 {
				t.Errorf("the start made the events %q", events)
			}
			_, checkErr := rig.files.readCheck(checkTestInode)
			_, refusalErr := rig.files.readRefusal()
			for file, readErr := range map[string]error{vppStartCheckFile: checkErr, vppStartRefusalFile: refusalErr} {
				if tc.stored && readErr != nil {
					t.Errorf("%s is not there: %v", file, readErr)
				}
				if !tc.stored && !errors.Is(readErr, os.ErrNotExist) {
					t.Errorf("%s was written: %v", file, readErr)
				}
			}
		})
	}
}

// VALIDATES: Ze goes on waiting for a VPP whose files take long to load, as long as
// its process runs, and stops waiting at once when that process ended. A canceled
// start answers exactly the error of its context.
// PREVENTS: a slow host that starts VPP again and again and never uses one.
func TestStartWaitsForASlowLoad(t *testing.T) {
	connect, interval := connectVPPOnceFn, vppStartPollInterval
	t.Cleanup(func() { connectVPPOnceFn, vppStartPollInterval = connect, interval })
	vppStartPollInterval = time.Millisecond
	tries, answersAt := 0, 25 // Of the 30 tries that fit in vppStartTimeout.
	connectVPPOnceFn = func(context.Context, string) (connectorConnection, error) {
		tries++
		if tries < answersAt {
			return nil, os.ErrNotExist
		}
		return &recordingConnection{}, nil
	}
	runs := func(context.Context) bool { return false }
	m := newLifecycleTestManager(t, testRecoverySettings())
	if err := m.connectStartedVPP(t.Context(), runs); err != nil {
		t.Fatalf("after %d tries: %v", tries, err)
	}
	m.connector.Close()

	tries = 0
	if err := m.connectStartedVPP(t.Context(), func(context.Context) bool { return true }); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a VPP whose process ended gives %v", err)
	}
	if tries != 1 {
		t.Errorf("Ze tried %d times to reach a process that ended, want once", tries)
	}

	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if err := m.connectStartedVPP(ended, runs); err != ended.Err() { //nolint:errorlint // The caller tells a clean stop by this exact error.
		t.Errorf("a canceled start answers %v", err)
	}
	if vppStartTimeout >= startupReadyTimeout {
		t.Errorf("the wait of %s does not end before the one of %s around it", vppStartTimeout, startupReadyTimeout)
	}
}
