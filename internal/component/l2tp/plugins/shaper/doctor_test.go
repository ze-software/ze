package l2tpshaper

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/report"
)

const (
	doctorTestSubscriber = "l2tp-1-100"
	doctorTestInterface  = "ppp0"
	doctorApplyRefusal   = "test backend refused the apply"
)

// doctorBackend refuses Apply or RestoreOriginal on demand, so a test can make
// the traffic backend fail the step it asks about.
type doctorBackend struct {
	*mockBackend
	failApply   atomic.Bool
	failRestore atomic.Bool
}

func (b *doctorBackend) Apply(ctx context.Context, desired map[string]traffic.InterfaceQoS) error {
	if b.failApply.Load() {
		return errors.New(doctorApplyRefusal)
	}
	return b.mockBackend.Apply(ctx, desired)
}

func (b *doctorBackend) RestoreOriginal(_ context.Context, _ string) error {
	if b.failRestore.Load() {
		return errors.New("test backend refused the restore")
	}
	return nil
}

var (
	doctorBackendRegistration sync.Once
	doctorBackendCurrent      atomic.Pointer[doctorBackend]
)

// newDoctorOwner answers a configured shaper over a doctorBackend, with an
// empty report bus for the test.
func newDoctorOwner(t *testing.T) (*shaperPlugin, *doctorBackend) {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	backend := &doctorBackend{mockBackend: &mockBackend{applied: map[string]traffic.InterfaceQoS{}}}
	doctorBackendCurrent.Store(backend)
	doctorBackendRegistration.Do(func() {
		if err := traffic.RegisterBackend("test-shaper-doctor", func() (traffic.Backend, error) {
			return doctorBackendCurrent.Load(), nil
		}); err != nil {
			t.Fatal(err)
		}
	})
	if err := traffic.LoadBackend("test-shaper-doctor"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = traffic.CloseBackend() })
	owner := &shaperPlugin{}
	owner.cfgPtr.Store(&shaperConfig{QdiscType: traffic.QdiscTBF, DefaultRate: 10_000_000, UploadRate: 5_000_000})
	return owner, backend
}

func doctorSessionUp(owner *shaperPlugin, subscriberID string) {
	owner.onSessionUp(l2tpSessionUp(l2tpevents.SessionUpPayload{
		SubscriberID: subscriberID, TunnelID: 1, SessionID: 100, Interface: doctorTestInterface,
	}))
}

func doctorSessionDown(owner *shaperPlugin, subscriberID string) {
	owner.onSessionDown(l2tpSessionDown(l2tpevents.SessionDownPayload{
		SubscriberID: subscriberID, TunnelID: 1, SessionID: 100,
	}))
}

func doctorRateChange(owner *shaperPlugin) {
	owner.onSessionRateChange(&subevents.SessionRateChangePayload{
		SessionID: doctorTestSubscriber, DownloadRate: 40_000_000, UploadRate: 8_000_000,
	})
}

// shaperWarning answers this plugin's active warning under code for subject.
func shaperWarning(code, subject string) (*report.Issue, bool) {
	warnings := report.Warnings()
	for i := range warnings {
		issue := &warnings[i]
		if issue.Source == Name && issue.Code == code && issue.Subject == subject {
			return issue, true
		}
	}
	return nil, false
}

// VALIDATES: a session-up whose shaping the backend refused raises the
// not-applied warning for that subscriber, naming the interface and the fix.
// PREVENTS: an unshaped subscriber that only a log line ever mentioned.
func TestShaperRefusedSessionUpRaisesNotApplied(t *testing.T) {
	owner, backend := newDoctorOwner(t)
	backend.failApply.Store(true)

	doctorSessionUp(owner, doctorTestSubscriber)

	issue, found := shaperWarning(codeShaperNotApplied, doctorTestSubscriber)
	if !found {
		t.Fatalf("no %s warning for %s; warnings: %+v", codeShaperNotApplied, doctorTestSubscriber, report.Warnings())
	}
	if issue.Fix != shaperNotAppliedFix {
		t.Errorf("fix = %q, want %q", issue.Fix, shaperNotAppliedFix)
	}
	if issue.Detail["interface"] != doctorTestInterface {
		t.Errorf("interface detail = %v, want %q", issue.Detail["interface"], doctorTestInterface)
	}
	if issue.Detail[findingDetailError] != doctorApplyRefusal {
		t.Errorf("cause detail = %v, want %q", issue.Detail[findingDetailError], doctorApplyRefusal)
	}
}

