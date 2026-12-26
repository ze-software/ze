// VALIDATES: the job's memory budget covers the group and the host reserve.
// PREVENTS: three test workers exhausting the Mac before their timeout.

package job

import (
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestMemoryWatchReserve(t *testing.T) {
	for _, tc := range []struct {
		total, reserve uint64
	}{
		{16, 2}, {64, 8}, {128, 8},
	} {
		total := tc.total * bytesPerGiB
		available := tc.reserve * bytesPerGiB
		if err := checkReserve(total, available); err != nil {
			t.Fatalf("%d GiB available should meet the reserve on a %d GiB host: %v", tc.reserve, tc.total, err)
		}
		err := checkReserve(total, available-1)
		if err == nil || !strings.Contains(err.Error(), "reserve") {
			t.Fatalf("one byte under the %d GiB reserve: %v", tc.reserve, err)
		}
	}
}

func TestMemoryWatchGroupLimit(t *testing.T) {
	for _, tc := range []struct {
		watch memoryWatch
		gib   uint64
	}{
		{memoryWatch{}, 16},
		{memoryWatch{limit: MutationBytes}, 8},
	} {
		group := tc.gib * bytesPerGiB
		if err := tc.watch.checkGroup(group); err != nil {
			t.Fatalf("group at %d GiB: %v", tc.gib, err)
		}
		err := tc.watch.checkGroup(group + 1)
		if err == nil || !strings.Contains(err.Error(), "group") {
			t.Fatalf("children exceeded %d GiB in aggregate: %v", tc.gib, err)
		}
	}
}

func TestMemoryWatchMutationWorker(t *testing.T) {
	// Docker checks individual test binaries inside the container. An ordinary
	// host job only has an aggregate budget even if it runs a large test.
	if MutationTestBytes != 2*bytesPerGiB {
		t.Fatalf("worker limit %d bytes", MutationTestBytes)
	}
	if err := (memoryWatch{}).checkGroup(2*MutationTestBytes + 1); err != nil {
		t.Fatalf("ordinary tests inherited the mutation worker limit: %v", err)
	}
}

func TestMemoryWatchRejectsUnknownCapacity(t *testing.T) {
	if err := checkReserve(0, 0); err == nil {
		t.Fatal("a zero capacity disabled the host reserve")
	}
	if err := unreadMemory(syscall.EPERM); !errors.Is(err, syscall.EPERM) {
		t.Fatalf("denied probe lost the failure: %v", err)
	}
}

func TestMemoryWatchReadsItsOwnGroup(t *testing.T) {
	if size, err := sampleMemory(0); err != nil || size == 0 {
		t.Fatalf("self-test: %d bytes, %v", size, err)
	}
	group, err := sampleMemory(syscall.Getpgrp())
	if err != nil {
		t.Fatal(err)
	}
	if group == 0 {
		t.Fatalf("a live group including pid %d measured zero", os.Getpid())
	}
	if MemoryPoll != 250*time.Millisecond {
		t.Fatalf("poll interval %v", MemoryPoll)
	}
}
