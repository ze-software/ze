// Design: docs/architecture/vrrp/vrrp-macvlan-vmac-dataplane.md -- a filter the firewall did not take
// Related: filterledger.go, filterretry.go -- the code under test

package vrrp

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

var errTestFirewallRefusal = errors.New("the firewall refused these tables")

const filterTestWait = 5 * time.Second

// withFilterPublish replaces the publish step of the three filters, and empties their
// state and ledgers when the test ends.
func withFilterPublish(t *testing.T, publish func(owner string, tables []firewall.Table) error) {
	t.Helper()
	accept, owner, backup := acceptFilterPublish, ownerFilterPublish, backupFilterPublish
	acceptFilterPublish = func(tables []firewall.Table) error { return publish(acceptFilterOwner, tables) }
	ownerFilterPublish = func(tables []firewall.Table) error { return publish(ownerFilterOwner, tables) }
	backupFilterPublish = func(tables []firewall.Table) error { return publish(backupFilterOwner, tables) }
	t.Cleanup(func() {
		acceptFilterPublish, ownerFilterPublish, backupFilterPublish = accept, owner, backup
	})
	emptyFiltersAtEnd(t)
}

func emptyFiltersAtEnd(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		clear(acceptFilterState)
		clear(ownerFilterState)
		clear(backupFilterState)
		clear(acceptFilterLedger.waiting)
		clear(ownerFilterLedger.waiting)
		clear(backupFilterLedger.waiting)
		select {
		case <-filterRetryWake:
		default:
		}
	})
}

// discardedDevices names the devices of a published backup table, in rule order.
func discardedDevices(tables []firewall.Table) []string {
	devices := []string{}
	for _, table := range tables {
		for _, chain := range table.Chains {
			for _, term := range chain.Terms {
				devices = append(devices, strings.TrimPrefix(term.Name, "discard-"))
			}
		}
	}
	return devices
}

// startFilterRetry runs the retry worker for the test.
func startFilterRetry(t *testing.T) *sim.FakeClock {
	t.Helper()
	clk := sim.NewFakeClock(time.Unix(0, 0).UTC())
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		filterRetryLoop(stop, clk)
	}()
	t.Cleanup(func() {
		close(stop)
		<-done
	})
	return clk
}

// VALIDATES: a filter that the firewall refused is published again by the running retry
// worker, with no event of the virtual router, and is not reported in place meanwhile.
// PREVENTS: a Backup that forwards frames sent to the virtual MAC until somebody else
// happens to apply the firewall.
func TestRefusedFilterIsPublishedAgain(t *testing.T) {
	answers := make(chan error, 1)
	published := make(chan []string, 1)
	withFilterPublish(t, func(_ string, tables []firewall.Table) error {
		published <- discardedDevices(tables)
		return <-answers
	})
	clk := startFilterRetry(t)

	answers <- errTestFirewallRefusal
	require.ErrorIs(t, setBackupFilter("vrrp:zv4-a", "zv4-a"), errTestFirewallRefusal)
	require.Equal(t, []string{"zv4-a"}, <-published)
	require.Empty(t, backupFilterState, "a refused entry must not read as in force")
	require.Equal(t, []string{"backup-discard"}, waitingFilters("vrrp:zv4-a"))

	require.True(t, clk.AwaitTimers(1, filterTestWait), "nothing tries the refused filter again")
	answers <- nil
	clk.Add(filterRetryFirst)
	select {
	case devices := <-published:
		require.Equal(t, []string{"zv4-a"}, devices)
	case <-time.After(filterTestWait):
		t.Fatal("the retry worker did not publish the refused filter")
	}
	require.Eventually(t, func() bool { return len(filterFaults()) == 0 }, filterTestWait, time.Millisecond)
	require.NoError(t, setBackupFilter("vrrp:zv4-a", "zv4-a"), "an entry in force is not published again")
}

