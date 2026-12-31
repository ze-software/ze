// Design: docs/research/l2tpv2-ze-integration.md -- PPP descriptors and the runtime poller
// Related: docs/architecture/l2tp/followup-l2tp-call.md -- realm relay handoff (LAC role)
// Related: session.go -- session handle owns and interrupts the borrowed streams
// Related: relay_owned_unit_linux.go -- builds the stream over an original file

//go:build linux

package kernel

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

// errReadInterrupted is what an interruptible channel file returns from Read
// once InterruptRead ran. It is sticky: every later Read returns it too.
var errReadInterrupted = errors.New("ppp: channel read interrupted for a relay handoff")

// readInterruptDeadline is a read deadline that has always passed.
var readInterruptDeadline = time.Unix(1, 0)

// interruptibleFDFile is one PPP stream of a kernel session. A Read waits in
// the runtime poller, so a waiting reader holds no OS thread. Each line has two
// readers and Go ends a process at 10,000 threads, so readers that blocked in
// read(2) or poll(2) would end Ze below 5,000 lines.
//
// The poller needs a descriptor of its own. ppp_poll registers no waiter on a
// /dev/ppp file that is not attached to a channel or unit ("if (!pf) return
// 0;", drivers/net/ppp/ppp_generic.c), and epoll asks only once, when the
// descriptor is added. The original file comes from os.OpenFile, which adds it
// before the attach, so that registration never wakes a reader. reader is a
// duplicate made after the attach, and its registration does.
//
// Both descriptors name one open file description, and the kernel releases the
// channel or unit when the last of them closes. Close therefore closes reader
// first: os.File.Close wakes a polled Read and returns only after that Read
// left the descriptor. The close of the original file then stays the one that
// releases the PPP resource, which its owner waits for.
//
// Safe for concurrent use by one reader, writers and one closer.
type interruptibleFDFile struct {
	channel     *os.File // original file: writes, ioctls and custody
	reader      *os.File // pollable duplicate: reads only
	interrupted atomic.Bool
	closed      atomic.Bool
	// beforeRead runs at the start of each Read. Nil outside tests.
	beforeRead   func()
	closeChannel func() error
}

// newInterruptibleFDFile wraps the channel descriptor fd. The caller MUST
// NOT close fd after a successful call; Close releases it. On an error the
// caller still owns fd.
func newInterruptibleFDFile(fd int, name string) (io.ReadWriteCloser, error) {
	reader, err := openPolledReader(fd, name)
	if err != nil {
		return nil, err
	}
	channel := os.NewFile(uintptr(fd), name)
	return &interruptibleFDFile{channel: channel, reader: reader, closeChannel: channel.Close}, nil
}

// openPolledReader duplicates fd and registers the duplicate with the runtime
// poller. For /dev/ppp, fd MUST already be attached to its channel or unit. It
// refuses a file the poller cannot wait for, because each Read of one would
// hold a thread, and an unattached /dev/ppp file, whose reader would never wake.
func openPolledReader(fd int, name string) (*os.File, error) {
	if err := requireAttached(fd); err != nil {
		return nil, fmt.Errorf("ppp: %s: %w", name, err)
	}
	// O_NONBLOCK belongs to the open file description, so this sets it for the
	// duplicate too. ppp_write never waits, so writes do not change.
	if err := unix.SetNonblock(fd, true); err != nil {
		return nil, fmt.Errorf("ppp: %s: nonblocking mode: %w", name, err)
	}
	duplicate, err := duplicateSessionDescriptor(fd)
	if err != nil {
		return nil, fmt.Errorf("ppp: %s: reader descriptor: %w", name, err)
	}
	reader := os.NewFile(uintptr(duplicate), name+".reader")
	if err := reader.SetReadDeadline(time.Time{}); err != nil {
		return nil, errors.Join(fmt.Errorf("ppp: %s: the runtime poller cannot wait for this file: %w", name, err), reader.Close())
	}
	return reader, nil
}

// requireAttached refuses a /dev/ppp file with no channel or unit. ppp_poll
// answers no event at all for one, and always answers POLLOUT for an attached
// file, a dead one included.
func requireAttached(fd int) error {
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN | unix.POLLOUT}}
	for {
		_, err := unix.Poll(fds, 0)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return fmt.Errorf("poll before the first read: %w", err)
		}
		break
	}
	if fds[0].Revents == 0 {
		return errors.New("the file is not attached to a PPP channel or unit, so its reader would never wake")
	}
	return nil
}

// Read waits until the stream holds a frame or InterruptRead ran, then reads
// one frame. A channel that unregistered reads as io.EOF, and so does a unit
// with no channel.
func (f *interruptibleFDFile) Read(buf []byte) (int, error) {
	if f.beforeRead != nil {
		f.beforeRead()
	}
	n, err := f.reader.Read(buf)
	if err == nil {
		return n, nil
	}
	if f.interrupted.Load() {
		return 0, errReadInterrupted
	}
	return n, err
}

// InterruptRead wakes a waiting Read and makes every later Read return
// errReadInterrupted. Writes continue. Idempotent until Close, after which it
// returns os.ErrClosed.
func (f *interruptibleFDFile) InterruptRead() error {
	f.interrupted.Store(true)
	err := f.reader.SetReadDeadline(readInterruptDeadline)
	if err == nil {
		return nil
	}
	// A deadline on a closed os.File answers an internal error that does not
	// match os.ErrClosed, which is what callers look for.
	if f.closed.Load() {
		err = os.ErrClosed
	}
	return fmt.Errorf("ppp: waking the relay channel reader: %w", err)
}

// Write sends one frame on the channel.
func (f *interruptibleFDFile) Write(buf []byte) (int, error) {
	return f.channel.Write(buf)
}

// Close ends any Read, waits until it left the reader descriptor, and then
// closes the original file. See interruptibleFDFile for the order.
func (f *interruptibleFDFile) Close() error {
	wakeErr := f.InterruptRead()
	f.closed.Store(true)
	readerErr := f.reader.Close()
	return errors.Join(wakeErr, readerErr, closeOriginalSessionFile(f.closeChannel))
}

var _ readInterrupter = (*interruptibleFDFile)(nil)
