// Design: docs/architecture/container/runtime.md -- the doctor codes the container plugin owns

package container

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestContainerDiagnosticCodesRegisterFromThePlugin proves every code of the
// plugin's problem-class table resolves in the code registry once the plugin
// is linked, with a title and an explanation, and that each carries the
// prefix every container code shares.
//
// Method: the plugin's init() ran when this package was loaded, so the test
// looks each code up in the registry the doctor reads.
//
// MUTATION: remove the registerContainerDiagnosticCodes call from
// registerContainer. Every lookup then answers nil.
func TestContainerDiagnosticCodesRegisterFromThePlugin(t *testing.T) {
	owned := []string{
		codeNotPrivileged,
		codeCgroupUnavailable,
		codeSealCopiesBinary,
		codeOutOfMemory,
		codeProcessLimit,
		codeStopKilled,
		codeCleanupIncomplete,
		codeFailed,
		codeStopped,
		codeImageAbsent,
		codeRestarting,
		codeStoreOrphan,
		codeSessionProcessSurvived,
		codeTerminalRefused,
		codeUnhealthy,
		codeKernelCPULimitUnavailable,
		codeKernelCPULimitUnknown,
	}
	if len(containerDiagnosticCodes) != len(owned) {
		t.Fatalf("the code table holds %d codes, want the %d of the problem-class table", len(containerDiagnosticCodes), len(owned))
	}
	for _, code := range owned {
		meta := diagnostic.Lookup(code)
		if meta == nil {
			t.Errorf("code %s is not in the code registry", code)
			continue
		}
		if !strings.HasPrefix(meta.Code, "doctor-container-") {
			t.Errorf("code %s does not start with doctor-container-", meta.Code)
		}
		if meta.Title == "" {
			t.Errorf("code %s has no title", code)
		}
		if meta.Description == "" {
			t.Errorf("code %s has no explanation", code)
		}
	}
}