// VALIDATES: the delay between two passes doubles up to its limit.
// PREVENTS: a permanent refusal that rewrites the firewall every second.
func TestFilterRetryPaceIsBounded(t *testing.T) {
	withFilterPublish(t, func(string, []firewall.Table) error { return errTestFirewallRefusal })
	require.Error(t, setBackupFilter("vrrp:zv4-a", "zv4-a"))
	<-filterRetryWake // The worker finds the change by itself, and a late signal would restart the pace.
	clk := startFilterRetry(t)

	for _, seconds := range []int{1, 2, 4, 8, 16, 30, 30} {
		require.True(t, clk.AwaitTimers(1, filterTestWait))
		due, armed := clk.NextTimer()
		require.True(t, armed)
		wait := due.Sub(clk.Now())
		require.Equal(t, time.Duration(seconds)*time.Second, wait)
		clk.Add(wait)
	}
}

// VALIDATES: one router's refused entry leaves the entries of the others in force, and
// they still change, during a retry too.
// PREVENTS: one bad entry that freezes the filter of every virtual router.
func TestRefusedEntryDoesNotTouchTheOtherRouters(t *testing.T) {
	inForce := []string{}
	withFilterPublish(t, func(_ string, tables []firewall.Table) error {
		devices := discardedDevices(tables)
		for _, device := range devices {
			if device == "zv4-bad" {
				return errTestFirewallRefusal
			}
		}
		inForce = devices
		return nil
	})

	require.NoError(t, setBackupFilter("vrrp:zv4-a", "zv4-a"))
	require.Error(t, setBackupFilter("vrrp:zv4-bad", "zv4-bad"))
	require.Equal(t, []string{"zv4-a"}, inForce)

	require.NoError(t, setBackupFilter("vrrp:zv4-b", "zv4-b"))
	require.Equal(t, []string{"zv4-a", "zv4-b"}, inForce)
	require.NoError(t, clearBackupFilter("vrrp:zv4-a"))
	require.Equal(t, []string{"zv4-b"}, inForce)

	retryWaitingFilters()
	require.Equal(t, []string{"zv4-b"}, inForce)
	require.Empty(t, waitingFilters("vrrp:zv4-b"))
	require.Equal(t, []string{"backup-discard"}, waitingFilters("vrrp:zv4-bad"))

	require.NoError(t, clearBackupFilter("vrrp:zv4-bad"), "a withdrawal works after a refusal")
	require.Empty(t, filterFaults())
}

// VALIDATES: a refused withdrawal is tried again. While another router keeps its entry
// the firewall keeps both, and the last router to leave takes the waiting one along.
// PREVENTS: a master that drops all the traffic for the virtual MAC, and a table that
// outlives every virtual router.
func TestRefusedWithdrawalIsTriedAgain(t *testing.T) {
	var refuse bool
	var last []firewall.Table
	withFilterPublish(t, func(_ string, tables []firewall.Table) error {
		last = tables
		if refuse {
			return errTestFirewallRefusal
		}
		return nil
	})
	require.NoError(t, setBackupFilter("vrrp:zv4-a", "zv4-a"))
	require.NoError(t, setBackupFilter("vrrp:zv4-b", "zv4-b"))

	refuse = true
	require.Error(t, clearBackupFilter("vrrp:zv4-a"))
	require.Contains(t, backupFilterState, "vrrp:zv4-a", "the firewall keeps the entry it did not remove")
	require.Equal(t, []string{"backup-discard"}, waitingFilters("vrrp:zv4-a"))

	refuse = false
	retryWaitingFilters()
	require.Equal(t, []string{"zv4-b"}, discardedDevices(last))
	require.Empty(t, filterFaults())

	require.NoError(t, setBackupFilter("vrrp:zv4-a", "zv4-a"))
	refuse = true
	require.Error(t, clearBackupFilter("vrrp:zv4-a"))
	refuse = false
	require.NoError(t, clearBackupFilter("vrrp:zv4-b"))
	require.Nil(t, last, "the last withdrawal leaves no table")
	require.Empty(t, filterFaults())
}

