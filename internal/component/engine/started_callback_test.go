package engine_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/engine"
	"github.com/ze-software/ze/pkg/ze"
)

// startRecordingPlugins records when the Engine starts the plugins, so a test
// can order that against the subsystems and the started callback.
type startRecordingPlugins struct {
	testPlugins
	recorder *recorder
}

func (p *startRecordingPlugins) StartAll(context.Context, ze.EventBus, ze.ConfigProvider) error {
	p.recorder.record("start:plugins")
	return nil
}

// refusingSubsystem is a subsystem whose Start always fails.
type refusingSubsystem struct {
	stubSubsystem
	startErr error
}

func (s *refusingSubsystem) Start(context.Context, ze.EventBus, ze.ConfigProvider) error {
	return s.startErr
}

// VALIDATES: Start runs the started callback after the plugins and after every
// registered subsystem, in that order. Method: the plugin manager, two
// subsystems and the callback write to one recorder, and the whole sequence is
// compared.
// PREVENTS: the daemon being announced as started while a subsystem is still
// to start. The plugin server used to fan out "all plugins ready" from inside
// the plugin start, so a plugin dispatched `show l2tp config` and was answered
// "l2tp: subsystem not running" by a subsystem the Engine started a moment
// later (test/l2tp/lns-mru-auth-allow-config.ci).
// MUTATION: moving the e.onStarted() call of Engine.Start above its subsystem
// loop turns this red.
func TestStartRunsStartedCallbackAfterEverySubsystem(t *testing.T) {
	rec := &recorder{}
	eng := engine.NewEngine(stubBus(), stubConfig(), &startRecordingPlugins{recorder: rec})

	for _, name := range []string{"alpha", "bravo"} {
		if err := eng.RegisterSubsystem(newStubSubsystem(name, rec)); err != nil {
			t.Fatalf("Register(%s): %v", name, err)
		}
	}
	if err := eng.OnStarted(func() { rec.record("started") }); err != nil {
		t.Fatalf("OnStarted: %v", err)
	}

	ctx := context.Background()
	if err := eng.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = eng.Stop(ctx) }()

	want := []string{"start:plugins", "start:alpha", "start:bravo", "started"}
	if got := rec.get(); !slices.Equal(got, want) {
		t.Errorf("start order = %v, want %v", got, want)
	}
}

// VALIDATES: a Start that fails never runs the started callback. Method: the
// second subsystem refuses to start, and the recorder must hold no "started".
// PREVENTS: plugins being told the daemon started when the Engine is rolling
// the start back and stopping them.
func TestStartFailureNeverRunsStartedCallback(t *testing.T) {
	rec := &recorder{}
	eng := engine.NewEngine(stubBus(), stubConfig(), &startRecordingPlugins{recorder: rec})

	if err := eng.RegisterSubsystem(newStubSubsystem("alpha", rec)); err != nil {
		t.Fatalf("Register(alpha): %v", err)
	}
	startErr := errors.New("bravo cannot bind its listener")
	refusing := &refusingSubsystem{stubSubsystem: stubSubsystem{name: "bravo", recorder: rec}, startErr: startErr}
	if err := eng.RegisterSubsystem(refusing); err != nil {
		t.Fatalf("Register(bravo): %v", err)
	}
	if err := eng.OnStarted(func() { rec.record("started") }); err != nil {
		t.Fatalf("OnStarted: %v", err)
	}

	err := eng.Start(context.Background())
	if !errors.Is(err, startErr) {
		t.Fatalf("Start error = %v, want it to wrap %v", err, startErr)
	}

	want := []string{"start:plugins", "start:alpha", "stop:alpha"}
	if got := rec.get(); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v: the started callback must not run", got, want)
	}
}

// VALIDATES: OnStarted refuses a binding it cannot honor: a nil callback, a
// second callback, and one bound after Start.
// PREVENTS: a second binding silently replacing the first, which would leave
// the first owner's plugins never told that the daemon started.
func TestOnStartedRefusesWhatItCannotHonor(t *testing.T) {
	t.Run("nil callback", func(t *testing.T) {
		eng := engine.NewEngine(stubBus(), stubConfig(), stubPlugins())
		if err := eng.OnStarted(nil); err == nil {
			t.Fatal("OnStarted(nil) = nil, want a refusal")
		}
	})

	t.Run("second binding", func(t *testing.T) {
		eng := engine.NewEngine(stubBus(), stubConfig(), stubPlugins())
		if err := eng.OnStarted(func() {}); err != nil {
			t.Fatalf("first OnStarted: %v", err)
		}
		if err := eng.OnStarted(func() {}); err == nil {
			t.Fatal("second OnStarted = nil, want a refusal")
		}
	})

	t.Run("after Start", func(t *testing.T) {
		eng := engine.NewEngine(stubBus(), stubConfig(), stubPlugins())
		ctx := context.Background()
		if err := eng.Start(ctx); err != nil {
			t.Fatalf("Start: %v", err)
		}
		defer func() { _ = eng.Stop(ctx) }()
		if err := eng.OnStarted(func() {}); err == nil {
			t.Fatal("OnStarted after Start = nil, want a refusal")
		}
	})
}
