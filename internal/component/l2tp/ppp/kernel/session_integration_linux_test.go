//go:build integration && linux

// Design: docs/research/l2tpv2-ze-integration.md -- kernel session reader shutdown

package kernel

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
)

// Real polled streams must wake on owner closure without peer traffic. Both
// readers get time to wait in the poller, so Close cannot finish by merely
// winning a race before either reader starts.
func TestKernelSessionCloseInterruptsReaders(t *testing.T) {
	control, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := unix.Close(control[1]); err != nil {
			t.Error(err)
		}
	})
	opened, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		if closeErr := unix.Close(control[0]); closeErr != nil {
			t.Error(closeErr)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := unix.Close(opened[1]); err != nil {
			t.Error(err)
		}
	})
	cfg := sessionTestConfig()
	cfg.ChanFD = control[0]
	cfg.UnitFD = opened[0]
	cfg.InterfaceName = "lo"
	identity, err := net.InterfaceByName("lo")
	if err != nil {
		t.Fatal(err)
	}
	sessionTestChannel(cfg).fd = cfg.ChanFD
	sessionTestUnit(cfg).info.fd = cfg.UnitFD
	sessionTestUnit(cfg).info.identity = ppp.SessionIdentity{InterfaceName: cfg.InterfaceName, NativeIndex: uint32(identity.Index)}
	started := make(chan struct{}, 2)
	ops := productionSessionOps()
	wrap := ops.wrap
	ops.wrap = func(fd int, name string) (io.ReadWriteCloser, error) {
		file, err := wrap(fd, name)
		if err != nil {
			return nil, err
		}
		reader, ok := file.(*interruptibleFDFile)
		if !ok {
			t.Fatalf("kernel reader has type %T, want *interruptibleFDFile", file)
		}
		reader.beforeRead = func() {
			started <- struct{}{}
		}
		return reader, nil
	}
	frames, handle, err := sessionTestNewSession(cfg, ops)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := handle.Close(); err != nil {
			t.Error(err)
		}
	})
	done := make(chan error, 2)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// Two lifetime readers own distinct physical streams and are joined below.
	for _, reader := range []io.Reader{frames.Control(), frames.Opened()} {
		go func() { var buffer [8]byte; _, err := reader.Read(buffer[:]); done <- err }()
	}
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("readers never started")
		}
	}
	select {
	case err := <-done:
		t.Fatalf("a reader returned with nothing to read: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	if err := handle.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		select {
		case err := <-done:
			if !errors.Is(err, errReadInterrupted) {
				t.Errorf("reader did not return through the interrupt: %v", err)
			}
		case <-ctx.Done():
			t.Fatal("reader remained blocked after owner close")
		}
	}
	if _, err := frames.Control().Write([]byte{1}); err == nil {
		t.Error("closed borrowed stream accepted a write")
	}
	if err := handle.Close(); err != nil {
		t.Errorf("repeated owner close: %v", err)
	}
}