// VALIDATES: a retry publishes what the router wants now. A router that changed state
// after the failure gets no rule of its earlier state, and the owner filter goes only
// after the address does.
// PREVENTS: a retry that gives a rule back, or takes it away, on the wrong side of the
// address it governs.
func TestRetryFollowsTheStateChange(t *testing.T) {
	spec := testSpec()
	spec.IsOwner = true
	spec.Priority = ownerPriority
	spec.realAddresses = []netip.Addr{spec.VIPs[0]}
	in, _, clk := newTestInstance(t, spec)

	var refuse bool
	var steps []string
	withFilterPublish(t, func(owner string, tables []firewall.Table) error {
		if owner != ownerFilterOwner {
			return nil
		}
		step := "owner-filter-on"
		if tables == nil {
			step = "owner-filter-off"
		}
		if refuse {
			steps = append(steps, step+" refused")
			return errTestFirewallRefusal
		}
		steps = append(steps, step)
		return nil
	})
	in.deps.setOwnerFilter, in.deps.clearOwnerFilter = setOwnerFilter, clearOwnerFilter
	in.deps.installVIPs = func(string, string, []string) error {
		steps = append(steps, "install")
		return nil
	}
	in.deps.removeVIPs = func(string) { steps = append(steps, "remove") }

	refuse = true
	in.dispatch(fsm.Startup{Config: in.fsmConfig()})
	promoteToActive(t, in, clk)
	refuse = false
	in.dispatch(fsm.Shutdown{})
	retryWaitingFilters()
	require.Equal(t, []string{"owner-filter-on refused", "install", "remove", "owner-filter-off"}, steps)

	steps = nil
	in.dispatch(fsm.Startup{Config: in.fsmConfig()})
	promoteToActive(t, in, clk)
	refuse = true
	in.dispatch(fsm.Shutdown{})
	refuse = false
	in.dispatch(fsm.Startup{Config: in.fsmConfig()})
	promoteToActive(t, in, clk)
	retryWaitingFilters()
	require.Equal(t, []string{
		"owner-filter-on", "install",
		"remove", "owner-filter-off refused",
		"owner-filter-on", "install",
	}, steps)
	require.Empty(t, filterFaults())
}

// VALIDATES: a publish that the kernel did not answer keeps the entry and still waits,
// the same request publishes again, and a pass ends at the first missing answer.
// PREVENTS: a filter that reads as in force because it was asked for once, and a pass
// that waits out one deadline for each virtual router.
func TestUnansweredFilterStillWaits(t *testing.T) {
	var answer error
	publishes := 0
	withFilterPublish(t, func(string, []firewall.Table) error {
		publishes++
		return answer
	})

	answer = fmt.Errorf("late: %w", firewall.ErrKernelTimeout)
	require.Error(t, setBackupFilter("vrrp:zv4-a", "zv4-a"))
	require.Contains(t, backupFilterState, "vrrp:zv4-a", "the firewall keeps tables that nothing refused")
	require.Equal(t, []string{"backup-discard"}, waitingFilters("vrrp:zv4-a"))
	require.Error(t, setBackupFilter("vrrp:zv4-a", "zv4-a"))
	require.Equal(t, 2, publishes)

	require.Error(t, setBackupFilter("vrrp:zv4-b", "zv4-b"))
	publishes = 0
	retryWaitingFilters()
	require.Equal(t, 1, publishes)

	answer = nil
	publishes = 0
	retryWaitingFilters()
	require.Equal(t, 1, publishes, "one accepted publish confirms the whole set")
	require.Empty(t, filterFaults())
}

// filterTestBackend is a firewall dataplane that answers what the test says.
type filterTestBackend struct {
	answer func(desired []firewall.Table) error
}

func (b *filterTestBackend) Apply(desired []firewall.Table) error                 { return b.answer(desired) }
func (b *filterTestBackend) ListTables() ([]firewall.Table, error)                { return nil, nil }
func (b *filterTestBackend) Close() error                                         { return nil }
func (b *filterTestBackend) GetCounters(string) ([]firewall.ChainCounters, error) { return nil, nil }

func acceptAnyTables([]firewall.Table) error { return nil }

