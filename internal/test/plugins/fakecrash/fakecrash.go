// Design: docs/functional-tests.md -- zetest-only fault-injection plugin for smoke selftest
// Related: register.go -- compiled-in registration and env key declaration
//
// Package fakecrash provides a test-only plugin linked solely under the zetest
// build tag. `./le test smoke selftest` drives it in both in-daemon and
// separate-process modes via ZE_TEST_FAKECRASH_MODE (ze.test.fakecrash.mode) to
// prove the smoke harness detects every failure class and passes clean mode.
package fakecrash

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// Name is the plugin's registry name.
	Name = "fakecrash"

	// ModeClean runs cleanly until stopped and exits 0.
	ModeClean = "clean"
	// ModeGoroutinePanic spawns a goroutine that panics unrecovered after 1s (AC-3).
	ModeGoroutinePanic = "mode-a"
	// ModeCallbackPanic triggers a recovered panic writing a crash record to ze.crash.dir (AC-4).
	ModeCallbackPanic = "mode-b"
	// ModeImmediateExit returns 0 from RunEngine before it starts the SDK handshake (AC-5).
	ModeImmediateExit = "mode-c"
	// ModeDataRace triggers an unsynchronized write race between two goroutines (AC-6).
	ModeDataRace = "mode-d"
	// ModeRefuse returns an error from OnConfigure so startup fails (AC-7).
	ModeRefuse = "refuse"
	// ModeMidHoldExit reaches Running then exits cleanly on its own during the hold window (AC-9).
	ModeMidHoldExit = "mid-hold-exit"
	// ModeUncleanStop refuses OnBye and returns exit code 1 on shutdown (AC-8).
	ModeUncleanStop = "unclean-stop"

	// PanicMessageModeA is the panic value emitted in mode-a.
	PanicMessageModeA = "BUG: fakecrash mode-a unrecovered goroutine panic"
	// PanicMessageModeB is the panic value recorded in ze.crash.dir in mode-b.
	PanicMessageModeB = "BUG: fakecrash mode-b recovered callback panic"

	modeADelay       = 1 * time.Second
	modeBDelay       = 500 * time.Millisecond
	modeDDelay       = 200 * time.Millisecond
	midHoldExitDelay = 2500 * time.Millisecond
	raceIterations   = 200
)

// crashMode enumerates the valid fault modes for fakecrash. Zero is invalid so
// an unparsed value never masquerades as ModeClean.
type crashMode uint8

const (
	modeUnspecified crashMode = iota
	modeClean
	modeGoroutinePanic
	modeCallbackPanic
	modeImmediateExit
	modeDataRace
	modeRefuse
	modeMidHoldExit
	modeUncleanStop
)

var (
	errSimulatedRefusal = errors.New("fakecrash: simulated configuration refusal")
	errSimulatedStop    = errors.New("fakecrash: simulated unclean stop")

	pluginLog atomic.Pointer[slog.Logger]
)

func setLogger(l *slog.Logger) {
	pluginLog.Store(l)
}

func logger() *slog.Logger {
	if l := pluginLog.Load(); l != nil {
		return l
	}
	return slogutil.PluginLogger(Name, "warn")
}

func parseMode(raw string) (crashMode, error) {
	switch raw {
	case "", ModeClean:
		return modeClean, nil
	case ModeGoroutinePanic:
		return modeGoroutinePanic, nil
	case ModeCallbackPanic:
		return modeCallbackPanic, nil
	case ModeImmediateExit:
		return modeImmediateExit, nil
	case ModeDataRace:
		return modeDataRace, nil
	case ModeRefuse:
		return modeRefuse, nil
	case ModeMidHoldExit:
		return modeMidHoldExit, nil
	case ModeUncleanStop:
		return modeUncleanStop, nil
	default:
		return modeUnspecified, fmt.Errorf("fakecrash: unknown %s=%q", EnvModeKey, raw)
	}
}

