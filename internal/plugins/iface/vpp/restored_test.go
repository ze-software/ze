// Design: docs/features/interfaces.md -- the interfaces after a VPP restart
// Related: ifacevpp.go -- DataplaneRestarted, ensureChannel and Close

package ifacevpp

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/component/vpp/incarnation"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

var errTestNoProcess = errors.New("the connected process has no identity")

// unidentifiedConnector is a live connection whose process cannot be told from
// the last one. A process lease needs a live VPP peer, so a unit test has no
// other one.
type unidentifiedConnector struct{ fakeConnector }

var _ incarnation.Source = (*unidentifiedConnector)(nil)

func (*unidentifiedConnector) ConnectionGeneration() (uint64, error) { return 1, nil }

func (*unidentifiedConnector) RetainProcessForGeneration(uint64) (*vppcomp.ProcessLease, error) {
	return nil, errTestNoProcess
}

func newRestoredTestBackend(t *testing.T) *vppBackendImpl {
	t.Helper()
	saved := liveBackend.Load()
	t.Cleanup(func() { liveBackend.Store(saved) })
	made, err := openLiveVPPBackend()
	if err != nil {
		t.Fatalf("openLiveVPPBackend: %v", err)
	}
	b, ok := made.(*vppBackendImpl)
	if !ok {
		t.Fatalf("openLiveVPPBackend made %T, want *vppBackendImpl", made)
	}
	return b
}

// VALIDATES: R-5 "Ze puts back everything it had configured": when the backend
// cannot tell whether VPP restarted, it answers that it did.
// PREVENTS: a restarted VPP taken for the same process, which leaves it with no
// loopback, tunnel or LCP pair and reports nothing.
func TestDataplaneRestartedWhenTheProcessIsUnknown(t *testing.T) {
	for _, tc := range []struct {
		name      string
		connector vppConnector
	}{
		{"no connector", nil},
		{"a connector that names no process", &fakeConnector{connected: true}},
		{"a process with no identity", &unidentifiedConnector{fakeConnector{connected: true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(withConnector(tc.connector))
			if !newRestoredTestBackend(t).DataplaneRestarted() {
				t.Error("DataplaneRestarted = false, want true")
			}
		})
	}
}

// VALIDATES: a VPP whose process cannot be identified still gets its interfaces.
// PREVENTS: an apply refused because the restart check has nothing to compare.
func TestEnsureChannelWithAnUnidentifiedProcess(t *testing.T) {
	t.Cleanup(withConnector(&unidentifiedConnector{fakeConnector{connected: true, ch: &progChannel{}}}))
	b := newRestoredTestBackend(t)
	if err := b.ensureChannel(); err != nil {
		t.Fatalf("ensureChannel = %v, want nil", err)
	}
	if !b.DataplaneRestarted() {
		t.Error("DataplaneRestarted = false for a process that was never identified, want true")
	}
}

// VALIDATES: a VPP whose process cannot be identified is one error event with the reason.
// PREVENTS: a full apply after a reconnect that ze show doctor does not explain.
//
// MUTATION: remove the reportUnidentified call from ensureChannel.
func TestUnidentifiedProcessIsReported(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	if diagnostic.Lookup(codeDoctorVPPIdentity) == nil || !slices.Contains(diagnostic.EventCodes(), codeDoctorVPPIdentity) {
		t.Fatalf("%s is not a described event code", codeDoctorVPPIdentity)
	}
	t.Cleanup(withConnector(&unidentifiedConnector{fakeConnector{connected: true, ch: &progChannel{}}}))
	if err := newRestoredTestBackend(t).ensureChannel(); err != nil {
		t.Fatalf("ensureChannel = %v, want nil", err)
	}
	issues := slices.DeleteFunc(report.Errors(0), func(issue report.Issue) bool { return issue.Code != codeDoctorVPPIdentity })
	if len(issues) != 1 || !strings.Contains(issues[0].Message, errTestNoProcess.Error()) || issues[0].Fix == "" {
		t.Fatalf("events %+v, want one with %q and a fix", issues, errTestNoProcess)
	}
}

// VALIDATES: a backend that a reconnect replaced refuses a call and opens no
// channel, and closing it twice is safe.
// PREVENTS: a caller that kept the old backend opening a channel nobody closes,
// or taking the refusal for "VPP is not ready yet" and waiting for it.
func TestClosedBackendRefusesACall(t *testing.T) {
	t.Cleanup(withConnector(&fakeConnector{connected: true, ch: &progChannel{}}))
	b := newRestoredTestBackend(t)
	for range 2 {
		if err := b.Close(); err != nil {
			t.Fatalf("Close = %v, want nil", err)
		}
	}

	_, err := b.resolveVerified("eth0")
	if !errors.Is(err, errBackendClosed) {
		t.Errorf("a call after Close = %v, want %v", err, errBackendClosed)
	}
	if errors.Is(err, iface.ErrBackendNotReady) {
		t.Errorf("a call after Close answers %v, which its caller would wait for", err)
	}
	if b.ch != nil {
		t.Error("a call after Close opened a channel")
	}
}
