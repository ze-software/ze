package engine_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/engine"
	"github.com/ze-software/ze/pkg/ze"
)

var errOptionalRefusal = errors.New("optional refusal")

// optionalSubsystem refuses to start with startErr and answers each Reload
// with reloadErr, which a test changes between reloads.
type optionalSubsystem struct {
	stubSubsystem
	startErr  error
	reloadErr error
}

func (s *optionalSubsystem) Start(context.Context, ze.EventBus, ze.ConfigProvider) error {
	s.recorder.record("refuse:" + s.name)
	return s.startErr
}

func (s *optionalSubsystem) Reload(ctx context.Context, config ze.ConfigProvider) error {
	if err := s.stubSubsystem.Reload(ctx, config); err != nil {
		return err
	}
	return s.reloadErr
}

// startWithOptionalDown starts an engine whose optional subsystem "extra"
// refuses, between the essential "first" and "last". It returns the engine, the
// subsystem, the recorder and every answer the availability callback got.
func startWithOptionalDown(t *testing.T) (*engine.Engine, *optionalSubsystem, *recorder, *[]error) {
	t.Helper()
	rec := &recorder{}
	eng := engine.NewEngine(stubBus(), stubConfig(), stubPlugins())
	extra := &optionalSubsystem{stubSubsystem: stubSubsystem{name: "extra", recorder: rec}, startErr: errOptionalRefusal}
	answers := &[]error{}
	if err := eng.RegisterSubsystem(newStubSubsystem("first", rec)); err != nil {
		t.Fatalf("Register(first): %v", err)
	}
	if err := eng.RegisterOptionalSubsystem(extra, func(refusal error) { *answers = append(*answers, refusal) }); err != nil {
		t.Fatalf("RegisterOptional(extra): %v", err)
	}
	if err := eng.RegisterSubsystem(newStubSubsystem("last", rec)); err != nil {
		t.Fatalf("Register(last): %v", err)
	}
	if err := eng.OnStarted(func() { rec.record("started") }); err != nil {
		t.Fatalf("OnStarted: %v", err)
	}
	if err := eng.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v, want the optional refusal to leave the start going", err)
	}
	return eng, extra, rec, answers
}

// VALIDATES: an optional subsystem that refuses to start is left down with its
// refusal handed to the callback, and the start goes on to the later
// subsystems and the started callback.
// PREVENTS: one service that cannot start stopping the whole daemon.
// MUTATION: rolling back in Engine.Start whatever onAvailability is turns this
// red.
func TestOptionalRefusalKeepsTheStart(t *testing.T) {
	_, _, rec, answers := startWithOptionalDown(t)

	want := []string{"start:first", "refuse:extra", "start:last", "started"}
	if got := rec.get(); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
	if len(*answers) != 1 {
		t.Fatalf("callback answers = %v, want the one refusal", *answers)
	}
	if !errors.Is((*answers)[0], errOptionalRefusal) {
		t.Errorf("callback answer = %v, want %v", (*answers)[0], errOptionalRefusal)
	}
}