// TestContainerDoctorChecksAnswerThroughTheCallback proves the wiring of the
// runtime doctor checks: each is declared in the Stage 1 registration the
// engine entry sends, at the runtime phase, under one registered code, and
// the function the doctor callback is bound to answers it from the
// supervisor's records with a finding that names the container and its fix.
//
// Method: engineRegistration, the value runContainerEngine passes to p.Run,
// and supervisor.answerDoctorCheck, the function it hands p.OnDoctorCheck.
// One problem of each kind is recorded for one of two containers.
//
// MUTATION: drop DoctorChecks from engineRegistration and no check is
// declared; make answerDoctorCheck answer nil findings and no recorded
// problem is reported.
func TestContainerDoctorChecksAnswerThroughTheCallback(t *testing.T) {
	declared := map[string]rpc.DoctorCheckDecl{}
	for _, decl := range engineRegistration().DoctorChecks {
		declared[decl.Name] = decl
	}
	// The image store's checks and spanning checks are declared beside these.
	wantCount := len(runtimeDoctorChecks) + len(storeDoctorChecks) + len(spanningDoctorChecks)
	if len(declared) != wantCount {
		t.Fatalf("the Stage 1 registration declares %d doctor checks, want %d (%d runtime, %d store, %d spanning)",
			len(declared), wantCount, len(runtimeDoctorChecks), len(storeDoctorChecks), len(spanningDoctorChecks))
	}

	sup := newSupervisor(slogutil.DiscardLogger(), nil, nil, nil)
	both := configOf(instanceConfig{name: "db", enabled: true}, instanceConfig{name: "web", enabled: true})
	if err := sup.install(both); err != nil {
		t.Fatalf("install failed: %v", err)
	}

	wantFix := map[problemKind]string{
		problemOutOfMemory:       "set container instance web memory MEBIBYTES",
		problemProcessLimit:      "set container instance web process-limit COUNT",
		problemStopKilled:        "set container instance web stop-timeout SECONDS",
		problemCleanupIncomplete: "ze request container restart name web",
		problemFailed:            "ze request container restart name web",
		problemStopped:           "ze request container restart name web",
	}
	if len(wantFix) != len(runtimeDoctorChecks) {
		t.Fatalf("the test names %d fixes for %d runtime checks", len(wantFix), len(runtimeDoctorChecks))
	}
	// A container that runs, or ran, is a warning; one the config enables
	// and that does not run is an error.
	wantSeverity := map[problemKind]string{
		problemOutOfMemory:       severityWarning,
		problemProcessLimit:      severityWarning,
		problemStopKilled:        severityWarning,
		problemCleanupIncomplete: severityWarning,
		problemFailed:            severityError,
		problemStopped:           severityWarning,
	}
	if len(wantSeverity) != len(runtimeDoctorChecks) {
		t.Fatalf("the test names %d severities for %d runtime checks", len(wantSeverity), len(runtimeDoctorChecks))
	}

	for i := range runtimeDoctorChecks {
		check := runtimeDoctorChecks[i]
		name := check.decl.Name

		decl, isDeclared := declared[name]
		if !isDeclared {
			t.Fatalf("check %s is not declared in the Stage 1 registration", name)
		}
		if decl.Phase != rpc.DoctorPhaseRuntime {
			t.Errorf("check %s is declared at phase %s, want %s", name, decl.Phase, rpc.DoctorPhaseRuntime)
		}
		if len(decl.Codes) != 1 {
			t.Fatalf("check %s declares codes %v, want one", name, decl.Codes)
		}
		code := decl.Codes[0]
		if diagnostic.Lookup(code) == nil {
			t.Errorf("check %s declares code %s, which is not in the code registry", name, code)
		}

		healthy, err := sup.answerDoctorCheck(name)
		if err != nil {
			t.Fatalf("check %s refused with no problem recorded: %v", name, err)
		}
		if len(healthy) != 0 {
			t.Fatalf("check %s answered %v with no problem recorded, want no finding", name, healthy)
		}

		if err := sup.recordProblem("web", check.kind); err != nil {
			t.Fatalf("recording a problem for a configured container failed: %v", err)
		}
		findings, err := sup.answerDoctorCheck(name)
		if err != nil {
			t.Fatalf("check %s refused: %v", name, err)
		}
		if len(findings) != 1 {
			t.Fatalf("check %s answered %d findings for one recorded problem: %v", name, len(findings), findings)
		}
		finding := findings[0]
		if finding.Code != code {
			t.Errorf("check %s answered code %s, want %s", name, finding.Code, code)
		}
		if finding.Severity != wantSeverity[check.kind] {
			t.Errorf("check %s answered severity %q, want %q", name, finding.Severity, wantSeverity[check.kind])
		}
		if !strings.HasPrefix(finding.Message, "container web ") {
			t.Errorf("check %s answered message %q, which does not open with the container's name", name, finding.Message)
		}
		if finding.Fix != wantFix[check.kind] {
			t.Errorf("check %s answered fix %q, want %q", name, finding.Fix, wantFix[check.kind])
		}
	}

	// Each check reports its own kind only: every kind is recorded for web
	// now, and each check still answers one finding.
	for i := range runtimeDoctorChecks {
		name := runtimeDoctorChecks[i].decl.Name
		findings, err := sup.answerDoctorCheck(name)
		if err != nil {
			t.Fatalf("check %s refused: %v", name, err)
		}
		if len(findings) != 1 {
			t.Errorf("check %s answered %d findings with one problem of each kind recorded, want 1", name, len(findings))
		}
	}

	if _, err := sup.answerDoctorCheck("container-undeclared"); err == nil {
		t.Error("a check name the plugin did not declare was answered, want a refusal")
	}
	if err := sup.recordProblem("absent", problemOutOfMemory); err == nil {
		t.Error("a problem was recorded for a container the config does not hold, want a refusal")
	}

	// A container that leaves the config takes its records with it.
	if err := sup.install(configOf(instanceConfig{name: "db", enabled: true})); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	for i := range runtimeDoctorChecks {
		name := runtimeDoctorChecks[i].decl.Name
		findings, err := sup.answerDoctorCheck(name)
		if err != nil {
			t.Fatalf("check %s refused: %v", name, err)
		}
		if len(findings) != 0 {
			t.Errorf("check %s still answers %v after its container left the config", name, findings)
		}
	}
}

// refusingLibrary is a runtime library that refuses every create with
// refusal while it is set, and creates through fakeLibrary once it is nil.
type refusingLibrary struct {
	mu      sync.Mutex
	refusal error
	fake    *fakeLibrary
}

func (l *refusingLibrary) setRefusal(refusal error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refusal = refusal
}

func (l *refusingLibrary) sweep() []leftover { return l.fake.sweep() }

