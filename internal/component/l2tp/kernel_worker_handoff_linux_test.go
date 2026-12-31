//go:build linux

package l2tp

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	pppkernel "github.com/ze-software/ze/internal/component/l2tp/ppp/kernel"
)

const handoffDeadline = 10 * time.Second

// VALIDATES: the reactor hands the worker any number of events while the
// worker waits for the reactor to read its reports. PREVENTS: L2TP stopping
// for ever when one StopCCN ends a tunnel whose sessions are still connecting.
func TestReactorNeverWaitsForTheKernelWorker(t *testing.T) {
	const connecting, sessions = 20, 200
	fake := &fakeKernelOps{}
	// The depths of the running subsystem (subsystem.go).
	errCh := make(chan kernelSetupFailed, 16)
	successCh := make(chan kernelSetupSucceeded, 16)
	w := newKernelWorker(fake.ops(), errCh, successCh, discardLogger())
	w.Start()
	t.Cleanup(w.Stop)
	r := &l2tpReactor{kernelWorker: w, logger: discardLogger()}

	setups := make([]kernelSetupEvent, 0, connecting)
	teardowns := make([]kernelTeardownEvent, 0, sessions)
	for sid := uint16(1); sid <= sessions; sid++ {
		setup := setupEvent(7, sid)
		if sid <= connecting {
			setups = append(setups, setup)
		}
		teardowns = append(teardowns, kernelTeardownEvent{localTID: 7, localSID: sid, session: setup.session})
	}

	handed := make(chan struct{})
	go func() {
		defer close(handed)
		r.enqueueKernelEvents(setups, nil)
		r.enqueueKernelEvents(nil, teardowns)
	}()
	select {
	case <-handed:
	case <-time.After(handoffDeadline):
		w.signalStop()
		<-handed
		t.Fatal("the reactor and the kernel worker wait for each other")
	}

	// The reactor reads the reports, and the worker then ends every session in
	// the order it was told: each setup before its own teardown.
	for range connecting {
		select {
		case <-successCh:
		case failed := <-errCh:
			t.Fatalf("setup of session %d failed: %v", failed.localSID, failed.err)
		case <-time.After(handoffDeadline):
			t.Fatal("the worker reported fewer setups than it was given")
		}
	}
	waitFor(t, func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return len(fake.sessionGone) == connecting
	}, "every connected session deleted")
	require.NoError(t, w.pendingCleanup())
}

// VALIDATES: the reactor claims a finished setup while the worker is inside
// the kernel for another session. PREVENTS: the whole control plane pausing
// for each kernel setup of a reconnect storm.
func TestReactorClaimsASetupWhileTheWorkerIsBusy(t *testing.T) {
	fake := &fakeKernelOps{}
	ops := fake.ops()
	inKernel := make(chan struct{})
	release := make(chan struct{})
	plain := ops.pppSetup
	ops.pppSetup = func(ev kernelSetupEvent) (kernelPPPSetup, error) {
		if ev.localSID == 2 {
			close(inKernel)
			<-release
		}
		return plain(ev)
	}
	ops.pppConfig = func(*kernelPPPOwners, pppkernel.InterfaceOperations) (pppkernel.SessionConfig, error) {
		return pppkernel.SessionConfig{ChanFD: 11, UnitFD: 12}, nil
	}
	successCh := make(chan kernelSetupSucceeded, 4)
	w := newKernelWorker(ops, make(chan kernelSetupFailed, 4), successCh, discardLogger())
	w.Start()
	t.Cleanup(w.Stop)
	w.Enqueue(setupEvent(7, 1))
	ready := <-successCh
	w.Enqueue(setupEvent(7, 2))
	<-inKernel

	claimed := make(chan bool, 1)
	go func() {
		transfer, current, err := w.preparePPPTransfer(ready, nil)
		if err != nil || !current {
			claimed <- false
			return
		}
		_, ok := w.takePPPConfig(ready, transfer)
		claimed <- ok
	}()
	select {
	case ok := <-claimed:
		close(release)
		require.True(t, ok, "the finished setup must be claimable")
	case <-time.After(handoffDeadline):
		close(release)
		t.Fatal("the claim waited for the setup of another session")
	}

	// The claim is exclusive: the files are no longer the worker's to close.
	_, current, err := w.preparePPPTransfer(ready, nil)
	require.NoError(t, err)
	require.False(t, current, "a claimed setup must not be claimed twice")
}