// VALIDATES: the session-down of a session whose session-up apply failed
// clears its not-applied warning, although the shaper never stored it.
// PREVENTS: a warning that outlives its session and never clears.
func TestShaperSessionDownClearsNotAppliedOfUnshapedSession(t *testing.T) {
	owner, backend := newDoctorOwner(t)
	backend.failApply.Store(true)
	doctorSessionUp(owner, doctorTestSubscriber)

	doctorSessionDown(owner, doctorTestSubscriber)

	if _, found := shaperWarning(codeShaperNotApplied, doctorTestSubscriber); found {
		t.Fatalf("%s warning still active after session-down", codeShaperNotApplied)
	}
}

// VALIDATES: a rate change the backend refused raises the not-applied warning
// for the shaped session.
// PREVENTS: a session silently left at its previous rate.
func TestShaperRefusedRateChangeRaisesNotApplied(t *testing.T) {
	owner, backend := newDoctorOwner(t)
	doctorSessionUp(owner, doctorTestSubscriber)
	backend.failApply.Store(true)

	doctorRateChange(owner)

	if _, found := shaperWarning(codeShaperNotApplied, doctorTestSubscriber); !found {
		t.Fatalf("no %s warning after a refused rate change", codeShaperNotApplied)
	}
}

// VALIDATES: a later rate change the backend accepts clears the session's
// not-applied warning.
// PREVENTS: a warning that stays raised after the session runs at its rate.
func TestShaperAppliedRateChangeClearsNotApplied(t *testing.T) {
	owner, backend := newDoctorOwner(t)
	doctorSessionUp(owner, doctorTestSubscriber)
	backend.failApply.Store(true)
	doctorRateChange(owner)
	backend.failApply.Store(false)

	doctorRateChange(owner)

	if _, found := shaperWarning(codeShaperNotApplied, doctorTestSubscriber); found {
		t.Fatalf("%s warning still active after an applied rate change", codeShaperNotApplied)
	}
}

// VALIDATES: a CoA rate the transaction command applied clears the session's
// not-applied warning.
// PREVENTS: a warning that a confirmed RADIUS rate never settles.
func TestShaperConfirmedCoARateClearsNotApplied(t *testing.T) {
	owner, backend := newDoctorOwner(t)
	doctorSessionUp(owner, doctorTestSubscriber)
	backend.failApply.Store(true)
	doctorRateChange(owner)
	backend.failApply.Store(false)

	prepare, err := json.Marshal(rateRequest{Operation: "prepare", SubscriberID: doctorTestSubscriber,
		TunnelID: 1, SessionID: 100, Interface: doctorTestInterface, DownloadRate: 48_000_000})
	if err != nil {
		t.Fatal(err)
	}
	answer, err := owner.executeRate([]string{"transaction", string(prepare)}, "192.0.2.1")
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	token, isMap := answer.(map[string]string)
	if !isMap {
		t.Fatalf("prepare answer = %T, want map[string]string", answer)
	}
	apply, err := json.Marshal(rateRequest{Operation: "apply", Token: token[rateAnswerTokenKey]})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.executeRate([]string{"transaction", string(apply)}, "192.0.2.1"); err != nil {
		t.Fatalf("apply: %v", err)
	}

	if _, found := shaperWarning(codeShaperNotApplied, doctorTestSubscriber); found {
		t.Fatalf("%s warning still active after the CoA rate was applied", codeShaperNotApplied)
	}
}

