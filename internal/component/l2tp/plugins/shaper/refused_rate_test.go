// Design: docs/research/l2tpv2-ze-integration.md -- l2tp-shaper event handlers
// Related: shaper.go -- onSessionRateChange, which these tests drive
// Related: rate_transaction.go -- applyRate and restoreRate, which these tests drive
// Related: doctor.go -- sessionFailure
// Related: owned_rates_test.go -- mustLimit

package l2tpshaper

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/report"
)

const (
	refusedRateBackend = "test-shaper-replacing"
	refusedRootFix     = "tc qdisc del dev ppp0 root"
)

var errRefusedRate = errors.New("the test kernel refuses the qdisc")

// replacingBackend deletes the limit of an interface before it installs the new one,
// as the kernel backend does, and then refuses the download rate `refused` with err.
type replacingBackend struct {
	*mockBackend
	refused    uint64
	refusesAll bool
	err        error
	restoreErr error
}

func (b *replacingBackend) RestoreOriginal(context.Context, string) error { return b.restoreErr }

func (b *replacingBackend) Apply(_ context.Context, desired map[string]traffic.InterfaceQoS) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for name, qos := range desired {
		delete(b.applied, name)
		if b.refusesAll || qos.Qdisc.RateBps == b.refused {
			return b.err
		}
		b.applied[name] = qos
	}
	return nil
}

// newReplacingOwner answers a shaper over a replacingBackend that refuses the rate of
// doctorRateChange with refusal.
func newReplacingOwner(t *testing.T, refusal error) (*shaperPlugin, *replacingBackend) {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	t.Cleanup(traffic.ResetBackendsForTest())
	backend := &replacingBackend{
		mockBackend: &mockBackend{applied: map[string]traffic.InterfaceQoS{}},
		refused:     40_000_000, err: refusal,
	}
	if err := traffic.RegisterBackend(refusedRateBackend, func() (traffic.Backend, error) { return backend, nil }); err != nil {
		t.Fatal(err)
	}
	if err := traffic.LoadBackend(refusedRateBackend); err != nil {
		t.Fatal(err)
	}
	owner := &shaperPlugin{}
	owner.cfgPtr.Store(&shaperConfig{QdiscType: traffic.QdiscTBF, DefaultRate: 10_000_000, UploadRate: 5_000_000})
	return owner, backend
}

// mustWarnWhy answers the not-applied warning of the session, which MUST say why.
func mustWarnWhy(t *testing.T, why string) *report.Issue {
	t.Helper()
	issue, found := shaperWarning(codeShaperNotApplied, doctorTestSubscriber)
	if !found {
		t.Fatalf("no %s warning after a refused rate change", codeShaperNotApplied)
	}
	if !strings.Contains(issue.Message, why) {
		t.Fatalf("the warning says %q, want %q", issue.Message, why)
	}
	return issue
}

// VALIDATES: a refused rate change puts the previous rate back, which the backend
// removed before it refused the new one, and the warning says so.
// PREVENTS: a session with no limit whose warning says that it keeps its rate.
func TestShaperRefusedRateChangePutsThePreviousRateBack(t *testing.T) {
	owner, backend := newReplacingOwner(t, errRefusedRate)
	doctorSessionUp(owner, doctorTestSubscriber)

	doctorRateChange(owner)

	mustLimit(t, backend.mockBackend, doctorTestInterface, 10_000_000, 5_000_000)
	mustWarnWhy(t, notAppliedRateWhy)
	if rows, raw := showShaperRows(t, owner); len(rows) != 1 {
		t.Fatalf("show l2tp shaper = %s, want the session at its previous rate", raw)
	}
}

// VALIDATES: when the previous rate cannot be put back either, the warning says that
// the session has no limit, and `show l2tp shaper` does not list it.
// PREVENTS: a listed rate that nothing enforces.
func TestShaperRefusedRateChangeThatLosesThePreviousRateSaysSo(t *testing.T) {
	owner, backend := newReplacingOwner(t, errRefusedRate)
	doctorSessionUp(owner, doctorTestSubscriber)
	backend.refusesAll = true

	doctorRateChange(owner)

	mustWarnWhy(t, notAppliedOwedWhy)
	if rows, raw := showShaperRows(t, owner); len(rows) != 0 {
		t.Fatalf("show l2tp shaper lists a session with no limit: %s", raw)
	}
}

// VALIDATES: for an interface whose qdisc Ze could not put back, the warning and the
// answer of a rate transaction name the command that repairs it, and no commit.
// PREVENTS: an operator who commits again, which applies no limit of a session.
func TestShaperRefusedInterfaceNamesItsRepairAndNoCommit(t *testing.T) {
	owner, _ := newReplacingOwner(t, &traffic.RefusedInterfaceError{
		Interface: doctorTestInterface, Fix: refusedRootFix, Cause: errRefusedRate,
	})
	doctorSessionUp(owner, doctorTestSubscriber)

	doctorRateChange(owner)

	issue := mustWarnWhy(t, notAppliedRateWhy)
	if issue.Fix != refusedRootFix {
		t.Errorf("the fix is %q, want %q", issue.Fix, refusedRootFix)
	}
	if got := issue.Detail[findingDetailError]; got != errRefusedRate.Error() {
		t.Errorf("the cause is %q, want %q", got, errRefusedRate)
	}

	token, err := shaperRateCommand(t, owner, rateRequest{Operation: "prepare", SubscriberID: doctorTestSubscriber,
		Interface: doctorTestInterface, DownloadRate: 40_000_000})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	_, err = owner.executeRate([]string{"transaction", `{"operation":"apply","token":"` + token + `"}`}, "192.0.2.1")
	if err == nil {
		t.Fatal("apply succeeded on an interface the backend refuses")
	}
	if !strings.HasSuffix(err.Error(), refusedRootFix) {
		t.Errorf("the answer %q does not end with the repair", err)
	}
	if strings.Contains(err.Error(), "commit") {
		t.Errorf("the answer %q asks for a commit", err)
	}
}