// VALIDATES: a subsystem registered with RegisterSubsystem still holds the
// start after an optional one was left down: the start fails with its refusal
// and the earlier subsystems are stopped in reverse order.
// PREVENTS: an essential refusal being taken for an optional one.
func TestEssentialRefusalAfterOptionalRollsBack(t *testing.T) {
	rec := &recorder{}
	eng := engine.NewEngine(stubBus(), stubConfig(), stubPlugins())
	extra := &optionalSubsystem{stubSubsystem: stubSubsystem{name: "extra", recorder: rec}, startErr: errOptionalRefusal}
	essential := errors.New("essential refusal")
	if err := eng.RegisterSubsystem(newStubSubsystem("first", rec)); err != nil {
		t.Fatalf("Register(first): %v", err)
	}
	if err := eng.RegisterOptionalSubsystem(extra, func(error) {}); err != nil {
		t.Fatalf("RegisterOptional(extra): %v", err)
	}
	if err := eng.RegisterSubsystem(&refusingSubsystem{stubSubsystem: stubSubsystem{name: "last", recorder: rec}, startErr: essential}); err != nil {
		t.Fatalf("Register(last): %v", err)
	}

	if err := eng.Start(context.Background()); !errors.Is(err, essential) {
		t.Fatalf("Start error = %v, want %v", err, essential)
	}
	want := []string{"start:first", "refuse:extra", "stop:extra", "stop:first"}
	if got := rec.get(); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

// VALIDATES: a canceled start is rolled back even at an optional subsystem.
// PREVENTS: a daemon told to stop during its start running on without it.
func TestCanceledStartRollsBackAtOptionalSubsystem(t *testing.T) {
	rec := &recorder{}
	eng := engine.NewEngine(stubBus(), stubConfig(), stubPlugins())
	extra := &optionalSubsystem{stubSubsystem: stubSubsystem{name: "extra", recorder: rec}, startErr: context.Canceled}
	called := false
	if err := eng.RegisterOptionalSubsystem(extra, func(error) { called = true }); err != nil {
		t.Fatalf("RegisterOptional(extra): %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := eng.Start(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Start error = %v, want %v", err, context.Canceled)
	}
	if called {
		t.Error("a canceled start was reported as a refusal of the subsystem")
	}
}

// VALIDATES: the three answers of a reload to a subsystem that is down.
// Awaiting a restart keeps it down and does not fail the reload, any other
// error fails the reload, and nil brings it up and tells the callback once.
// PREVENTS: a down subsystem refusing every later commit, and a corrected one
// staying reported as down.
func TestReloadOfSubsystemThatIsDown(t *testing.T) {
	eng, extra, _, answers := startWithOptionalDown(t)
	ctx := context.Background()

	extra.reloadErr = ze.ErrSubsystemAwaitsRestart
	if err := eng.Reload(ctx); err != nil {
		t.Fatalf("Reload awaiting a restart: %v, want nil", err)
	}
	unservable := errors.New("still unservable")
	extra.reloadErr = unservable
	if err := eng.Reload(ctx); !errors.Is(err, unservable) {
		t.Fatalf("Reload error = %v, want %v", err, unservable)
	}
	if len(*answers) != 1 {
		t.Fatalf("callback answers = %v, want only the refused start so far", *answers)
	}

	extra.reloadErr = nil
	for range 2 {
		if err := eng.Reload(ctx); err != nil {
			t.Fatalf("Reload: %v", err)
		}
	}
	if len(*answers) != 2 {
		t.Fatalf("callback answers = %v, want the refusal and one recovery", *answers)
	}
	if (*answers)[1] != nil {
		t.Errorf("callback answer = %v, want nil once the subsystem is up", (*answers)[1])
	}

	// It is up now, so a refusal is one of a running subsystem.
	extra.reloadErr = ze.ErrSubsystemAwaitsRestart
	if err := eng.Reload(ctx); !errors.Is(err, ze.ErrSubsystemAwaitsRestart) {
		t.Errorf("Reload error of a running subsystem = %v, want it refused", err)
	}
}

// VALIDATES: ReloadAttempt.Rollback leaves a down subsystem alone, and stops one
// that the abandoned attempt brought up and reports it down with its first
// refusal. A second Rollback of the attempt stops nothing again.
// PREVENTS: a rollback failing because a service was already down, which the
// hub reports as an incomplete rollback, and a service that runs under a
// configuration that is not in force.
func TestRollbackReloadPutsRaisedSubsystemBackDown(t *testing.T) {
	eng, extra, rec, answers := startWithOptionalDown(t)
	ctx := context.Background()

	extra.reloadErr = errors.New("still unservable")
	refused := eng.BeginReload()
	if err := refused.Apply(ctx); err == nil {
		t.Fatal("Apply accepted a configuration that the down subsystem refuses")
	}
	if err := refused.Rollback(ctx); err != nil {
		t.Fatalf("Rollback with the subsystem down: %v", err)
	}

	extra.reloadErr = nil
	abandoned := eng.BeginReload()
	if err := abandoned.Apply(ctx); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	before := len(rec.get())
	if err := abandoned.Rollback(ctx); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	want := []string{"reload:first", "stop:extra", "reload:last"}
	if got := rec.get()[before:]; !slices.Equal(got, want) {
		t.Errorf("rollback events = %v, want %v", got, want)
	}
	if len(*answers) != 3 {
		t.Fatalf("callback answers = %v, want refusal, recovery, refusal", *answers)
	}
	if !errors.Is((*answers)[2], errOptionalRefusal) {
		t.Errorf("callback answer = %v, want %v", (*answers)[2], errOptionalRefusal)
	}

	// The hub rolls one attempt back once. A second call is still harmless.
	before = len(rec.get())
	if err := abandoned.Rollback(ctx); err != nil {
		t.Fatalf("second Rollback: %v", err)
	}
	want = []string{"reload:first", "reload:last"}
	if got := rec.get()[before:]; !slices.Equal(got, want) {
		t.Errorf("second rollback events = %v, want %v", got, want)
	}
}

// VALIDATES: the revert of a trial leaves a subsystem that was down before the
// trial down again when it refuses the restored config: the one that the trial
// brought up is stopped and reported with the new refusal, and the revert is
// accepted. A revert given up at a later step brings the subsystem up again, so
// the revert after it stops it once more.
// PREVENTS: a `commit confirmed` that brought PPPoE up never being taken back,
// by its deadline or by `commit abort`.
// MUTATION: dropping the staysDown case of ReloadAttempt.Apply turns this red.
func TestTrialRevertPutsRaisedSubsystemBackDown(t *testing.T) {
	const trial = 7
	eng, extra, rec, answers := startWithOptionalDown(t)
	ctx := context.Background()

	if err := eng.BeginTrialReload(trial, false).Apply(ctx); err != nil {
		t.Fatalf("Apply of the trial: %v", err)
	}

	unservable := errors.New("the restored config is still unservable")
	extra.reloadErr = unservable
	givenUp := eng.BeginTrialReload(trial, true)
	if err := givenUp.Apply(ctx); err != nil {
		t.Fatalf("Apply of the revert that is given up: %v", err)
	}
	extra.reloadErr = nil
	if err := givenUp.Rollback(ctx); err != nil {
		t.Fatalf("Rollback of the revert: %v", err)
	}

	extra.reloadErr = unservable
	before := len(rec.get())
	if err := eng.BeginTrialReload(trial, true).Apply(ctx); err != nil {
		t.Fatalf("Apply of the revert: %v", err)
	}
	want := []string{"reload:first", "reload:extra", "stop:extra", "reload:last"}
	if got := rec.get()[before:]; !slices.Equal(got, want) {
		t.Errorf("revert events = %v, want %v", got, want)
	}

	// Start, trial, revert, its rollback, revert.
	reported := make([]bool, 0, len(*answers))
	for _, refusal := range *answers {
		reported = append(reported, refusal != nil)
	}
	if wantReported := []bool{true, false, true, false, true}; !slices.Equal(reported, wantReported) {
		t.Fatalf("reported down = %v, want %v", reported, wantReported)
	}
	if last := (*answers)[len(*answers)-1]; !errors.Is(last, unservable) {
		t.Errorf("callback answer = %v, want %v", last, unservable)
	}

	// It is down again, so an ordinary reload is refused as before the trial.
	if err := eng.Reload(ctx); !errors.Is(err, unservable) {
		t.Errorf("Reload error = %v, want %v", err, unservable)
	}
}

// VALIDATES: a refusal still refuses the revert of a subsystem that ran before
// the trial, the ordinary reload of a trial, and the revert of a canceled
// context, and stops nothing.
// PREVENTS: a revert ending the sessions of a service that ran before the
// trial, and a trial commit that stops a service instead of being refused.
func TestTrialRevertKeepsSubsystemThatRanBefore(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	cases := []struct {
		name     string
		raisedIn uint64
		trial    uint64
		reverts  bool
		ctx      context.Context
	}{
		{name: "raised by an ordinary commit", raisedIn: 0, trial: 2, reverts: true, ctx: context.Background()},
		{name: "raised by an earlier trial", raisedIn: 1, trial: 2, reverts: true, ctx: context.Background()},
		{name: "revert outside a trial", raisedIn: 0, trial: 0, reverts: true, ctx: context.Background()},
		{name: "later commit of the same trial", raisedIn: 2, trial: 2, reverts: false, ctx: context.Background()},
		{name: "canceled revert", raisedIn: 2, trial: 2, reverts: true, ctx: canceled},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			eng, extra, rec, answers := startWithOptionalDown(t)
			if err := eng.BeginTrialReload(tc.raisedIn, false).Apply(context.Background()); err != nil {
				t.Fatalf("Apply that brings it up: %v", err)
			}
			unservable := errors.New("unservable")
			extra.reloadErr = unservable
			if err := eng.BeginTrialReload(tc.trial, tc.reverts).Apply(tc.ctx); !errors.Is(err, unservable) {
				t.Errorf("Apply error = %v, want %v", err, unservable)
			}
			if slices.Contains(rec.get(), "stop:extra") {
				t.Errorf("events = %v, want no stop of the running subsystem", rec.get())
			}
			if len(*answers) != 2 {
				t.Errorf("callback answers = %v, want the refusal and one recovery", *answers)
			}
		})
	}
}