// VALIDATES: a session-down whose restore the backend refused raises the
// not-restored warning for the interface.
// PREVENTS: the next subscriber on the reused pppN silently limited to the
// departed subscriber's rate.
func TestShaperRefusedRestoreRaisesNotRestored(t *testing.T) {
	owner, backend := newDoctorOwner(t)
	doctorSessionUp(owner, doctorTestSubscriber)
	backend.failRestore.Store(true)

	doctorSessionDown(owner, doctorTestSubscriber)

	issue, found := shaperWarning(codeShaperNotRestored, doctorTestInterface)
	if !found {
		t.Fatalf("no %s warning for %s after a refused restore", codeShaperNotRestored, doctorTestInterface)
	}
	if issue.Detail["subscriber"] != doctorTestSubscriber {
		t.Errorf("subscriber detail = %v, want %q", issue.Detail["subscriber"], doctorTestSubscriber)
	}
}

// VALIDATES: shaping the interface again for a new session clears its
// not-restored warning.
// PREVENTS: a warning about an interface the shaper has since reprogrammed.
func TestShaperProgrammedInterfaceClearsNotRestored(t *testing.T) {
	owner, backend := newDoctorOwner(t)
	doctorSessionUp(owner, doctorTestSubscriber)
	backend.failRestore.Store(true)
	doctorSessionDown(owner, doctorTestSubscriber)

	doctorSessionUp(owner, "l2tp-1-101")

	if _, found := shaperWarning(codeShaperNotRestored, doctorTestInterface); found {
		t.Fatalf("%s warning still active after %s was shaped again", codeShaperNotRestored, doctorTestInterface)
	}
}

// VALIDATES: a rate change for a session the shaper no longer holds raises no
// warning: the CoA listener emits it only after the shaper confirmed the rate,
// so a miss is a session that ended since.
// PREVENTS: a warning about a session that is gone.
func TestShaperRateChangeForEndedSessionRaisesNothing(t *testing.T) {
	owner, _ := newDoctorOwner(t)

	doctorRateChange(owner)

	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Source == Name {
			t.Fatalf("unexpected warning %+v", warnings[i])
		}
	}
}

// VALIDATES: the l2tp-shaper-apply runtime check answers a retained warning
// as a finding with its code, cause and fix.
// PREVENTS: a warning ze show doctor never reports for a forked shaper.
func TestShaperDoctorCheckAnswersRetainedWarning(t *testing.T) {
	owner, backend := newDoctorOwner(t)
	backend.failApply.Store(true)
	doctorSessionUp(owner, doctorTestSubscriber)

	findings, err := checkShaperHealth(shaperHealthCheckName)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 {
		t.Fatalf("findings = %+v, want one", findings)
	}
	finding := findings[0]
	if finding.Code != codeShaperNotApplied {
		t.Errorf("code = %q, want %q", finding.Code, codeShaperNotApplied)
	}
	if finding.Fix != shaperNotAppliedFix {
		t.Errorf("fix = %q, want %q", finding.Fix, shaperNotAppliedFix)
	}
	if !strings.Contains(finding.Message, doctorApplyRefusal) {
		t.Errorf("message %q does not carry the cause %q", finding.Message, doctorApplyRefusal)
	}
}

// VALIDATES: the declaration names the check the callback answers, and both
// codes the shaper raises.
// PREVENTS: a declared check whose callback refuses it, or a raised code no
// check declares.
func TestShaperDoctorCheckDeclaresItsCodes(t *testing.T) {
	decl := shaperHealthDeclaration()
	if _, err := checkShaperHealth(decl.Name); err != nil {
		t.Fatalf("callback refuses the declared check %q: %v", decl.Name, err)
	}
	want := map[string]bool{codeShaperNotApplied: true, codeShaperNotRestored: true}
	if len(decl.Codes) != len(want) {
		t.Fatalf("codes = %v, want %v", decl.Codes, want)
	}
	for _, code := range decl.Codes {
		if !want[code] {
			t.Errorf("unexpected code %q", code)
		}
	}
}
