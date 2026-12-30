package job

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/diskspace"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: job admission checks free disk against DiskSoftBytes and
// DiskHardBytes before claiming a slot, triggers debounced cache relief when
// below soft floor, and fails closed with an operator error when free space
// remains below DiskHardBytes.
// PREVENTS: builds starting on a near-full volume and causing full-disk false
// reds or cache corruption.
func TestDiskGuardTriggersReliefAndRefusesBelowHardFloor(t *testing.T) {
	detach(t)

	const gib = diskspace.BytesPerGiB

	t.Run("above soft floor skips relief", func(t *testing.T) {
		reliefCalls := 0
		adm := &Admission{
			Root: t.TempDir(), Slots: 1, Poll: time.Millisecond, Banner: time.Hour,
			Stall: StallDefault, ResultWait: ResultWaitDefault, Unshared: true,
			DiskSoftBytes: 30 * gib,
			DiskHardBytes: 20 * gib,
			freeDisk:      func(string) (uint64, error) { return 40 * gib, nil },
			diskRelief: func(string, int64) error {
				reliefCalls++
				return nil
			},
		}
		ticket, err := adm.Admit("ok", []string{"le", "test"})
		if err != nil {
			t.Fatalf("Admit: %v", err)
		}
		if ticket.Kind != KindClaimed {
			t.Fatalf("Kind = %v, want KindClaimed", ticket.Kind)
		}
		ticket.Release(0)
		if reliefCalls != 0 {
			t.Fatalf("reliefCalls = %d, want 0", reliefCalls)
		}
	})

	t.Run("below soft floor runs debounced relief and admits if above hard", func(t *testing.T) {
		reliefCalls := 0
		free := uint64(25 * gib)
		adm := &Admission{
			Root: t.TempDir(), Slots: 1, Poll: time.Millisecond, Banner: time.Hour,
			Stall: StallDefault, ResultWait: ResultWaitDefault, Unshared: true,
			DiskSoftBytes: 30 * gib,
			DiskHardBytes: 20 * gib,
			freeDisk:      func(string) (uint64, error) { return free, nil },
			diskRelief: func(string, int64) error {
				reliefCalls++
				free = 32 * gib
				return nil
			},
		}
		ticket, err := adm.Admit("soft", []string{"le", "test"})
		if err != nil {
			t.Fatalf("Admit: %v", err)
		}
		ticket.Release(0)
		if reliefCalls != 1 {
			t.Fatalf("reliefCalls = %d, want 1", reliefCalls)
		}

		// Second call below soft floor is debounced.
		free = 25 * gib
		ticket2, err := adm.Admit("soft2", []string{"le", "test"})
		if err != nil {
			t.Fatalf("Admit 2: %v", err)
		}
		ticket2.Release(0)
		if reliefCalls != 1 {
			t.Fatalf("reliefCalls after debounce = %d, want 1", reliefCalls)
		}
	})

	t.Run("below hard floor after relief refuses with operator error", func(t *testing.T) {
		adm := &Admission{
			Root: t.TempDir(), Slots: 1, Poll: time.Millisecond, Banner: time.Hour,
			Stall: StallDefault, ResultWait: ResultWaitDefault, Unshared: true,
			DiskSoftBytes: 30 * gib,
			DiskHardBytes: 20 * gib,
			freeDisk:      func(string) (uint64, error) { return 15 * gib, nil },
			diskRelief:    func(string, int64) error { return nil },
		}
		_, err := adm.Admit("hard", []string{"le", "test"})
		if err == nil {
			t.Fatal("expected refusal below hard floor, got nil")
		}
		if _, ok := errors.AsType[*opererr.Error](err); !ok {
			t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
		}
		if !strings.Contains(err.Error(), "15.0G") {
			t.Fatalf("error = %q, want free space 15.0G mentioned", err.Error())
		}
	})
}