func (l *refusingLibrary) create(ctx context.Context, request *startRequest) (createdContainer, error) {
	l.mu.Lock()
	refusal := l.refusal
	l.mu.Unlock()
	if refusal != nil {
		return nil, refusal
	}
	return l.fake.create(ctx, request)
}

// TestFailedStartIsReportedWhileTheContainerIsFailed proves the failed
// record: a start that fails logs its Warn line under the failed code, and
// the container-failed check reports the container, as an error, with the
// step that failed, its cause and the refusal's own fix, for exactly as long
// as the container holds the failed state. A later start that runs, a config
// that disables the container and a config that removes it each clear it.
//
// Method: the worker's own step, converge, drives the start, over a library
// that refuses the create while the test sets a refusal.
//
// MUTATION: drop the record from setFailed and the check answers no
// finding; drop its removal from setState and the finding outlives the
// running start; drop the kind test from install and it outlives the
// disable.
func TestFailedStartIsReportedWhileTheContainerIsFailed(t *testing.T) {
	const check = "container-failed"
	ctx := context.Background()
	refusal := opererr.Wrap(errors.New("clone3: operation not permitted"),
		"container web: its init did not start",
		"the kernel refused the new namespaces",
		"ze show doctor",
	)
	library := &refusingLibrary{refusal: refusal, fake: &fakeLibrary{events: &eventLog{}, initProcess: 4242}}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	var logged bytes.Buffer
	sup := newSupervisor(slog.New(slog.NewTextHandler(&logged, nil)), library, storeFactoryOf(store), nil)
	both := configOf(instanceConfig{name: "db", enabled: true}, instanceConfig{name: "web", enabled: true})
	if err := sup.install(both); err != nil {
		t.Fatalf("install failed: %v", err)
	}

	failUntilLimit := func(name string) {
		for attempt := range failedStartLimit {
			sup.mu.Lock()
			if m := sup.meta[name]; m != nil && m.retryTimer != nil {
				m.retryTimer.Stop()
				m.retryTimer = nil
			}
			sup.mu.Unlock()
			sup.converge(name)
			if attempt == 0 && name == "web" {
				if state, known := sup.state(name); !known || state != StateRestarting {
					t.Fatalf("the container holds state %s (known=%v) after the 1st refused create, want %s", state, known, StateRestarting)
				}
			}
		}
	}
	failUntilLimit("web")

	if !strings.Contains(logged.String(), "code="+codeFailed) {
		t.Errorf("the start failure logged %q, want its line under code=%s", logged.String(), codeFailed)
	}
	if state, known := sup.state("web"); !known || state != StateFailed {
		t.Fatalf("the container holds state %s (known=%v) after %d refused creates, want %s", state, known, failedStartLimit, StateFailed)
	}
	findings, err := sup.answerDoctorCheck(check)
	if err != nil {
		t.Fatalf("check %s refused: %v", check, err)
	}
	if len(findings) != 1 {
		t.Fatalf("check %s answered %d findings for one failed container: %v", check, len(findings), findings)
	}
	finding := findings[0]
	if finding.Code != codeFailed {
		t.Errorf("the finding has code %s, want %s", finding.Code, codeFailed)
	}
	if finding.Severity != severityError {
		t.Errorf("the finding has severity %s, want %s", finding.Severity, severityError)
	}
	for _, part := range []string{"container web cannot run", refusal.Problem(), refusal.Why(), "clone3: operation not permitted"} {
		if !strings.Contains(finding.Message, part) {
			t.Errorf("the finding %q does not name %q", finding.Message, part)
		}
	}
	if finding.Fix != refusal.Fix() {
		t.Errorf("the finding's fix is %q, want the refusal's own %q", finding.Fix, refusal.Fix())
	}

	library.setRefusal(nil)
	sup.converge("web")

	if state, _ := sup.state("web"); state != StateRunning {
		t.Fatalf("the container holds state %s after a start that ran, want %s", state, StateRunning)
	}
	if findings, _ := sup.answerDoctorCheck(check); len(findings) != 0 {
		t.Errorf("check %s still answers %v after a start that ran", check, findings)
	}
	if err := sup.stop(ctx, "web"); err != nil {
		t.Fatalf("the stop failed: %v", err)
	}

	library.setRefusal(refusal)
	failUntilLimit("db")
	dbFindings, _ := sup.answerDoctorCheck(check)
	if len(dbFindings) != 1 {
		t.Fatalf("check %s answered %v after db failed, want one finding", check, dbFindings)
	}
	if !strings.HasPrefix(dbFindings[0].Message, "container db ") {
		t.Errorf("check %s answered %q after db failed, want db's finding", check, dbFindings[0].Message)
	}
	disabled := configOf(instanceConfig{name: "db", enabled: false}, instanceConfig{name: "web", enabled: true})
	if err := sup.install(disabled); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	if findings, _ := sup.answerDoctorCheck(check); len(findings) != 0 {
		t.Errorf("check %s still answers %v after the config disabled the container", check, findings)
	}

	if err := sup.install(both); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	failUntilLimit("db")
	if findings, _ := sup.answerDoctorCheck(check); len(findings) != 1 {
		t.Fatalf("check %s answered %v after db failed again, want one finding", check, findings)
	}
	if err := sup.install(configOf(instanceConfig{name: "web", enabled: true})); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	if findings, _ := sup.answerDoctorCheck(check); len(findings) != 0 {
		t.Errorf("check %s still answers %v after the container left the config", check, findings)
	}
}