func loadFilterTestBackend(t *testing.T) *filterTestBackend {
	t.Helper()
	const name = "vrrp-filter-test"
	backend := &filterTestBackend{answer: acceptAnyTables}
	require.NoError(t, firewall.RegisterBackend(name, func() (firewall.Backend, error) { return backend, nil }))
	require.NoError(t, firewall.LoadBackend(name))
	emptyFiltersAtEnd(t)
	t.Cleanup(func() {
		backend.answer = acceptAnyTables
		_, err := firewall.ApplyTables(backupFilterOwner, nil)
		require.NoError(t, err)
		require.NoError(t, firewall.CloseBackend())
		require.NoError(t, firewall.UnregisterBackendForTest(name))
	})
	return backend
}

// VALIDATES: a VRRP table that the dataplane refuses does not stay in the firewall's
// registry, so the next reconcile of another owner succeeds.
// PREVENTS: one VRRP group that makes every later firewall commit fail.
func TestRefusedFilterLeavesTheFirewallUsable(t *testing.T) {
	backend := loadFilterTestBackend(t)
	backend.answer = func(desired []firewall.Table) error {
		for i := range desired {
			if desired[i].Name == backupFilterTableName {
				return errTestFirewallRefusal
			}
		}
		return nil
	}
	require.ErrorIs(t, setBackupFilter("vrrp:zv4-a", "zv4-a"), errTestFirewallRefusal)
	require.NoError(t, firewall.ApplyAll())
}

// VALIDATES: when the dataplane lost every table and the repair fails too, the filter of
// each virtual router waits, and one accepted publish settles them all.
// PREVENTS: a filter reported in force on a router whose kernel holds no rule.
func TestLostTablesMakeEveryRouterWait(t *testing.T) {
	backend := loadFilterTestBackend(t)
	require.NoError(t, setBackupFilter("vrrp:zv4-a", "zv4-a"))

	backend.answer = func([]firewall.Table) error {
		return sdk.RunningConfigLost(errTestFirewallRefusal, "", "")
	}
	require.ErrorIs(t, setBackupFilter("vrrp:zv4-b", "zv4-b"), errFilterTablesLost)
	require.Equal(t, []string{"backup-discard"}, waitingFilters("vrrp:zv4-a"))
	require.Equal(t, []string{"backup-discard"}, waitingFilters("vrrp:zv4-b"))

	backend.answer = acceptAnyTables
	retryWaitingFilters()
	require.Empty(t, filterFaults())
}

// VALIDATES: `show vrrp` and `ze doctor` name the filter that waits, the group, the
// effect and the answer, and a withdrawal that outlived its group names the device.
// PREVENTS: a router that breaks an RFC requirement while only the log says so.
func TestWaitingFilterIsVisible(t *testing.T) {
	require.NotNil(t, diagnostic.Lookup(codeVRRPFilterWaiting))
	withFilterPublish(t, func(string, []firewall.Table) error { return errTestFirewallRefusal })
	in, f, clk := newTestInstance(t, testSpec())
	eng := newEngine(clk, enginePlatform{}, f.deps())
	eng.instances[in.spec.Key()] = in
	require.Nil(t, in.snapshot().FiltersWaiting)

	require.Error(t, setBackupFilter(in.own, in.dev))
	require.Error(t, setBackupFilter("vrrp:zv4-gone", "zv4-gone"))
	require.Equal(t, []string{"backup-discard"}, in.snapshot().FiltersWaiting)

	findings, err := eng.answerDoctorCheck(filterWaitingCheckName)
	require.NoError(t, err)
	require.Len(t, findings, 2)
	require.Equal(t, codeVRRPFilterWaiting, findings[0].Code)
	require.Contains(t, findings[0].Message, "VRRP group uplink (VRID 10) on eth0 unit 0")
	require.Contains(t, findings[0].Message, "backup-discard")
	require.Contains(t, findings[0].Message, "forwards frames")
	require.Contains(t, findings[0].Message, errTestFirewallRefusal.Error())
	require.Contains(t, findings[1].Message, "device zv4-gone")
}