// runPlugin is the engine-mode entry point for both in-daemon and forked runs.
func runPlugin(conn net.Conn) int {
	mode, err := parseMode(env.Get(EnvModeKey))
	if err != nil {
		_ = conn.Close() //nolint:errcheck // closing connection on invalid mode
		var tb textbuf.Buffer
		tb.Err(err).Byte('\n')
		_ = tb.StdErr() //nolint:errcheck // stderr is the diagnostic sink for test plugin exit
		return 1
	}

	// Mode C returns immediately before it starts the SDK handshake so the
	// plugin never reaches Running.
	if mode == modeImmediateExit {
		_ = conn.Close() //nolint:errcheck // intentional immediate exit for mode-c
		return 0
	}

	p := sdk.NewWithConn(Name, conn)
	defer p.Close() //nolint:errcheck // test plugin teardown

	signaled, cancelSignals := sdk.SignalContext()
	defer cancelSignals()
	ctx, stop := context.WithCancel(signaled)
	defer stop()

	var (
		startOnce sync.Once
		workers   sync.WaitGroup
	)

	p.OnConfigure(func(_ []sdk.ConfigSection) error {
		if mode == modeRefuse {
			return errSimulatedRefusal
		}
		return nil
	})

	p.OnBye(func(_ string) error {
		if mode == modeUncleanStop {
			return errSimulatedStop
		}
		return nil
	})

	p.OnAllPluginsReady(func() error {
		startOnce.Do(func() {
			startFault(ctx, mode, stop, &workers)
		})
		return nil
	})

	runErr := p.Run(ctx, &sdk.Registration{
		FailurePolicy: sdk.FailureIgnore,
	})
	stop()
	workers.Wait()

	if mode == modeUncleanStop {
		return 1
	}
	if runErr != nil {
		return 1
	}
	return 0
}

func startFault(ctx context.Context, mode crashMode, stop context.CancelFunc, workers *sync.WaitGroup) {
	switch mode {
	case modeClean, modeRefuse, modeImmediateExit, modeUncleanStop:
		return
	case modeGoroutinePanic:
		workers.Add(1)
		go runModeA(ctx, workers)
	case modeCallbackPanic:
		workers.Add(1)
		go runModeB(ctx, workers)
	case modeDataRace:
		workers.Add(1)
		go runModeD(ctx, workers)
	case modeMidHoldExit:
		workers.Add(1)
		go runMidHoldExit(ctx, stop, workers)
	case modeUnspecified:
		panic("BUG: fakecrash: unspecified crash mode reached startFault")
	}
}

func waitOrCancel(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func runModeA(ctx context.Context, workers *sync.WaitGroup) {
	defer workers.Done()
	if !waitOrCancel(ctx, modeADelay) {
		return
	}
	panic("BUG: fakecrash mode-a unrecovered goroutine panic")
}

func runModeB(ctx context.Context, workers *sync.WaitGroup) {
	defer workers.Done()
	if !waitOrCancel(ctx, modeBDelay) {
		return
	}
	guard := taskguard.New(Name, logger())
	task := guard.Task("callback", "fakecrash recovered-panic test callback continues")
	invokeRecoveredCallback(task)
}

func invokeRecoveredCallback(task taskguard.Task) {
	defer task.Contain(func() taskguard.Context {
		return taskguard.Context{Unit: Name, MessageType: "fakecrash-callback"}
	}, nil)
	panic("BUG: fakecrash mode-b recovered callback panic")
}

func runModeD(ctx context.Context, workers *sync.WaitGroup) {
	defer workers.Done()
	if !waitOrCancel(ctx, modeDDelay) {
		return
	}
	shared := new(int)
	start := make(chan struct{})
	var pair sync.WaitGroup
	pair.Add(2)

	go writeRaceSlot(start, shared, 0, &pair)
	go writeRaceSlot(start, shared, 1, &pair)

	close(start)
	pair.Wait()
	runtime.KeepAlive(shared)
}

func writeRaceSlot(start <-chan struct{}, shared *int, offset int, wg *sync.WaitGroup) {
	defer wg.Done()
	<-start
	for i := range raceIterations {
		*shared = i + offset
		runtime.Gosched()
	}
}

func runMidHoldExit(ctx context.Context, stop context.CancelFunc, workers *sync.WaitGroup) {
	defer workers.Done()
	if !waitOrCancel(ctx, midHoldExitDelay) {
		return
	}
	stop()
}