// VALIDATES: a revert that a subsystem refuses goes on when that subsystem is
// down and this trial never brought it up. It is not stopped again, and it is
// reported with the refusal of the restored config.
// PREVENTS: a `commit confirmed` that cannot be taken back because of a service
// that does not run.
// MUTATION: dropping the r.down case of registration.staysDown turns this red.
func TestTrialRevertGoesOnWhileSubsystemIsDown(t *testing.T) {
	const trial = 3
	eng, extra, rec, answers := startWithOptionalDown(t)
	ctx := context.Background()

	extra.reloadErr = ze.ErrSubsystemNotConfigured
	if err := eng.BeginTrialReload(trial, false).Apply(ctx); err != nil {
		t.Fatalf("Apply of the trial: %v", err)
	}
	unservable := errors.New("the restored config is unservable")
	extra.reloadErr = unservable
	if err := eng.BeginTrialReload(trial, true).Apply(ctx); err != nil {
		t.Fatalf("Apply of the revert: %v", err)
	}
	if slices.Contains(rec.get(), "stop:extra") {
		t.Errorf("events = %v, want no stop of a subsystem that is down", rec.get())
	}
	// Start, trial, revert.
	if len(*answers) != 3 {
		t.Fatalf("callback answers = %v, want refusal, nothing asked, refusal", *answers)
	}
	if !errors.Is((*answers)[2], unservable) {
		t.Errorf("callback answer = %v, want %v", (*answers)[2], unservable)
	}
}

