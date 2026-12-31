//go:build integration && linux

// Design: docs/research/l2tpv2-ze-integration.md -- retained native PPP unit and birth fence

package kernel

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/test/userns"
)

// A real unit cannot be allocated again while its pending release retains the
// owner file. Both real poll-backed readers must nevertheless finish. Confirmed
// release then permits the same unit number, with none of the old birth alias.
// It runs in a user, network and mount namespace of its own (userns.Enter),
// whose root holds the CAP_NET_ADMIN Linux ppp_open requires of the opener;
// the unit and its pppN link live in that private network namespace.
func TestKernelNativeReleasePinsRealUnitBirth(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	channelFD, err := openDevPPP()
	if err != nil {
		t.Fatal(err)
	}
	unitFD, err := openDevPPP()
	if err != nil {
		if closeErr := unix.Close(channelFD); closeErr != nil {
			t.Error(closeErr)
		}
		t.Fatal(err)
	}
	transferred := false
	t.Cleanup(func() {
		if !transferred {
			if err := unix.Close(channelFD); err != nil {
				t.Error(err)
			}
			if err := unix.Close(unitFD); err != nil {
				t.Error(err)
			}
		}
	})
	unit, err := ioctlGetSetInt(unitFD, pppiocNewUnit, -1)
	if err != nil {
		t.Fatal(err)
	}
	// Linux ppp_read/ppp_poll return EOF for an unconnected unit unless demand
	// mode is set. PPPIOCSFLAGS is _IOW('t',89,int); SC_LOOP_TRAFFIC is 0x200.
	// Both values and that branch were read from the pinned Linux 7.3 source.
	if _, err := ioctlGetSetInt(unitFD, 0x40047459, 0x200); err != nil {
		t.Fatal(err)
	}
	// The control stream is a second quiet unit: a session's files are always
	// attached, and no peer sends a frame here.
	if _, err := ioctlGetSetInt(channelFD, pppiocNewUnit, -1); err != nil {
		t.Fatal(err)
	}
	if _, err := ioctlGetSetInt(channelFD, 0x40047459, 0x200); err != nil {
		t.Fatal(err)
	}
	cfg := sessionTestConfig()
	cfg.ChanFD, cfg.UnitFD, cfg.UnitNum = channelFD, unitFD, unit
	cfg.InterfaceName = fmt.Sprintf("ppp%d", unit)
	created, err := netlink.LinkByName(cfg.InterfaceName)
	if err != nil {
		t.Fatal(err)
	}
	sessionTestChannel(cfg).fd = cfg.ChanFD
	sessionTestUnit(cfg).info.fd = cfg.UnitFD
	sessionTestUnit(cfg).info.number = cfg.UnitNum
	sessionTestUnit(cfg).info.identity = ppp.SessionIdentity{InterfaceName: cfg.InterfaceName, NativeIndex: uint32(created.Attrs().Index)}
	// Both files are real units, and demand mode keeps both reads waiting.
	entered := make(chan int, 2)
	var physicalReaders []*interruptibleFDFile
	ops := productionSessionOps()
	wrap := ops.wrap
	ops.wrap = func(fd int, name string) (io.ReadWriteCloser, error) {
		stream, err := wrap(fd, name)
		if err != nil {
			return nil, err
		}
		reader, ok := stream.(*interruptibleFDFile)
		if !ok {
			t.Fatalf("native stream has type %T, want *interruptibleFDFile", stream)
		}
		reader.beforeRead = func() {
			entered <- fd
		}
		physicalReaders = append(physicalReaders, reader)
		return reader, nil
	}
	transferred = true
	frames, handle, err := sessionTestNewSession(cfg, ops)
	if err != nil {
		t.Fatal(err)
	}
	uncertain := errors.New("remote cleanup has no confirmed answer")
	seal := &birthTestSeal{tag: "kernel-release-proof-" + rand.Text()}
	seal.cause = uncertain
	var workers sync.WaitGroup
	var closeDone chan struct{}
	t.Cleanup(func() {
		// Wake/join even when a mutation deliberately breaks the close path.
		for _, reader := range physicalReaders {
			if err := reader.InterruptRead(); err != nil && !errors.Is(err, os.ErrClosed) {
				t.Error(err)
			}
		}
		seal.mu.Lock()
		seal.cause = nil
		seal.mu.Unlock()
		if err := handle.Close(); err != nil {
			t.Error(err)
		}
		if closeDone != nil {
			select {
			case <-closeDone:
			case <-time.After(3 * time.Second):
				t.Error("native Close worker did not stop during cleanup")
			}
		}
		workers.Wait()
		for _, reader := range physicalReaders {
			if err := reader.channel.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
				t.Error(err)
			}
			if err := reader.reader.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
				t.Error(err)
			}
		}
	})
	release, ok := handle.(ppp.NativeReleaseHandle)
	if !ok {
		t.Fatal("actual kernel owner does not support its release seal")
	}
	identity := handle.Identity()
	if err := release.BindNativeReleaseSeal(seal); err != nil {
		t.Fatal(err)
	}
	link, err := netlink.LinkByIndex(int(identity.NativeIndex))
	if err != nil {
		t.Fatal(err)
	}
	if link.Attrs().Name != identity.InterfaceName || link.Attrs().Alias != seal.tag {
		t.Fatalf("native birth does not match the admitted unit: %+v", link.Attrs())
	}
	results := make(chan error, 2)
	for _, reader := range []io.Reader{frames.Control(), frames.Opened()} {
		workers.Go(func() {
			var frame [8]byte
			_, err := reader.Read(frame[:])
			results <- err
		})
	}
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	seen := make(map[int]bool, 2)
	for range 2 {
		select {
		case fd := <-entered:
			seen[fd] = true
		case <-deadline.C:
			t.Fatal("real readers never started")
		}
	}
	if !seen[channelFD] || !seen[unitFD] {
		t.Fatalf("reads did not cover both distinct native streams: %v", seen)
	}
	select {
	case err := <-results:
		t.Fatalf("a native reader returned with nothing to read: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	closeResult := make(chan error, 1)
	closeDone = make(chan struct{})
	go func() {
		defer close(closeDone)
		closeResult <- handle.Close()
	}()
	select {
	case err := <-closeResult:
		if !errors.Is(err, uncertain) {
			t.Fatalf("pending release lost its cause: %v", err)
		}
	case <-deadline.C:
		t.Fatal("native Close did not wake both readers")
	}
	for range 2 {
		select {
		case err := <-results:
			if !errors.Is(err, errReadInterrupted) {
				t.Errorf("native reader did not wake through the interrupt: %v", err)
			}
		case <-deadline.C:
			t.Fatal("native reader remained blocked behind retained unit ownership")
		}
	}
	if !release.NativeReleasePending() {
		t.Fatal("pending native release discarded its owner")
	}
	contender, err := openDevPPP()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := unix.Close(contender); err != nil {
			t.Error(err)
		}
	})
	if _, err := ioctlGetSetInt(contender, pppiocNewUnit, unit); err == nil {
		t.Fatal("an unconfirmed remote cleanup allowed the PPP unit number to be reused")
	}
	link, err = netlink.LinkByIndex(int(identity.NativeIndex))
	if err != nil || link.Attrs().Alias != seal.tag || link.Attrs().Name != identity.InterfaceName {
		t.Fatalf("pending release lost its actual native unit or birth: link=%v, err=%v", link, err)
	}
	seal.mu.Lock()
	seal.cause = nil
	seal.mu.Unlock()
	if err := handle.Close(); err != nil {
		t.Fatal(err)
	}
	if release.NativeReleasePending() {
		t.Fatal("confirmed native release still reports a pending unit")
	}
	reused, err := ioctlGetSetInt(contender, pppiocNewUnit, unit)
	if err != nil || reused != unit {
		t.Fatalf("confirmed cleanup did not permit exact unit reuse: unit=%d, err=%v", reused, err)
	}
	replacement, err := netlink.LinkByName(identity.InterfaceName)
	if err != nil {
		t.Fatal(err)
	}
	if replacement.Attrs().Alias == seal.tag {
		t.Fatal("replacement unit inherited the old transport's native birth")
	}
}