// TestFailureDetailFindsTheRefusalOrQuotesTheError proves the detail of a
// failed start reads the operator error through a join, as the library's
// create answers it, and that an error that is none is quoted whole with the
// restart command as its fix rather than answered empty.
func TestFailureDetailFindsTheRefusalOrQuotesTheError(t *testing.T) {
	refusal := opererr.New("container web: the runtime library refused its description", "the description is wrong", "ze show doctor")
	joined := errors.Join(refusal, errors.New("the root mount could not be removed"))

	detail := failureDetail("web", joined)

	if detail.cause != refusal.Problem()+"; "+refusal.Why() {
		t.Errorf("the cause is %q, want the refusal's problem and why", detail.cause)
	}
	if detail.fix != refusal.Fix() {
		t.Errorf("the fix is %q, want the refusal's %q", detail.fix, refusal.Fix())
	}

	plain := failureDetail("web", errors.New("an answer of no known form"))

	if plain.cause != "an answer of no known form" {
		t.Errorf("the cause of a plain error is %q, want the error's whole text", plain.cause)
	}
	if plain.fix != "ze request container restart name web" {
		t.Errorf("the fix of a plain error is %q, want the restart command", plain.fix)
	}
}

// TestHostCodesAreMarkedAsHostVerdicts proves the three codes that judge the
// host, never the configuration, say so: a tool that validates a config
// written for another machine reads the mark to tell the two apart.
func TestHostCodesAreMarkedAsHostVerdicts(t *testing.T) {
	host := map[string]bool{
		codeNotPrivileged:     true,
		codeCgroupUnavailable: true,
		codeSealCopiesBinary:  true,
	}
	for _, meta := range containerDiagnosticCodes {
		if meta.HostVerdict != host[meta.Code] {
			t.Errorf("code %s has HostVerdict %v, want %v", meta.Code, meta.HostVerdict, host[meta.Code])
		}
	}
}

// fakeIssueReporter records RaiseIssue and ClearIssue calls made by supervisor.
type fakeIssueReporter struct {
	mu      sync.Mutex
	raised  []sdk.Issue
	cleared []issueKey
}

func (f *fakeIssueReporter) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.raised = append(f.raised, issue)
	return nil
}

func (f *fakeIssueReporter) ClearIssue(_ context.Context, code, subject string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cleared = append(f.cleared, issueKey{code: code, subject: subject})
	return nil
}

func (f *fakeIssueReporter) raisedCodes() []issueKey {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]issueKey, 0, len(f.raised))
	for _, iss := range f.raised {
		out = append(out, issueKey{code: iss.Code, subject: iss.Subject})
	}
	return out
}

func (f *fakeIssueReporter) clearedCodes() []issueKey {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.cleared)
}

// orphanFakeStore implements Store and ImageOperations for orphan doctor tests.
type orphanFakeStore struct {
	mu        sync.Mutex
	totals    StoreTotals
	totalsErr error
	volumes   []VolumeRow
	volErr    error
}