// VALIDATES: when a revert that stopped a subsystem is given up and the
// subsystem cannot start again, it is reported with the refusal of the config
// in force, the one of the trial.
// PREVENTS: `ze doctor` giving the fix of a config that is not in force.
// MUTATION: dropping the keepDown call of ReloadAttempt.Rollback turns this red.
func TestRollbackThatCannotStartReportsConfigInForce(t *testing.T) {
	const trial = 4
	eng, extra, _, answers := startWithOptionalDown(t)
	ctx := context.Background()
	if err := eng.BeginTrialReload(trial, false).Apply(ctx); err != nil {
		t.Fatalf("Apply of the trial: %v", err)
	}
	extra.reloadErr = errors.New("the restored config is unservable")
	revert := eng.BeginTrialReload(trial, true)
	if err := revert.Apply(ctx); err != nil {
		t.Fatalf("Apply of the revert: %v", err)
	}

	inForce := errors.New("the trial config is unservable")
	extra.reloadErr = inForce
	if err := revert.Rollback(ctx); !errors.Is(err, inForce) {
		t.Errorf("Rollback error = %v, want %v", err, inForce)
	}
	// Start, trial, revert, its rollback.
	if len(*answers) != 4 {
		t.Fatalf("callback answers = %v, want refusal, recovery, refusal, refusal", *answers)
	}
	if !errors.Is((*answers)[3], inForce) {
		t.Errorf("callback answer = %v, want %v", (*answers)[3], inForce)
	}
}

