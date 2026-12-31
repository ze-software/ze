//go:build linux

// Design: docs/research/l2tpv2-ze-integration.md -- PPP descriptors and the runtime poller

package kernel

import (
	"bytes"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func processThreads(t *testing.T) int {
	t.Helper()
	status, err := os.ReadFile("/proc/self/status")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(status)) {
		value, found := strings.CutPrefix(line, "Threads:")
		if !found {
			continue
		}
		count, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			t.Fatal(err)
		}
		return count
	}
	t.Fatal("/proc/self/status names no thread count")
	return 0
}

func polledPair(t *testing.T) (*interruptibleFDFile, int) {
	t.Helper()
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unix.Close(pair[1]) })
	stream, err := newInterruptibleFDFile(pair[0], "ppp-test")
	if err != nil {
		_ = unix.Close(pair[0])
		t.Fatal(err)
	}
	reader, ok := stream.(*interruptibleFDFile)
	if !ok {
		t.Fatalf("stream has type %T, want *interruptibleFDFile", stream)
	}
	return reader, pair[1]
}

// VALIDATES: a waiting PPP reader holds no OS thread, and each reader still
// gets its own frame. PREVENTS: Go ending Ze at 10,000 threads, which two
// blocked readers for each line reached below 5,000 lines.
func TestWaitingReadersHoldNoThreads(t *testing.T) {
	const readers = 400
	type result struct {
		index int
		frame []byte
		err   error
	}
	results := make(chan result, readers)
	streams := make([]*interruptibleFDFile, readers)
	peers := make([]int, readers)
	before := processThreads(t)
	for i := range readers {
		streams[i], peers[i] = polledPair(t)
		go func() {
			buffer := make([]byte, 16)
			n, err := streams[i].Read(buffer)
			results <- result{i, buffer[:n], err}
		}()
	}
	// sleep(no-signal): give spawned reader goroutines time to enter epoll wait before measuring process thread count
	time.Sleep(200 * time.Millisecond)
	if grown := processThreads(t) - before; grown > readers/10 {
		t.Errorf("%d waiting readers added %d threads", readers, grown)
	}
	for i, peer := range peers {
		if _, err := unix.Write(peer, []byte(strconv.Itoa(i))); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.After(10 * time.Second)
	for range readers {
		select {
		case got := <-results:
			if got.err != nil {
				t.Fatalf("reader %d: %v", got.index, got.err)
			}
			if !bytes.Equal(got.frame, []byte(strconv.Itoa(got.index))) {
				t.Fatalf("reader %d got the frame %q", got.index, got.frame)
			}
		case <-deadline:
			t.Fatal("a reader never woke for its frame")
		}
	}
	for _, stream := range streams {
		if err := stream.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// VALIDATES: when Close closes the original file, no other descriptor of the
// process names that open file any more, although a reader was waiting on one.
// PREVENTS: the owner recording the release of a PPP unit that a reader still
// holds.
func TestCloseReleasesTheReaderBeforeTheOriginalFile(t *testing.T) {
	for range 200 {
		stream, peer := polledPair(t)
		done := make(chan error, 1)
		go func() {
			var buffer [8]byte
			_, err := stream.Read(buffer[:])
			done <- err
		}()
		closeOriginal := stream.closeChannel
		stream.closeChannel = func() error {
			if err := closeOriginal(); err != nil {
				return err
			}
			// The peer of a socket pair is refused at once when the last
			// descriptor of the other end is gone.
			if _, err := unix.Write(peer, []byte{1}); !errors.Is(err, unix.ECONNREFUSED) {
				return errors.New("the original close was not the last one")
			}
			return nil
		}
		if err := stream.Close(); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if !errors.Is(err, errReadInterrupted) {
				t.Fatalf("the waiting Read returned %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Close did not end the waiting Read")
		}
	}
}

// VALIDATES: InterruptRead wins over a frame that waits, stays in force, and
// leaves writes working, as the relay handoff needs.
func TestInterruptReadIsStickyAndKeepsWrites(t *testing.T) {
	stream, peer := polledPair(t)
	if err := stream.InterruptRead(); err != nil {
		t.Fatal(err)
	}
	if _, err := unix.Write(peer, []byte("late")); err != nil {
		t.Fatal(err)
	}
	var buffer [8]byte
	for range 2 {
		if _, err := stream.Read(buffer[:]); !errors.Is(err, errReadInterrupted) {
			t.Fatalf("Read after InterruptRead = %v", err)
		}
	}
	if _, err := stream.Write([]byte("out")); err != nil {
		t.Fatalf("Write after InterruptRead: %v", err)
	}
	n, err := unix.Read(peer, buffer[:])
	if err != nil {
		t.Fatal(err)
	}
	if string(buffer[:n]) != "out" {
		t.Fatalf("the peer read %q", buffer[:n])
	}
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	if err := stream.InterruptRead(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("InterruptRead after Close = %v, want os.ErrClosed", err)
	}
}

// VALIDATES: a file the poller cannot wait for is refused, and stays open for
// its owner. PREVENTS: a silent return to one blocked thread for each reader.
func TestUnpollableFileIsRefused(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "unpollable-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	stream, err := newInterruptibleSessionFile(file, "ppp-test", file.Close)
	if err == nil {
		_ = stream.Close()
		t.Fatal("a regular file was accepted as a PPP stream")
	}
	if _, err := file.Stat(); err != nil {
		t.Fatalf("the refused file was closed: %v", err)
	}
}