func (f *orphanFakeStore) Resolve(context.Context, ResolveRequest) (Resolution, error) {
	return nil, errors.New("orphanFakeStore resolves nothing")
}
func (f *orphanFakeStore) Hold(string, Ready) func() { return func() {} }
func (f *orphanFakeStore) FetchImage(context.Context, string) (FetchAnswer, error) {
	return FetchAnswer{}, errors.New("unused")
}
func (f *orphanFakeStore) ListImages(context.Context) ([]ImageRow, error) { return nil, nil }
func (f *orphanFakeStore) StoreTotals(context.Context) (StoreTotals, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.totals, f.totalsErr
}
func (f *orphanFakeStore) ListVolumes(context.Context) ([]VolumeRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.volumes), f.volErr
}
func (f *orphanFakeStore) UpdateImage(context.Context, string) (UpdateAnswer, error) {
	return UpdateAnswer{}, errors.New("unused")
}
func (f *orphanFakeStore) RollbackImage(context.Context, string) (RollbackAnswer, error) {
	return RollbackAnswer{}, errors.New("unused")
}
func (f *orphanFakeStore) DeleteImage(context.Context, string) (DeleteAnswer, error) {
	return DeleteAnswer{}, errors.New("unused")
}
func (f *orphanFakeStore) DeleteAllImages(context.Context) (DeleteAnswer, error) {
	return DeleteAnswer{}, errors.New("unused")
}
func (f *orphanFakeStore) DeleteVolume(context.Context, string, string) (VolumeDeleteAnswer, error) {
	return VolumeDeleteAnswer{}, errors.New("unused")
}
func (f *orphanFakeStore) ClearLayer(context.Context, string) (ClearAnswer, error) {
	return ClearAnswer{}, errors.New("unused")
}