// VALIDATES: the rollback of a revert that left a down subsystem down puts back
// the refusal it was reported with before, and stops nothing. A later reload that
// reports the subsystem again gives that refusal too.
// PREVENTS: `ze doctor` keeping the fix of a config that was given up, or
// giving it again after a later reload.
// MUTATION: dropping `entry.refusal = found.refusal` in ReloadAttempt.Rollback
// turns the last check red, and dropping `entry.report(found.told)` the count
// before it.
func TestRollbackPutsBackReplacedRefusal(t *testing.T) {
	eng, extra, rec, answers := startWithOptionalDown(t)
	ctx := context.Background()

	unservable := errors.New("the restored config is unservable")
	extra.reloadErr = unservable
	revert := eng.BeginTrialReload(5, true)
	if err := revert.Apply(ctx); err != nil {
		t.Fatalf("Apply of the revert: %v", err)
	}
	if err := revert.Rollback(ctx); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if slices.Contains(rec.get(), "stop:extra") {
		t.Errorf("events = %v, want no stop of a subsystem that is down", rec.get())
	}
	if len(*answers) != 3 {
		t.Fatalf("callback answers = %v, want the refusals of the start, the revert and the rollback", *answers)
	}
	if !errors.Is((*answers)[1], unservable) {
		t.Errorf("callback answer = %v, want %v", (*answers)[1], unservable)
	}
	if !errors.Is((*answers)[2], errOptionalRefusal) {
		t.Errorf("callback answer = %v, want %v", (*answers)[2], errOptionalRefusal)
	}

	// The report stops, and the next one can only come from the kept refusal.
	for _, answer := range []error{ze.ErrSubsystemNotConfigured, ze.ErrSubsystemAwaitsRestart} {
		extra.reloadErr = answer
		if err := eng.Reload(ctx); err != nil {
			t.Fatalf("Reload that answers %v: %v", answer, err)
		}
	}
	if len(*answers) != 5 {
		t.Fatalf("callback answers = %v, want nil and a refusal after the first three", *answers)
	}
	if (*answers)[3] != nil {
		t.Errorf("callback answer = %v, want nil", (*answers)[3])
	}
	if !errors.Is((*answers)[4], errOptionalRefusal) {
		t.Errorf("callback answer = %v, want %v", (*answers)[4], errOptionalRefusal)
	}
}

// VALIDATES: a running subsystem that refuses the rollback of a refused reload
// is not reported as down, and the rollback answers its error.
// PREVENTS: a service that runs being shown as one that did not start.
// MUTATION: calling keepDown in ReloadAttempt.Rollback whatever down is turns
// this red.
func TestRollbackRefusalOfRunningSubsystemReportsNothing(t *testing.T) {
	eng, extra, _, answers := startWithOptionalDown(t)
	ctx := context.Background()
	if err := eng.Reload(ctx); err != nil {
		t.Fatalf("Reload that brings it up: %v", err)
	}
	unservable := errors.New("unservable")
	extra.reloadErr = unservable
	refused := eng.BeginReload()
	if err := refused.Apply(ctx); !errors.Is(err, unservable) {
		t.Fatalf("Apply error = %v, want %v", err, unservable)
	}
	if err := refused.Rollback(ctx); !errors.Is(err, unservable) {
		t.Errorf("Rollback error = %v, want %v", err, unservable)
	}
	if len(*answers) != 2 {
		t.Errorf("callback answers = %v, want the refusal and one recovery", *answers)
	}
}

// failingStopSubsystem is an optional subsystem whose Stop answers stopErr.
type failingStopSubsystem struct {
	optionalSubsystem
	stopErr error
}