// VALIDATES: a CoA rate that the backend refuses, with an earlier rate that it refuses
// too, ends the transaction: the session has its not-applied warning and no row, another
// subscriber can change its rate, and the next backend load applies the earlier rate.
// PREVENTS: a listed rate that nothing enforces, and a CoA-NAK for every other subscriber.
func TestShaperRefusedCoAThatLosesThePreviousRateEnds(t *testing.T) {
	owner, backend := newReplacingOwner(t, errRefusedRate)
	doctorSessionUp(owner, doctorTestSubscriber)
	otherSessionUp(owner)
	token, err := shaperRateCommand(t, owner, rateRequest{Operation: "prepare", SubscriberID: doctorTestSubscriber,
		Interface: doctorTestInterface, DownloadRate: 40_000_000})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	backend.refusesAll = true
	if _, err := shaperRateCommand(t, owner, rateRequest{Operation: "apply", Token: token}); err == nil {
		t.Fatal("apply succeeded on a backend that refuses every rate")
	}
	backend.refusesAll = false

	mustWarnWhy(t, notAppliedOwedWhy)
	rows, raw := showShaperRows(t, owner)
	if len(rows) != 1 {
		t.Fatalf("show l2tp shaper = %s, want only %s", raw, ownedOtherSubscriber)
	}
	if rows[0].SubscriberID != ownedOtherSubscriber {
		t.Fatalf("show l2tp shaper = %s, want only %s", raw, ownedOtherSubscriber)
	}
	if _, err := shaperRateCommand(t, owner, rateRequest{Operation: "prepare", SubscriberID: ownedOtherSubscriber,
		Interface: ownedOtherInterface, DownloadRate: 48_000_000}); err != nil {
		t.Fatalf("prepare for another subscriber: %v", err)
	}

	owner.applyOwnedRates()
	mustLimit(t, backend.mockBackend, doctorTestInterface, 10_000_000, 5_000_000)
	mustWarn(t, false)
}

// VALIDATES: the not-restored warning carries the command that the backend names.
// PREVENTS: an operator who is sent to `ze show warnings`, which shows that same warning.
func TestShaperNotRestoredWarningNamesTheRepair(t *testing.T) {
	owner, backend := newReplacingOwner(t, errRefusedRate)
	backend.restoreErr = &traffic.ShapedInterfaceError{
		Device: doctorTestInterface, Fix: refusedRootFix, Cause: errRefusedRate,
	}
	doctorSessionUp(owner, doctorTestSubscriber)

	doctorSessionDown(owner, doctorTestSubscriber)

	issue, found := shaperWarning(codeShaperNotRestored, doctorTestInterface)
	if !found {
		t.Fatalf("no %s warning after a refused restore", codeShaperNotRestored)
	}
	if issue.Fix != refusedRootFix {
		t.Errorf("the fix is %q, want %q", issue.Fix, refusedRootFix)
	}
	if got := issue.Detail[findingDetailError]; got != errRefusedRate.Error() {
		t.Errorf("the cause is %q, want %q", got, errRefusedRate)
	}
}

// VALIDATES: a rate change keeps the queueing discipline of the session after a commit
// changed or deleted the configured one.
// PREVENTS: a live session that a rate change moves to the settings of new sessions.
func TestShaperRateChangeKeepsTheQdiscOfTheSession(t *testing.T) {
	for name, committed := range map[string]*shaperConfig{
		"changed": {QdiscType: traffic.QdiscTBF, DefaultRate: 10_000_000},
		"deleted": nil,
	} {
		t.Run(name, func(t *testing.T) {
			owner, backend := newDoctorOwner(t)
			owner.cfgPtr.Store(&shaperConfig{QdiscType: traffic.QdiscHTB, DefaultRate: 10_000_000})
			doctorSessionUp(owner, doctorTestSubscriber)
			owner.useConfig(committed)

			doctorRateChange(owner)

			qos, found := backend.getApplied(doctorTestInterface)
			if !found {
				t.Fatalf("the backend holds no limit on %s", doctorTestInterface)
			}
			if qos.Qdisc.Type != traffic.QdiscHTB {
				t.Fatalf("the session has a %s qdisc, want %s", qos.Qdisc.Type, traffic.QdiscHTB)
			}
			if got := qos.Qdisc.Classes[0].Rate; got != 40_000_000 {
				t.Fatalf("the download rate is %d, want 40000000", got)
			}
		})
	}
}
