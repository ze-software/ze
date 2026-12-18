package fibkernel

import (
	"bytes"
	"log/slog"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// VALIDATES: fib-kernel declares that it runs inside the daemon only, which is
// the field config validation (`process separate`), the process start and
// `ze doctor` read. It registers no CLI handler, so cli.Run refuses
// `ze plugin fib-kernel` with the reason and the fix.
// PREVENTS: a configuration that gives fib-kernel a process of its own being
// accepted, and the box then running with no route programmed.
func TestFIBKernelRunsInProcessOnly(t *testing.T) {
	reg := registry.Lookup(pluginName)
	require.NotNil(t, reg, "fib-kernel must be registered by init()")
	assert.True(t, reg.RunsInProcessOnly, "fib-kernel must declare RunsInProcessOnly")
	assert.Nil(t, reg.CLIHandler, "fib-kernel must leave the refusal of `ze plugin fib-kernel` to cli.Run")
}

// VALIDATES: the engine refuses a connection that carries no in-process bridge,
// which is what a separate process has (sdk.Plugin.IsInternal): it returns 1 at
// once, opens no route backend, and logs the problem, the doctor code and the
// endpoint to write.
// PREVENTS: a separate fib-kernel connecting, being counted as started, and
// programming nothing.
//
// The bound tells the guard from the fallthrough: without the guard the engine
// waits for the Stage 1 answer nobody sends on this pipe.
func TestFIBKernelEngineRefusesASeparateProcess(t *testing.T) {
	var opened atomic.Int32
	originalBackend := newFIBBackend
	newFIBBackend = func() routeBackend {
		opened.Add(1)
		return newMockBackend()
	}
	previousLogger := logger()
	t.Cleanup(func() {
		newFIBBackend = originalBackend
		setLogger(previousLogger)
	})
	var logged bytes.Buffer
	setLogger(slog.New(slog.NewTextHandler(&logged, nil)))

	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() {
		pluginEnd.Close() //nolint:errcheck // test cleanup
		engineEnd.Close() //nolint:errcheck // test cleanup
	})

	exited := make(chan int, 1)
	go func() { exited <- runFIBKernelPlugin(pluginEnd) }()

	select {
	case code := <-exited:
		assert.Equal(t, 1, code)
	case <-time.After(inertnessStage1Timeout):
		// Unblock the engine before the cleanup restores what it reads.
		engineEnd.Close() //nolint:errcheck // the test has failed already
		<-exited
		t.Fatal("the engine waits for a Stage 1 answer instead of refusing a separate process")
	}

	assert.Zero(t, opened.Load(), "a refused engine must open no route backend")
	assert.Contains(t, logged.String(), "level=ERROR")
	assert.Contains(t, logged.String(), "cannot run as a process of its own")
	assert.Contains(t, logged.String(), "code="+diagnostic.CodeDoctorPluginExternalUnsupported)
	assert.Contains(t, logged.String(), "bus { endpoint fib-kernel { internal fib-kernel; } }")
}