func (s *failingStopSubsystem) Stop(ctx context.Context) error {
	return errors.Join(s.optionalSubsystem.Stop(ctx), s.stopErr)
}

// VALIDATES: a Stop that fails is never lost. Rollback answers its error, and
// the revert of a trial reports it beside the refusal. Both leave the subsystem
// down and reported, and the Engine's Stop calls the subsystem again.
// PREVENTS: a kernel resource that stays behind with no text that names it.
func TestFailedStopLeavesSubsystemDownAndIsTold(t *testing.T) {
	stopErr := errors.New("device busy")
	unservable := errors.New("unservable")
	for _, reverts := range []bool{false, true} {
		name := "rollback"
		if reverts {
			name = "revert"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			rec := &recorder{}
			extra := &failingStopSubsystem{
				optionalSubsystem: optionalSubsystem{
					stubSubsystem: stubSubsystem{name: "extra", recorder: rec},
					startErr:      errOptionalRefusal,
				},
				stopErr: stopErr,
			}
			var reported error
			eng := engine.NewEngine(stubBus(), stubConfig(), stubPlugins())
			if err := eng.RegisterOptionalSubsystem(extra, func(refusal error) { reported = refusal }); err != nil {
				t.Fatalf("RegisterOptional: %v", err)
			}
			if err := eng.Start(ctx); err != nil {
				t.Fatalf("Start: %v", err)
			}
			raised := eng.BeginTrialReload(1, false)
			if err := raised.Apply(ctx); err != nil {
				t.Fatalf("Apply: %v", err)
			}

			if reverts {
				extra.reloadErr = unservable
				if err := eng.BeginTrialReload(1, true).Apply(ctx); err != nil {
					t.Fatalf("Apply of the revert: %v", err)
				}
				if !errors.Is(reported, unservable) || !errors.Is(reported, stopErr) {
					t.Errorf("reported = %v, want %v and %v", reported, unservable, stopErr)
				}
			} else {
				if err := raised.Rollback(ctx); !errors.Is(err, stopErr) {
					t.Errorf("Rollback error = %v, want %v", err, stopErr)
				}
				if !errors.Is(reported, errOptionalRefusal) {
					t.Errorf("reported = %v, want %v", reported, errOptionalRefusal)
				}
			}

			before := len(rec.get())
			if err := eng.Stop(ctx); !errors.Is(err, stopErr) {
				t.Errorf("Stop error = %v, want %v", err, stopErr)
			}
			if got := rec.get()[before:]; !slices.Equal(got, []string{"stop:extra"}) {
				t.Errorf("events of Stop = %v, want the subsystem visited", got)
			}
		})
	}
}

// VALIDATES: a rollback undoes its own attempt alone. After an accepted reload
// brought a subsystem up, the rollback of a later attempt that failed before
// Apply calls no subsystem, and one that failed in Apply reloads the subsystem
// with the restored config. The rollback of the replaced attempt is refused.
// PREVENTS: a commit refused for another reason stopping an L2TP or PPPoE
// service that runs, with every session on it.
func TestRollbackKeepsSubsystemOfEarlierReload(t *testing.T) {
	eng, extra, rec, answers := startWithOptionalDown(t)
	ctx := context.Background()

	accepted := eng.BeginReload()
	if err := accepted.Apply(ctx); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	before := len(rec.get())
	if err := eng.BeginReload().Rollback(ctx); err != nil {
		t.Fatalf("Rollback of an attempt never applied: %v", err)
	}
	if got := rec.get()[before:]; len(got) != 0 {
		t.Errorf("rollback events = %v, want none", got)
	}

	extra.reloadErr = errors.New("unservable")
	refused := eng.BeginReload()
	if err := refused.Apply(ctx); err == nil {
		t.Fatal("Apply accepted a configuration that a running subsystem refuses")
	}
	extra.reloadErr = nil
	before = len(rec.get())
	if err := refused.Rollback(ctx); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	want := []string{"reload:first", "reload:extra", "reload:last"}
	if got := rec.get()[before:]; !slices.Equal(got, want) {
		t.Errorf("rollback events = %v, want %v", got, want)
	}

	before = len(rec.get())
	if err := accepted.Rollback(ctx); err == nil {
		t.Error("Rollback of a replaced attempt answered nil, want a refusal")
	}
	if got := rec.get()[before:]; len(got) != 0 {
		t.Errorf("rollback events of a replaced attempt = %v, want none", got)
	}
	if len(*answers) != 2 {
		t.Errorf("callback answers = %v, want the refusal and one recovery", *answers)
	}
}