// TestDoctorImageAbsentNamesTheFetchCommand validates table D-1 row 1: a
// waiting-image container reports doctor-container-image-absent as a warning
// naming the image reference and the fetch command fix, logs at Warn, raises on
// the report bus, and clears once the container starts running.
func TestDoctorImageAbsentNamesTheFetchCommand(t *testing.T) {
	const ref = "docker.io/library/redis:7"
	var logged bytes.Buffer
	reporter := &fakeIssueReporter{}
	store := &fakeStore{}
	store.setAnswer(Absent{Reference: ref, Reason: AbsentNeverFetched})
	lib := &fakeLibrary{events: &eventLog{}, initProcess: 5151}
	sup := newSupervisor(slog.New(slog.NewTextHandler(&logged, nil)), lib, storeFactoryOf(store), nil)
	sup.reportEngine = reporter
	sup.started = true
	t.Cleanup(sup.close)

	if err := sup.install(configOf(instanceConfig{name: "cache", image: "redis:7", enabled: true})); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	ctx := context.Background()
	state, err := sup.start(ctx, "cache")
	if err != nil {
		t.Fatalf("start returned error for absent image: %v", err)
	}
	if state != StateWaitingImage {
		t.Fatalf("state = %s, want %s", state, StateWaitingImage)
	}

	findings, err := sup.answerDoctorCheck("container-image-absent")
	if err != nil {
		t.Fatalf("answerDoctorCheck failed: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings %+v, want 1", len(findings), findings)
	}
	got := findings[0]
	wantMsg := "container cache is not running: its image " + ref + " is not in the image store, and Ze fetches an image only on request"
	wantFix := "ze create container image reference " + ref
	if got.Code != codeImageAbsent {
		t.Errorf("code = %q, want %q", got.Code, codeImageAbsent)
	}
	if got.Severity != severityWarning {
		t.Errorf("severity = %q, want %q", got.Severity, severityWarning)
	}
	if got.Message != wantMsg {
		t.Errorf("message = %q, want %q", got.Message, wantMsg)
	}
	if got.Fix != wantFix {
		t.Errorf("fix = %q, want %q", got.Fix, wantFix)
	}
	if !strings.Contains(logged.String(), "code="+codeImageAbsent) {
		t.Errorf("log %q does not contain code=%s", logged.String(), codeImageAbsent)
	}
	wantKey := issueKey{code: codeImageAbsent, subject: "cache"}
	if !slices.Contains(reporter.raisedCodes(), wantKey) {
		t.Errorf("raised issues %v do not contain %v", reporter.raisedCodes(), wantKey)
	}

	store.setAnswer(readyImage())
	if started := sup.ImagePresent(ctx, ref); !slices.Equal(started, []string{"cache"}) {
		t.Fatalf("ImagePresent started %v, want [cache]", started)
	}
	findings, err = sup.answerDoctorCheck("container-image-absent")
	if err != nil {
		t.Fatalf("answerDoctorCheck after ImagePresent failed: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("expected no findings after image arrived, got %+v", findings)
	}
	if !slices.Contains(reporter.clearedCodes(), wantKey) {
		t.Errorf("cleared issues %v do not contain %v", reporter.clearedCodes(), wantKey)
	}
	if err := sup.stop(ctx, "cache"); err != nil {
		t.Fatalf("stop failed: %v", err)
	}
}

// TestDoctorImageAbsentClearsOnImageChange proves that changing a waiting
// container's configured image clears the stale waiting record and report-bus
// issue so the next absent image raises a fresh issue naming the new ref.
func TestDoctorImageAbsentClearsOnImageChange(t *testing.T) {
	const oldRef = "docker.io/library/redis:7"
	const newRef = "docker.io/library/redis:8"
	reporter := &fakeIssueReporter{}
	store := &fakeStore{}
	store.setAnswer(Absent{Reference: oldRef, Reason: AbsentNeverFetched})
	lib := &fakeLibrary{events: &eventLog{}, initProcess: 5152}
	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	sup.reportEngine = reporter
	sup.started = true
	t.Cleanup(sup.close)

	if err := sup.install(configOf(instanceConfig{name: "cache", image: "redis:7", enabled: true})); err != nil {
		t.Fatalf("install old: %v", err)
	}
	if state, err := sup.start(context.Background(), "cache"); err != nil || state != StateWaitingImage {
		t.Fatalf("start old: state=%s err=%v, want waiting-image", state, err)
	}
	if err := sup.install(configOf(instanceConfig{name: "cache", image: "redis:8", enabled: true})); err != nil {
		t.Fatalf("install new: %v", err)
	}
	wantKey := issueKey{code: codeImageAbsent, subject: "cache"}
	if !slices.Contains(reporter.clearedCodes(), wantKey) {
		t.Fatalf("cleared issues %v do not contain %v after image change", reporter.clearedCodes(), wantKey)
	}
	store.setAnswer(Absent{Reference: newRef, Reason: AbsentNeverFetched})
	if state, err := sup.start(context.Background(), "cache"); err != nil || state != StateWaitingImage {
		t.Fatalf("start new: state=%s err=%v, want waiting-image", state, err)
	}
	findings, err := sup.answerDoctorCheck("container-image-absent")
	if err != nil {
		t.Fatalf("answerDoctorCheck new: %v", err)
	}
	if len(findings) != 1 || !strings.Contains(findings[0].Message, newRef) {
		t.Fatalf("findings = %+v, want one naming %s", findings, newRef)
	}
}

// TestDoctorRestartingAtThreeRestarts validates table D-1 row 2: a container
// reports doctor-container-restarting starting at 3 restarts since its last
// 60-second stable run, with the pipe log fix, and clears after a 60-second
// stable run, a clean exit, disabling, or removal.
func TestDoctorRestartingAtThreeRestarts(t *testing.T) {
	clock := newFakeClock()
	lib := &talkingLibrary{}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	var logged bytes.Buffer
	reporter := &fakeIssueReporter{}
	sup := newSupervisor(slog.New(slog.NewTextHandler(&logged, nil)), lib, storeFactoryOf(store), nil)
	sup.now = clock.current
	sup.afterFunc = clock.after
	sup.reportEngine = reporter
	sup.started = true
	t.Cleanup(sup.close)

	cfg := configOf(instanceConfig{name: "flapper", enabled: true, restart: restartPolicyOnFailure})
	if err := sup.install(cfg); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	ctx := context.Background()

	// Restarts 1 and 2 must not trigger container-restarting.
	for i := 1; i <= 2; i++ {
		if _, err := sup.start(ctx, "flapper"); err != nil {
			t.Fatalf("start %d failed: %v", i, err)
		}
		clock.advance(5 * time.Second)
		endWithin(t, sup, "flapper", lib.last(), 3)
		findings, err := sup.answerDoctorCheck("container-restarting")
		if err != nil {
			t.Fatalf("check failed after restart %d: %v", i, err)
		}
		if len(findings) != 0 {
			t.Fatalf("restart %d unexpectedly reported %+v", i, findings)
		}
	}

	// Restart 3 triggers container-restarting with count 3 and exit status 3.
	if _, err := sup.start(ctx, "flapper"); err != nil {
		t.Fatalf("start 3 failed: %v", err)
	}
	clock.advance(5 * time.Second)
	endWithin(t, sup, "flapper", lib.last(), 3)
	findings, err := sup.answerDoctorCheck("container-restarting")
	if err != nil {
		t.Fatalf("check failed after restart 3: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings %+v after 3 restarts, want 1", len(findings), findings)
	}
	got := findings[0]
	wantMsg := "container flapper keeps exiting: 3 restarts, last exit status 3"
	wantFix := "ze show container log | limit name flapper"
	if got.Code != codeRestarting || got.Severity != severityWarning || got.Message != wantMsg || got.Fix != wantFix {
		t.Fatalf("got finding %+v, want code=%s severity=%s message=%q fix=%q", got, codeRestarting, severityWarning, wantMsg, wantFix)
	}
	if !strings.Contains(logged.String(), "code="+codeRestarting) {
		t.Errorf("log %q does not contain code=%s", logged.String(), codeRestarting)
	}
	wantKey := issueKey{code: codeRestarting, subject: "flapper"}
	if !slices.Contains(reporter.raisedCodes(), wantKey) {
		t.Errorf("raised issues %v do not contain %v", reporter.raisedCodes(), wantKey)
	}

	// Running stably for >= 60s clears the finding even before exiting.
	if _, err := sup.start(ctx, "flapper"); err != nil {
		t.Fatalf("start 4 failed: %v", err)
	}
	clock.advance(restartStableRun)
	findings, err = sup.answerDoctorCheck("container-restarting")
	if err != nil {
		t.Fatalf("check failed after stable run: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("expected no findings after 60s stable run, got %+v", findings)
	}
	if !slices.Contains(reporter.clearedCodes(), wantKey) {
		t.Errorf("cleared issues %v do not contain %v", reporter.clearedCodes(), wantKey)
	}

	// Clean exit resets count after exiting; quick exits after stable run start at 1 again.
	endWithin(t, sup, "flapper", lib.last(), 3)
	findings, _ = sup.answerDoctorCheck("container-restarting")
	if len(findings) != 0 {
		t.Fatalf("expected no findings for restart 1 after stable run, got %+v", findings)
	}

	// Re-trigger 3 restarts, then disable to prove clearing on disable.
	for i := 1; i <= 2; i++ {
		if _, err := sup.start(ctx, "flapper"); err != nil {
			t.Fatalf("restart-again start %d failed: %v", i, err)
		}
		clock.advance(5 * time.Second)
		endWithin(t, sup, "flapper", lib.last(), 4)
	}
	if findings, _ := sup.answerDoctorCheck("container-restarting"); len(findings) != 1 {
		t.Fatalf("expected finding after 3 restarts again, got %+v", findings)
	}
	if err := sup.install(configOf(instanceConfig{name: "flapper", enabled: false, restart: restartPolicyOnFailure})); err != nil {
		t.Fatalf("disable install failed: %v", err)
	}
	if findings, _ := sup.answerDoctorCheck("container-restarting"); len(findings) != 0 {
		t.Fatalf("expected finding cleared on disable, got %+v", findings)
	}
}

// TestDoctorStoreOrphanReportsLayersAndVolumes validates table D-1 row 5:
// orphan writable layers and orphan volumes are reported deterministically
// (layers sorted by instance, volumes sorted by instance then name) with their
// exact messages and fixes, while configured layers and in-use volumes are
// ignored.
func TestDoctorStoreOrphanReportsLayersAndVolumes(t *testing.T) {
	store := &orphanFakeStore{
		totals: StoreTotals{
			Layers: []LayerRow{
				{Instance: "web", Digest: "sha256:aaa", Used: 4096},
				{Instance: "zeta", Digest: "sha256:bbb", Used: 2048},
				{Instance: "alpha", Digest: "sha256:ccc", Used: 1024},
				{Instance: "alpha", Digest: "sha256:ddd", Used: 512},
			},
		},
		volumes: []VolumeRow{
			{Instance: "web", Name: "data", Used: 1024, State: VolumeStateInUse},
			{Instance: "oldb", Name: "zvol", Used: 512, State: VolumeStateOrphan},
			{Instance: "olda", Name: "bvol", Used: 1 << 20, State: VolumeStateOrphan},
			{Instance: "olda", Name: "avol", Used: 1, State: VolumeStateOrphan},
		},
	}
	reporter := &fakeIssueReporter{}
	sup := newSupervisor(slogutil.DiscardLogger(), nil, storeFactoryOf(store), nil)
	sup.reportEngine = reporter
	sup.started = true
	if err := sup.install(configOf(instanceConfig{name: "web", enabled: true})); err != nil {
		t.Fatalf("install failed: %v", err)
	}

	findings, err := sup.answerDoctorCheck("container-store-orphan")
	if err != nil {
		t.Fatalf("answerDoctorCheck failed: %v", err)
	}
	want := []rpc.DoctorCheckDiagnostic{
		{
			Code:     codeStoreOrphan,
			Severity: severityWarning,
			Message:  "the image store holds 1.5 KiB for alpha, which the configuration no longer declares",
			Fix:      "ze clear container layer name alpha",
		},
		{
			Code:     codeStoreOrphan,
			Severity: severityWarning,
			Message:  "the image store holds 2 KiB for zeta, which the configuration no longer declares",
			Fix:      "ze clear container layer name zeta",
		},
		{
			Code:     codeStoreOrphan,
			Severity: severityWarning,
			Message:  "the image store holds 1 byte for volume avol of instance olda, which the configuration no longer declares",
			Fix:      "ze delete container volume name avol instance olda",
		},
		{
			Code:     codeStoreOrphan,
			Severity: severityWarning,
			Message:  "the image store holds 1 MiB for volume bvol of instance olda, which the configuration no longer declares",
			Fix:      "ze delete container volume name bvol instance olda",
		},
		{
			Code:     codeStoreOrphan,
			Severity: severityWarning,
			Message:  "the image store holds 512 bytes for volume zvol of instance oldb, which the configuration no longer declares",
			Fix:      "ze delete container volume name zvol instance oldb",
		},
	}
	if !slices.Equal(findings, want) {
		t.Fatalf("got findings:\n%+v\nwant:\n%+v", findings, want)
	}

	// Clearing orphans removes findings and clears issues on the report bus.
	store.mu.Lock()
	store.totals.Layers = nil
	store.volumes = nil
	store.mu.Unlock()
	findings, err = sup.answerDoctorCheck("container-store-orphan")
	if err != nil {
		t.Fatalf("answerDoctorCheck after clear failed: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("expected no findings after clearing orphans, got %+v", findings)
	}
	if len(reporter.clearedCodes()) != len(want) {
		t.Errorf("cleared %d issues %v, want %d", len(reporter.clearedCodes()), reporter.clearedCodes(), len(want))
	}

	// Nil store guard returns empty findings cleanly.
	nilSup := newSupervisor(slogutil.DiscardLogger(), nil, nil, nil)
	none, err := nilSup.answerDoctorCheck("container-store-orphan")
	if err != nil {
		t.Fatalf("nil store check failed: %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("nil store returned %+v, want empty", none)
	}
}

// TestDoctorChecksAreRuntimePhase proves every check declared by
// engineRegistration().DoctorChecks runs in DoctorPhaseRuntime, has a unique
// order, and declares only registered doctor codes starting with
// doctor-container-.
func TestDoctorChecksAreRuntimePhase(t *testing.T) {
	decls := engineRegistration().DoctorChecks
	if len(decls) == 0 {
		t.Fatal("engineRegistration declares no doctor checks")
	}
	orders := make(map[int]string, len(decls))
	for _, decl := range decls {
		if decl.Phase != rpc.DoctorPhaseRuntime {
			t.Errorf("check %s has phase %q, want %q", decl.Name, decl.Phase, rpc.DoctorPhaseRuntime)
		}
		if prev, dup := orders[decl.Order]; dup {
			t.Errorf("check %s shares order %d with %s", decl.Name, decl.Order, prev)
		}
		orders[decl.Order] = decl.Name
		if len(decl.Codes) == 0 {
			t.Errorf("check %s declares no codes", decl.Name)
		}
		for _, code := range decl.Codes {
			if !strings.HasPrefix(code, "doctor-container-") {
				t.Errorf("check %s declares code %q without doctor-container- prefix", decl.Name, code)
			}
			if diagnostic.Lookup(code) == nil {
				t.Errorf("check %s declares unregistered code %q", decl.Name, code)
			}
		}
	}
}