// VALIDATES: a down subsystem that the config stops asking for is no longer
// reported, and is reported again with its refusal when a later config asks for
// it. A rollback puts the report back as the attempt found it.
// PREVENTS: a service that is configured and does not run with nobody told.
func TestReloadReportsDownSubsystemOnlyWhileConfigured(t *testing.T) {
	eng, extra, _, answers := startWithOptionalDown(t)
	ctx := context.Background()

	extra.reloadErr = ze.ErrSubsystemNotConfigured
	removal := eng.BeginReload()
	if err := removal.Apply(ctx); err != nil {
		t.Fatalf("Apply of a removal: %v", err)
	}
	if err := removal.Rollback(ctx); err != nil {
		t.Fatalf("Rollback of a removal: %v", err)
	}
	if err := eng.Reload(ctx); err != nil {
		t.Fatalf("Reload of a removal: %v", err)
	}
	extra.reloadErr = ze.ErrSubsystemAwaitsRestart
	if err := eng.Reload(ctx); err != nil {
		t.Fatalf("Reload that configures it again: %v", err)
	}

	reported := make([]bool, 0, len(*answers))
	for _, refusal := range *answers {
		if refusal != nil && !errors.Is(refusal, errOptionalRefusal) {
			t.Errorf("callback answer = %v, want nil or %v", refusal, errOptionalRefusal)
		}
		reported = append(reported, refusal != nil)
	}
	// Start, removal, its rollback, removal, configured again.
	want := []bool{true, false, true, false, true}
	if !slices.Equal(reported, want) {
		t.Errorf("reported down = %v, want %v", reported, want)
	}

	// Once it is up, the same answer refuses the reload.
	extra.reloadErr = nil
	if err := eng.Reload(ctx); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	extra.reloadErr = ze.ErrSubsystemNotConfigured
	if err := eng.Reload(ctx); !errors.Is(err, ze.ErrSubsystemNotConfigured) {
		t.Errorf("Reload error of a running subsystem = %v, want it refused", err)
	}
}

// VALIDATES: a stopped Engine refuses a reload and a rollback and calls no
// subsystem.
// PREVENTS: a reload that lost the race with the shutdown starting a service
// that nothing stops.
func TestReloadAfterStopIsRefused(t *testing.T) {
	eng, _, rec, answers := startWithOptionalDown(t)
	ctx := context.Background()

	applied := eng.BeginReload()
	if err := applied.Apply(ctx); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if err := eng.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	before, answered := len(rec.get()), len(*answers)
	if err := eng.Reload(ctx); err == nil {
		t.Error("Reload after Stop answered nil, want a refusal")
	}
	if err := applied.Rollback(ctx); err == nil {
		t.Error("Rollback after Stop answered nil, want a refusal")
	}
	if got := rec.get()[before:]; len(got) != 0 {
		t.Errorf("events after Stop = %v, want none", got)
	}
	if len(*answers) != answered {
		t.Errorf("callback answers after Stop = %v, want none", (*answers)[answered:])
	}
}

// VALIDATES: an optional subsystem with no callback is refused.
// PREVENTS: a service left down with nobody told.
func TestRegisterOptionalSubsystemRefusesNilCallback(t *testing.T) {
	eng := engine.NewEngine(stubBus(), stubConfig(), stubPlugins())
	if err := eng.RegisterOptionalSubsystem(newStubSubsystem("extra", &recorder{}), nil); err == nil {
		t.Fatal("RegisterOptionalSubsystem accepted a nil callback")
	}
}
