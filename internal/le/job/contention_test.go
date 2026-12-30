// Related: job.go -- the admission these tests drive from its entry point
//
// VALIDATES: spec-le-is-a-ze-binary AC-11 for internal/le/job/answer.go. Admission
// concerns CONTENTION. Equivalence therefore depends on what happens when two
// processes request the machine at the same time, not on one process's output.
// Every case runs REAL processes against one registry. This test binary
// re-execs itself, so each job has its own process and pid and races with its
// sibling.
// PREVENTS: a port that admits every session at once. A case verifies each of
// the five load-bearing properties. Each case failed when its property was
// removed.
//
// These tests do not wait for the clock. The shortest stall window is one
// minute. A case that needs a stalled holder changes the holder's log time with
// os.Chtimes instead of waiting for the window. Thus, the file runs in seconds
// and evaluates the same code as a real run.

package job

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
)

// helperMarker separates this test binary's own arguments from the ones that
// tell it to stand in for another session.
const helperMarker = "--"

// helperPoll is the interval at which a helper polls admission. This interval
// is the only change that a helper makes to the production path. The default is
// two seconds, which would delay a case that waits for a slot.
const helperPoll = 100 * time.Millisecond

// TestHelperAdmit is not a test case. It makes this binary act as another
// session. When invoked with a marker argument, it admits and runs one job and
// exits with the job's code.
//
// Every case that needs two concurrent jobs starts one of these helpers. A
// goroutine is insufficient because the entry is named for the PROCESS that
// holds it, and other processes must read the registry.
func TestHelperAdmit(t *testing.T) {
	args := helperArgs()
	if len(args) < 3 {
		return
	}

	root, label, argv := args[0], args[1], args[2:]
	adm, err := NewIn(root)
	if err != nil {
		t.Fatalf("helper admission: %v", err)
	}
	adm.Poll = helperPoll
	adm.Banner = helperPoll
	adm.Color = false

	_, code := adm.Run(label, argv, root, nil)
	os.Exit(code)
}

// helperArgs answers what this binary was told to stand in for, or nothing
// when it is running as an ordinary test.
func helperArgs() []string {
	for i, arg := range os.Args {
		if arg == helperMarker {
			return os.Args[i+1:]
		}
	}
	return nil
}

// TestOneJobRunsAndTheOtherWaits verifies serialization. When two sessions
// request the machine, one gets it. The other does not start until the first
// finishes.
//
// The two jobs run DIFFERENT commands, so sharing does not explain this
// behavior. The second job queued.
func TestOneJobRunsAndTheOtherWaits(t *testing.T) {
	root := fixtureRepo(t)
	order := filepath.Join(root, "tmp", "order")

	first := startHelper(t, root, "slow", "sh", "-c", record(order, "first-in")+"; sleep 1; "+record(order, "first-out"))
	waitForEntry(t, root, "slow")

	second, code := runHelper(t, root, "slow", nil, "sh", "-c", record(order, "second-in"))
	if code != 0 {
		t.Fatalf("the second job answered %d: %s", code, second)
	}
	if err := first.Wait(); err != nil {
		t.Fatalf("the first job: %v", err)
	}

	want := "first-in\nfirst-out\nsecond-in\n"
	if got := read(t, order); got != want {
		t.Errorf("the jobs ran in this order:\n%s\nwant:\n%s\nthe second did not wait for the first", got, want)
	}
}

// TestIdenticalWorkAttachesRatherThanQueueing verifies the sharing rule. A
// second session with the same label, tree and work key does not queue a
// duplicate. It follows the running job and uses that job's verdict.
//
// The test verifies three properties together because no single property
// proves attachment. The command runs ONCE, the follower receives the run's
// output, and the follower returns the run's exit code.
func TestIdenticalWorkAttachesRatherThanQueueing(t *testing.T) {
	root := fixtureRepo(t)
	ran := filepath.Join(root, "tmp", "ran")
	argv := []string{"sh", "-c", record(ran, "once") + "; echo THE-SHARED-OUTPUT; sleep 1; exit 3"}

	first := startHelper(t, root, "shared", argv...)
	waitForEntry(t, root, "shared")

	out, code := runHelper(t, root, "shared", nil, argv...)
	if err := first.Wait(); err == nil {
		t.Fatal("the first job answered 0, and this case needs its own 3 to be visible")
	}

	if code != 3 {
		t.Errorf("the follower answered %d, want the shared job's own 3", code)
	}
	if got := read(t, ran); got != "once\n" {
		t.Errorf("the command ran %q, want it to have run once: the follower ran its own copy", got)
	}
	if !strings.Contains(out, "THE-SHARED-OUTPUT") {
		t.Errorf("the follower's output is %q, want the shared run's output replayed into it", out)
	}
}

// TestAnAttachedTicketNamesTheHoldersEvidence verifies that a ticket which took
// another job's verdict says where that job wrote its evidence. The method is a
// real attach: a helper process holds the slot, and this process admits the
// same work and must follow it.
//
// An attached ticket that named no entry and no log made every caller that
// reports an attach (verify's attachedReport) publish a verdict with no
// evidence behind it. The verify test that caught it only saw the defect when
// its own two runs happened to race into an attach, so this case forces one.
func TestAnAttachedTicketNamesTheHoldersEvidence(t *testing.T) {
	detach(t)
	root := fixtureRepo(t)
	argv := []string{"sh", "-c", "sleep 1; exit 3"}

	holder := startHelper(t, root, "shared", argv...)
	waitForEntry(t, root, "shared")

	ticket, err := admission(t, root).Admit("shared", argv)
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	if err := holder.Wait(); err == nil {
		t.Fatal("the holder answered 0, and this case needs its own 3 to be visible")
	}
	if ticket.Kind != KindAttached {
		t.Fatalf("admission answered %s, want an attach to the running holder", ticket.Kind)
	}
	if ticket.Code != 3 {
		t.Errorf("the attached ticket carries %d, want the holder's own 3", ticket.Code)
	}
	if ticket.Entry == "" {
		t.Error("the attached ticket names no entry, so the holder is unreachable")
	}
	if !strings.HasPrefix(ticket.Log, JobsDir+"/") {
		t.Errorf("the attached ticket names log %q, want the holder's log under %s", ticket.Log, JobsDir)
	}
}

// TestDifferentWorkUnderOneLabelDoesNotShare verifies the sharing boundary and
// prevents the 2026-08-19 defect. A label names the TARGET, so two sessions
// that test different packages must each run their own job.
func TestDifferentWorkUnderOneLabelDoesNotShare(t *testing.T) {
	root := fixtureRepo(t)
	ran := filepath.Join(root, "tmp", "ran")

	first := startHelper(t, root, "pkg", "sh", "-c", record(ran, "package-a")+"; sleep 1")
	waitForEntry(t, root, "pkg")

	if _, code := runHelper(t, root, "pkg", nil, "sh", "-c", record(ran, "package-b")); code != 0 {
		t.Fatalf("the second job answered %d", code)
	}
	if err := first.Wait(); err != nil {
		t.Fatalf("the first job: %v", err)
	}

	if got := read(t, ran); !strings.Contains(got, "package-a") || !strings.Contains(got, "package-b") {
		t.Errorf("the two jobs left %q, want both: one took the other's verdict for its own", got)
	}
}

// TestAnUnreadableEntryCountsAsOccupied is FAIL CLOSED. An entry this package
// cannot parse is a job it cannot prove is gone, and reading "cannot parse" as
// "nothing is running" would admit every session at once.
func TestAnUnreadableEntryCountsAsOccupied(t *testing.T) {
	root := fixtureRepo(t)
	ran := filepath.Join(root, "tmp", "ran")
	entry := writeEntry(t, root, "corrupt", "PID=not-a-number\nSTATE=running\n")

	if waitingHelper(t, root, "probe", nil, "sh", "-c", record(ran, "admitted")) {
		t.Error("a job was admitted past an entry nothing can parse")
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the job ran: an unparseable entry was read as a free slot")
	}
	if _, err := os.Stat(entry); err != nil {
		t.Error("the unreadable entry was dropped while it was still inside the stall window")
	}
}

// TestAnUnreadableEntryIsDroppedOnceItIsOlderThanTheStallWindow retains the
// regression's original name. Age must NOT authorize dropping an unreadable
// foreign entry: repeated scans keep its capacity occupied and its files intact.
func TestAnUnreadableEntryIsDroppedOnceItIsOlderThanTheStallWindow(t *testing.T) {
	root := fixtureRepo(t)
	ran := filepath.Join(root, "tmp", "ran")
	holder := sleeper(t)
	entry, logPath := heldEntry(t, root, "corrupt", holder.Process.Pid)
	if err := os.WriteFile(entry, []byte("PID=not-a-number\nSTATE=running\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	age(t, entry)
	age(t, logPath)
	unchanged := preserveRegistryFiles(t, entry, logPath)

	out := observeQueue(t, root, "unreadable entry", "sh", "-c", record(ran, "admitted"))
	if !strings.Contains(out, filepath.Base(entry)) {
		t.Errorf("waiter did not identify the unreadable entry: %s", out)
	}
	if _, err := os.Stat(ran); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a job ran past the unreadable entry, or its marker cannot be inspected: %v", err)
	}
	if running, err := alive(t.Context(), holder.Process.Pid); err != nil || !running {
		t.Error("the unreadable entry's foreign process did not survive")
	}
	unchanged()
}

// TestAStalledHolderIsBrokenOnItsSilence retains the regression's original
// name. A real foreign process with an aged log must NOT be killed or lose its
// slot. Repeated queue observations and SIGINT exercise the real waiter loop.
func TestAStalledHolderIsBrokenOnItsSilence(t *testing.T) {
	root := fixtureRepo(t)
	ran := filepath.Join(root, "tmp", "ran")

	holder := sleeper(t)
	entry, logPath := heldEntry(t, root, "quiet-holder", holder.Process.Pid)
	age(t, logPath)
	unchanged := preserveRegistryFiles(t, entry, logPath)

	out := observeQueue(t, root, "has not grown for", "sh", "-c", record(ran, "admitted"))
	if running, err := alive(t.Context(), holder.Process.Pid); err != nil || !running {
		t.Error("the foreign quiet holder was killed")
	}
	if _, err := os.Stat(ran); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the waiter ran past an occupied slot, or its marker cannot be inspected: %v", err)
	}
	for _, want := range []string{"quiet-holder", "pid " + strconv.Itoa(holder.Process.Pid), filepath.Base(entry), filepath.Base(logPath), "quiet window", "holder kept occupied"} {
		if !strings.Contains(out, want) {
			t.Errorf("waiter omitted %q from its evidence: %s", want, out)
		}
	}
	_, silenceText, found := strings.Cut(out, " has not grown for ")
	if !found {
		t.Fatal("waiter reported no measured silence")
	}
	secondsText, _, found := strings.Cut(silenceText, "s")
	seconds, err := strconv.ParseInt(secondsText, 10, 64)
	if !found || err != nil {
		t.Fatalf("waiter reported unreadable silence %q: %v", silenceText, err)
	}
	if seconds < int64(2*StallDefault/time.Second) || seconds > int64(time.Since(fileTime(logPath))/time.Second) {
		t.Errorf("reported silence %ds does not match the aged log", seconds)
	}
	unchanged()

	// Only this test, which created the holder, ends it. The same registry must
	// then admit work without deleting the foreign entry or log.
	stop(t, holder)
	if out, code := runHelper(t, root, "probe", nil, "sh", "-c", record(ran, "admitted")); code != 0 {
		t.Fatalf("the owner ended the holder, but the queue did not advance: %d: %s", code, out)
	}
	if got := read(t, ran); got != "admitted\n" {
		t.Errorf("work after the holder ended = %q, want one admission", got)
	}
	unchanged()
}

// TestALongRunningHolderThatKeepsWritingIsLeftAlone verifies that age alone does
// not break an active holder. During the contention that this package manages,
// a legitimate run can take longer while it continues to write. A decision
// based only on elapsed time would kill that run.
func TestALongRunningHolderThatKeepsWritingIsLeftAlone(t *testing.T) {
	root := fixtureRepo(t)
	ran := filepath.Join(root, "tmp", "ran")

	holder := sleeper(t)
	// Running for an hour, and writing now: the job is slow, not wedged.
	entry, logPath := heldEntrySince(t, root, "slow-but-alive", holder.Process.Pid, time.Hour)
	touch(t, logPath)

	if waitingHelper(t, root, "probe", nil, "sh", "-c", record(ran, "admitted")) {
		t.Error("a job was admitted past a holder that is still producing output")
	}
	if running, err := alive(t.Context(), holder.Process.Pid); err != nil || !running {
		t.Error("the holder is gone: an hour of elapsed time was read as a reason to kill it")
	}
	if _, err := os.Stat(entry); err != nil {
		t.Error("the holder's entry was dropped, so its slot was broken on age")
	}
	stop(t, holder)
}

// TestADeadHoldersEntryIsReaped retains the regression's original name. A
// demonstrably dead process consumes no capacity, but its evidence stays intact.
func TestADeadHoldersEntryIsReaped(t *testing.T) {
	root := fixtureRepo(t)
	ran := filepath.Join(root, "tmp", "ran")

	gone := sleeper(t)
	pid := gone.Process.Pid
	stop(t, gone)

	entry, logPath := heldEntry(t, root, "crashed", pid)
	age(t, entry)
	age(t, logPath)
	unchanged := preserveRegistryFiles(t, entry, logPath)
	if out, code := runHelper(t, root, "probe", nil, "sh", "-c", record(ran, "admitted")); code != 0 {
		t.Fatalf("the job answered %d, want admission past a dead holder: %s", code, out)
	}
	if got := read(t, ran); got != "admitted\n" {
		t.Errorf("work after a dead holder = %q, want one admission", got)
	}
	unchanged()
}

// TestANestedJobRunsInsideItsParentsSlot verifies the rule that prevents a
// deadlock. A wrapped job runs wrapped stages. If an inner job queued, it would
// wait for a slot that its own parent holds.
func TestANestedJobRunsInsideItsParentsSlot(t *testing.T) {
	root := fixtureRepo(t)
	ran := filepath.Join(root, "tmp", "ran")

	// The parent is this test process, and it holds the one slot.
	parent, _ := heldEntry(t, root, "parent", os.Getpid())

	var tb textbuf.Buffer
	inherited := []string{tb.Str("ZE_RUN_JOB=").Str(parent).String()}
	if _, code := runHelper(t, root, "stage", inherited, "sh", "-c", record(ran, "admitted")); code != 0 {
		t.Fatalf("the nested job answered %d, want it run inside its parent's slot", code)
	}
	if got := read(t, ran); got != "admitted\n" {
		t.Errorf("the nested job left %q, want it to have run: it queued behind its own parent", got)
	}
	if _, err := os.Stat(parent); err != nil {
		t.Error("the nested job removed its parent's entry")
	}
}

// TestANestedJobWhoseParentHasFinishedIsAdmittedNormally is the boundary of
// the rule above: the variable is not the claim, the parent's ENTRY is. A job
// whose parent is gone is a heavy job with nothing in front of it.
func TestANestedJobWhoseParentHasFinishedIsAdmittedNormally(t *testing.T) {
	root := fixtureRepo(t)
	ran := filepath.Join(root, "tmp", "ran")

	holder := sleeper(t)
	blocker, logPath := heldEntry(t, root, "holder", holder.Process.Pid)
	touch(t, logPath)

	var tb textbuf.Buffer
	stale := []string{tb.Str("ZE_RUN_JOB=").Str(filepath.Join(root, JobsDir, "parent.99999.job")).String()}
	if admitted := waitingHelper(t, root, "stage", stale, "sh", "-c", record(ran, "admitted")); admitted {
		t.Error("a job whose parent entry is gone ran unadmitted while a slot was held")
	}
	if _, err := os.Stat(blocker); err != nil {
		t.Error("the holder's entry went missing")
	}
	stop(t, holder)
}

// TestTheJobsOwnExitCodeReachesTheCaller verifies AC-8 at the wrapper. A gate
// that fails with 3 must return 3 because internal/le/commit/actions.go blocks
// on 3 but treats 1 as a warning.
func TestTheJobsOwnExitCodeReachesTheCaller(t *testing.T) {
	root := fixtureRepo(t)
	for _, want := range []int{0, 1, 3, 125} {
		var tb textbuf.Buffer
		script := tb.Str("exit ").Int(int64(want)).String()
		if _, code := runHelper(t, root, "coded", nil, "sh", "-c", script); code != want {
			t.Errorf("a job that exited %d answered %d", want, code)
		}
	}
}

// TestMakesNoExecuteModesTakeNoSlot verifies the one route that skips admission.
// A wrapped recipe passes `$(MAKE) ...`, which GNU make runs even under -n.
// A dry run must not queue behind work it will never execute.
func TestMakesNoExecuteModesTakeNoSlot(t *testing.T) {
	root := fixtureRepo(t)
	ran := filepath.Join(root, "tmp", "ran")

	holder := sleeper(t)
	_, logPath := heldEntry(t, root, "holder", holder.Process.Pid)
	touch(t, logPath)

	dryRunEnv := []string{"MAKEFLAGS=n --no-print-directory"}
	if _, code := runHelper(t, root, "recipe", dryRunEnv, "sh", "-c", record(ran, "printed")); code != 0 {
		t.Fatalf("the no-execute job answered %d", code)
	}
	if got := read(t, ran); got != "printed\n" {
		t.Errorf("the no-execute job left %q, want it run through: it waited for a slot", got)
	}
	stop(t, holder)
}

// TestALabelThatIsNotAPathComponentIsRefused stops a job escaping the registry
// directory, which is the whole reason the label is restricted.
func TestALabelThatIsNotAPathComponentIsRefused(t *testing.T) {
	adm := &Admission{Root: t.TempDir(), Slots: 1, Stall: StallDefault}
	for _, label := range []string{"", "../escape", "a/b", "dotted.name"} {
		if _, err := adm.Admit(label, []string{"true"}); err == nil {
			t.Errorf("the label %q was accepted", label)
		}
	}
}

// TestAPolicyOutsideItsRangeIsRefusedRatherThanClamped keeps the two numbers a
// caller can get wrong from being silently replaced by numbers the caller did
// not type.
func TestAPolicyOutsideItsRangeIsRefusedRatherThanClamped(t *testing.T) {
	cases := []struct {
		name  string
		slots int
		stall time.Duration
	}{
		{"no slots at all queues every job for ever", 0, StallDefault},
		{"more slots than cores is not admission", 1 << 20, StallDefault},
		{"a quiet diagnostic window under the floor is refused", 1, time.Second},
		{"a quiet diagnostic window over the ceiling is refused", 1, 10 * time.Hour},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			adm := &Admission{Root: t.TempDir(), Slots: tc.slots, Stall: tc.stall}
			if err := adm.Validate(); err == nil {
				t.Error("the policy was accepted")
			}
		})
	}
}

// TestTheDocumentedKnobsReachThePolicy verifies the three environment names
// that native actions and ai/rules tell a session to use.
//
// A misspelled key fails SILENTLY. env.Get returns the empty string and the
// default remains in effect.
func TestTheDocumentedKnobsReachThePolicy(t *testing.T) {
	detach(t)

	t.Setenv("ZE_RUN_SLOTS", "1")
	t.Setenv("ZE_JOB_STALL_SECONDS", "900")
	t.Setenv("MAY_ATTACH", "0")
	env.ResetCache()

	adm, err := NewIn(t.TempDir())
	if err != nil {
		t.Fatalf("the policy was refused: %v", err)
	}
	if adm.Slots != 1 {
		t.Errorf("ZE_RUN_SLOTS=1 gave %d slots", adm.Slots)
	}
	if adm.Stall != 900*time.Second {
		t.Errorf("ZE_JOB_STALL_SECONDS=900 gave a %s window", adm.Stall)
	}
	if adm.MayAttach {
		t.Error("MAY_ATTACH=0 still shares another job's verdict")
	}

	if runtime.NumCPU() >= darwinSlotsMax+1 {
		const aboveDarwinCap = darwinSlotsMax + 1
		t.Setenv("ZE_RUN_SLOTS", strconv.Itoa(aboveDarwinCap))
		env.ResetCache()

		raised, err := NewIn(t.TempDir())
		if err != nil {
			t.Fatalf("ZE_RUN_SLOTS=%d was refused: %v", aboveDarwinCap, err)
		}
		if raised.Slots != aboveDarwinCap {
			t.Errorf("ZE_RUN_SLOTS=%d gave %d slots", aboveDarwinCap, raised.Slots)
		}
	}
}

// TestTheOlderStallSpellingStillReachesThePolicy pins the fourth name.
// ai/rules/git-safety.md tells readers to raise ZE_VERIFY_MAX_LOCK_AGE, so
// that instruction has to keep working after the rename.
//
// The canonical name is REMOVED rather than emptied. t.Setenv cannot unset.
// An empty value is not an absent one here. env.Get finds the canonical key in
// the cache holding "" and stops before it looks at the alias.
func TestTheOlderStallSpellingStillReachesThePolicy(t *testing.T) {
	detach(t)
	unset(t, "ZE_JOB_STALL_SECONDS")

	t.Setenv("ZE_VERIFY_MAX_LOCK_AGE", "1200")
	env.ResetCache()

	adm, err := NewIn(t.TempDir())
	if err != nil {
		t.Fatalf("the policy was refused: %v", err)
	}
	if adm.Stall != 1200*time.Second {
		t.Errorf("ZE_VERIFY_MAX_LOCK_AGE=1200 gave a %s window: the older spelling stopped working", adm.Stall)
	}
}

// TestAnUnreadableStallWindowIsRefusedRatherThanDefaulted prevents silent use
// of the default when the knob has an invalid value. A session that specifies a
// window must receive notice that its value was not accepted.
func TestAnUnreadableStallWindowIsRefusedRatherThanDefaulted(t *testing.T) {
	detach(t)

	t.Setenv("ZE_JOB_STALL_SECONDS", "half an hour")
	env.ResetCache()

	if _, err := NewIn(t.TempDir()); err == nil {
		t.Error("a stall window nothing can parse was accepted")
	}
}

// unset removes every spelling of one environment key for the length of a case.
// The cache is reset after the original environment has been restored.
func unset(t *testing.T, name string) {
	t.Helper()
	t.Cleanup(env.ResetCache)
	original := os.Environ()
	kept := env.Without(original, name)
	// Cleanup is LIFO; remove in reverse so equivalent spellings regain their order.
	for _, entry := range slices.Backward(original) {
		if len(kept) > 0 && entry == kept[len(kept)-1] {
			kept = kept[:len(kept)-1]
			continue
		}
		key, value, _ := strings.Cut(entry, "=")
		t.Setenv(key, value)
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unset %s: %v", key, err)
		}
	}
	env.ResetCache()
}

// TestAMalformedInvocationIsRefusedWithTheUsageCode pins the answer for a
// caller's own mistake. The code is 2, which matches the shell usage answer and
// distinguishes the mistake from a job failure.
func TestAMalformedInvocationIsRefusedWithTheUsageCode(t *testing.T) {
	cases := [][]string{
		{"walk"},
		{"run"},
		{"run", "label"},
		{"run", "label", "probe"},
		{"run", "label", "probe", "command"},
		{"run", "probe", "command", "true"},
	}

	for _, args := range cases {
		if payload, code := Answer(args); code != 2 || payload != nil {
			t.Errorf("`le job %v` answered (%v, %d), want no payload and 2", args, payload, code)
		}
	}
}

// TestReleaseRecordsTheVerdictWhereAFollowerFindsIt pins the write order of
// Release. The result exists when the entry is gone. Thus, an attacher that
// watches the entry disappear never loses the race.
func TestReleaseRecordsTheVerdictWhereAFollowerFindsIt(t *testing.T) {
	detach(t)
	root := fixtureRepo(t)
	adm := admission(t, root)

	ticket, err := adm.Admit("held", []string{"true"})
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	if ticket.Kind != KindClaimed {
		t.Fatalf("admission answered %s, want a claimed slot", ticket.Kind)
	}
	ticket.Release(3)

	if _, err := os.Stat(adm.abs(ticket.Entry)); err == nil {
		t.Error("the entry survived the release, so the slot is still held")
	}
	code, ok := adm.readResult(ticket.Entry)
	if !ok || code != 3 {
		t.Errorf("the release recorded (%d, %v), want the job's own 3", code, ok)
	}
}

// detach makes a case's own admission independent of the job this test binary
// is running inside.
//
// It is needed because the nesting rule WORKS. `./le test unit core` routes
// through internal/le/job/answer.go, which exports ZE_RUN_JOB. Thus, a test
// process that admits its own job finds a live parent entry and runs inside that slot.
// The helper processes are unaffected because their environment names nothing.
// A case that admits in-process has to say so.
//
// env.Get caches the environment once per process, so the cache is reset on
// both sides of the change.
func detach(t *testing.T) {
	t.Helper()
	unset(t, ParentKey)
	unset(t, RegistryDirKey)
}

// TestDetachRestoresTheParentSpellingOrder drives nested fixture cleanup through
// the admission reader, with two dotted spellings naming different parents.
func TestDetachRestoresTheParentSpellingOrder(t *testing.T) {
	unset(t, ParentKey)
	root := t.TempDir()
	first := writeEntry(t, root, "first", "LABEL=first\n")
	second := writeEntry(t, root, "second", "LABEL=second\n")
	t.Setenv("ze.run.job", first)
	t.Setenv("Ze.Run_Job", second)
	env.ResetCache()
	adm := admission(t, root)
	if label, nested, err := adm.insideParent(); err != nil || !nested || label != "second" {
		t.Fatalf("before detach: parent = (%q, %v), want second", label, nested)
	}

	t.Run("detached", func(t *testing.T) {
		detach(t)
		if label, nested, err := adm.insideParent(); err != nil || nested {
			t.Fatalf("detached admission still reads parent %q", label)
		}
	})

	if label, nested, err := adm.insideParent(); err != nil || !nested || label != "second" {
		t.Errorf("after cleanup: parent = (%q, %v), want second", label, nested)
	}
}

// VALIDATES: the child a claimed job starts reads that job's own entry as its
// parent, whatever spelling of ParentKey the caller's environment already
// carries.
// METHOD: the caller's environment names an earlier parent under the dotted
// spelling, which env.Get prefers to ZE_RUN_JOB: once an entry that is gone
// (a finished or reaped job), once a live one (the grandparent). The child's
// environment is installed as this process's, and insideParent must answer
// the claimed job's own label in both cases.
// PREVENTS: the verify-worktree functional deadlock, where every suite's
// re-executed child read the inherited dotted value instead of its parent's
// entry, found no parent, queued, and attached to its own parent's run, which
// waited for that child for its whole budget.
func TestAClaimedJobsChildRunsInsideThatJob(t *testing.T) {
	cases := []struct {
		name string
		// earlier answers the entry the caller's environment already names.
		earlier func(t *testing.T, root string) string
	}{
		{"gone", func(_ *testing.T, root string) string {
			return filepath.Join(root, JobsDir, entryName("verify", 1, entrySuffix))
		}},
		{"live", func(t *testing.T, root string) string {
			return writeEntry(t, root, "verify", "LABEL=verify\n")
		}},
	}
	for _, step := range cases {
		t.Run(step.name, func(t *testing.T) {
			unset(t, ParentKey)
			root := t.TempDir()
			adm := admission(t, root)
			own := writeEntry(t, root, "suite", "LABEL=suite\n")
			ticket := &Ticket{Label: "suite", Kind: KindClaimed, Entry: adm.rel(own)}
			inherited := []string{"PATH=/bin", ParentKey + "=" + step.earlier(t, root)}

			for _, pair := range adm.ChildEnviron(inherited, ticket) {
				if len(env.Without([]string{pair}, ParentKey)) == 0 {
					name, value, _ := strings.Cut(pair, "=")
					t.Setenv(name, value)
				}
			}
			env.ResetCache()

			if label, nested, err := adm.insideParent(); err != nil || !nested || label != "suite" {
				t.Errorf("the child's parent is (%q, %v), want the claimed suite", label, nested)
			}
		})
	}
}

// admission answers an admission over one fixture tree, polling fast enough
// for a test.
func admission(t *testing.T, root string) *Admission {
	t.Helper()
	return &Admission{
		Root: root, Slots: 1, Stall: StallDefault, Poll: helperPoll,
		Banner: helperPoll, ResultWait: 2 * time.Second, MayAttach: true,
		Out: os.Stdout, Err: os.Stderr,
	}
}

// startHelper starts one job in a process of its own and answers it, still
// running. The caller waits for it.
//
// It takes no environment of its own. Every case that starts a holder wants the
// deterministic one helperCommand builds, and a case that needs a variable set
// is the WAITER rather than the holder, so it reaches for runHelper.
func startHelper(t *testing.T, root, label string, argv ...string) *exec.Cmd {
	t.Helper()
	cmd := helperCommand(t, context.Background(), root, label, nil, argv)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start a helper: %v", err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	return cmd
}

// runHelper runs one job in a process of its own and answers what it printed
// and what it exited with.
func runHelper(t *testing.T, root, label string, environ []string, argv ...string) (string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cmd := helperCommand(t, ctx, root, label, environ, argv)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("run a helper: %v: %s", err, out)
	}
	return string(out), exit.ExitCode()
}

// waitingHelper runs one job that is expected NOT to be admitted, and reports
// whether it was admitted anyway.
//
// A job that is refused a slot waits for as long as the slot is held, which is
// for ever in a case that never releases it, so the wait is bounded here and
// the bound IS the assertion: a job still waiting when the bound expires is a
// job that was not admitted.
func waitingHelper(t *testing.T, root, label string, environ []string, argv ...string) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	cmd := helperCommand(t, ctx, root, label, environ, argv)
	return cmd.Run() == nil
}

// helperCommand builds the invocation that makes this test binary stand in for
// another session.
func helperCommand(t *testing.T, ctx context.Context, root, label string, environ, argv []string) *exec.Cmd {
	t.Helper()
	args := append([]string{"-test.run=^TestHelperAdmit$", helperMarker, root, label}, argv...)
	cmd := exec.CommandContext(ctx, os.Args[0], args...)
	cmd.Dir = root
	// Use a deterministic environment because the work key reads MAKEFLAGS. The
	// session that runs this test can itself run inside make.
	//
	// The slot count is pinned for the same reason. It is DERIVED from the
	// machine when nobody states it (defaultSlots), so a case that asserts
	// serialization would pass on a four-core box and fail on a thirty-two
	// core one. A case that wants more slots states its own value, which wins
	// because it is appended after this one.
	cmd.Env = append([]string{
		"MAKEFLAGS=", "ZE_RUN_SLOTS=1",
		"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"),
	}, environ...)
	return cmd
}

// record answers a shell fragment that appends one word to a file, which is
// how a case sees what ran and in what order.
//
// The file lives under tmp/, which the fixture tree ignores. A marker outside
// tmp/ would move the tree hash between one job's admission and the next. Two
// jobs that disagree about the tree never share.
func record(path, word string) string {
	var tb textbuf.Buffer
	return tb.Str("echo ").Str(word).Str(" >> ").Str(path).String()
}

// waitForEntry blocks until a job of this label holds a slot. A case can then
// start a second job against a registry that is occupied.
func waitForEntry(t *testing.T, root, label string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var tb textbuf.Buffer
		names, err := filepath.Glob(filepath.Join(root, JobsDir, tb.Str(label).Str(".*.job").String()))
		if err == nil && len(names) > 0 {
			return
		}
		time.Sleep(helperPoll)
	}
	t.Fatalf("no %s entry appeared: the first job never took its slot", label)
}

// writeEntry puts one fabricated entry in the registry and answers its path.
func writeEntry(t *testing.T, root, label, body string) string {
	t.Helper()
	dir := filepath.Join(root, JobsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("make the registry: %v", err)
	}
	path := filepath.Join(dir, entryName(label, os.Getpid()+1, entrySuffix))
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write an entry: %v", err)
	}
	return path
}

// heldEntry puts a complete, parseable entry in the registry for a process
// that is running, with a log beside it, and answers both paths.
func heldEntry(t *testing.T, root, label string, pid int) (string, string) {
	t.Helper()
	return heldEntrySince(t, root, label, pid, 0)
}

// heldEntrySince is heldEntry for a holder that started some time ago.
//
// A scan reads elapsed time from the STARTED field, not from the entry file's
// timestamps. Thus, a case about a long-running holder has to write it here. A
// case that aged the FILE instead would leave elapsed at zero. That case would
// pass against an implementation that breaks a slot on age.
func heldEntrySince(t *testing.T, root, label string, pid int, since time.Duration) (string, string) {
	t.Helper()
	dir := filepath.Join(root, JobsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("make the registry: %v", err)
	}

	logRel := filepath.Join(JobsDir, entryName(label, pid, logSuffix))
	var tb textbuf.Buffer
	tb.Str("LABEL=").Str(label).Byte('\n')
	tb.Str("PID=").Int(int64(pid)).Byte('\n')
	// The fixture names no process group. It owns only the sleeper PID, never
	// the test runner's group, including when it runs against the old breaker.
	tb.Str("PGID=0\n")
	tb.Str("TREE=").Str(TreeHash(root)).Byte('\n')
	tb.Str("KEY=fabricated\n")
	tb.Str("STARTED=").Int(time.Now().Add(-since).Unix()).Byte('\n')
	tb.Str("LOG=").Str(logRel).Byte('\n')
	tb.Str("STATE=running\n")
	tb.Str("CMD=sleep\n")

	path := filepath.Join(dir, entryName(label, pid, entrySuffix))
	if err := os.WriteFile(path, []byte(tb.String()), 0o644); err != nil {
		t.Fatalf("write an entry: %v", err)
	}
	logPath := filepath.Join(root, logRel)
	if err := os.WriteFile(logPath, []byte("working\n"), 0o644); err != nil {
		t.Fatalf("write a log: %v", err)
	}
	return path, logPath
}

// sleeper starts a process that does nothing and answers it. It stands in for
// a holder: a case needs a pid that is genuinely alive.
func sleeper(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "sleep", "120")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start a stand-in holder: %v", err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	return cmd
}

// stop ends a stand-in holder and reaps it.
func stop(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if cmd.Process == nil {
		return
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Logf("kill a stand-in holder: %v", err)
	}
	_ = cmd.Wait()
}

// age sets a file's timestamps two default stall windows back. This lets a
// case reach a stalled job without waiting out the window.
func age(t *testing.T, path string) {
	t.Helper()
	when := time.Now().Add(-2 * StallDefault)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatalf("age %s: %v", path, err)
	}
}

// touch moves a file's timestamps to now, which is what a job still producing
// output does to its log.
func touch(t *testing.T, path string) {
	t.Helper()
	now := time.Now()
	if err := os.Chtimes(path, now, now); err != nil {
		t.Fatalf("touch %s: %v", path, err)
	}
}

// read answers what a marker file holds, and nothing when there is none.
func read(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(path) //nolint:gosec // a path this test wrote
	if err != nil {
		return ""
	}
	return string(body)
}

// A job that waits carries a tree hash taken before its wait, and the holder it
// finds wrote one taken at its claim. Several sessions work this checkout, so
// something changes during almost every wait. Comparing the two recorded hashes
// answers "different tree" for two jobs doing identical work, and sharing stops
// happening for exactly the jobs it exists to serve.
func TestAWaiterMeasuresItsTreeAgainBeforeItDeclinesToShare(t *testing.T) {
	root := fixtureRepo(t)
	admission, err := NewIn(root)
	if err != nil {
		t.Fatalf("admission: %v", err)
	}
	held := entry{state: "running", label: "shared", key: "same-work", tree: TreeHash(root)}
	waited := &pending{
		label: "shared", key: "same-work", mayAttach: true,
		tree: "the-hash-this-job-took-before-it-waited", treeStale: true,
	}

	shared, err := admission.shares(waited, held)
	if err != nil {
		t.Fatalf("measure sharing inputs: %v", err)
	}
	if !shared {
		t.Fatal("a waiter did not share a running job doing its own work on its own tree")
	}
	if waited.tree != held.tree {
		t.Fatalf("the waiter still carries %q, want the tree it measured again", waited.tree)
	}
}

// The refresh above must not become a way in. A job whose work differs shares
// nothing whatever the tree says, and measuring the tree for it would spend
// three git calls per poll on an answer that is already no.
func TestADifferentWorkKeyDeclinesWithoutMeasuringTheTree(t *testing.T) {
	root := fixtureRepo(t)
	admission, err := NewIn(root)
	if err != nil {
		t.Fatalf("admission: %v", err)
	}
	held := entry{state: "running", label: "shared", key: "other-work", tree: TreeHash(root)}
	waited := &pending{
		label: "shared", key: "same-work", mayAttach: true,
		tree: "the-hash-this-job-took-before-it-waited", treeStale: true,
	}

	shared, err := admission.shares(waited, held)
	if err != nil {
		t.Fatalf("compare work keys: %v", err)
	}
	if shared {
		t.Fatal("a job shared a run of different work")
	}
	if !waited.treeStale {
		t.Fatal("the tree was measured for a job whose key had already answered no")
	}
}

// A job that did NOT wait holds a current hash. A holder on another tree is a
// holder judging something else, and that stays true after the change above.
func TestAJobThatDidNotWaitStillDeclinesAHolderOnAnotherTree(t *testing.T) {
	root := fixtureRepo(t)
	admission, err := NewIn(root)
	if err != nil {
		t.Fatalf("admission: %v", err)
	}
	held := entry{state: "running", label: "shared", key: "same-work", tree: "another-tree"}
	fresh := &pending{label: "shared", key: "same-work", mayAttach: true, tree: TreeHash(root)}

	shared, err := admission.shares(fresh, held)
	if err != nil {
		t.Fatalf("compare measured inputs: %v", err)
	}
	if shared {
		t.Fatal("a job shared a run judging a different tree")
	}
}

// TestAWaitingJobIsToldTheHoldersCurrentStage is AC-8 of
// spec-shared-machine-job-admission: a session that waits sees what the holder
// is DOING, refreshed as the holder moves on, and not only its name and a
// growing number.
//
// The waiter runs different work under the same label, so it queues rather
// than sharing the holder's verdict, which is the only state in which a banner
// is printed at all.
func TestAWaitingJobIsToldTheHoldersCurrentStage(t *testing.T) {
	root := fixtureRepo(t)
	ran := filepath.Join(root, "tmp", "ran")

	holder := startHelper(t, root, "staged",
		"sh", "-c", "echo '### Stage 3/26: verify lint/run'; sleep 2")
	waitForEntry(t, root, "staged")

	out, code := runHelper(t, root, "staged", nil, "sh", "-c", record(ran, "second"))
	if err := holder.Wait(); err != nil {
		t.Fatalf("the holder: %v", err)
	}
	if code != 0 {
		t.Fatalf("the waiting job answered %d", code)
	}

	if !strings.Contains(out, "waiting: staged running") {
		t.Fatalf("the waiter printed %q, want the banner it waits under", out)
	}
	if !strings.Contains(out, "### Stage 3/26: verify lint/run") {
		t.Errorf("the waiter printed %q, want the holder's current stage in it:"+
			" a name and an elapsed time cannot tell progress from a wedge", out)
	}
}

// TestTheReportedStageIsBoundedAndIsTheLastThingWritten covers the bounds of
// the line a waiting banner carries. The log it reads is unbounded and is
// written by another session, so every answer here is one this function must
// give without trusting its input.
func TestTheReportedStageIsBoundedAndIsTheLastThingWritten(t *testing.T) {
	long := strings.Repeat("x", progressLineMax+50)

	for _, test := range []struct {
		name string
		tail string
		want string
	}{
		{"nothing written", "", ""},
		{"whitespace only", "\n  \n\t\n", ""},
		{"one line, no newline", "### Stage 1/2: build", "### Stage 1/2: build"},
		{"the last of several", "first\nsecond\nthird\n", "third"},
		{"trailing blank lines are skipped", "third\n\n\n", "third"},
		{"a carriage return is not part of the line", "third\r\n", "third"},
		{"an over-long line is cut and says so", long + "\n", long[:progressLineMax] + "..."},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := lastLineOf([]byte(test.tail)); got != test.want {
				t.Errorf("lastLineOf(%q) = %q, want %q", test.tail, got, test.want)
			}
		})
	}
}

// TestOnlyTheTailOfAHoldersLogIsRead is the cost bound. A holder that has
// written for twenty minutes must not make one banner read twenty minutes of
// output, so the reader takes the end of the file and answers from that.
func TestOnlyTheTailOfAHoldersLogIsRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "holder.log")
	body := strings.Repeat("a line that is not the answer\n", 4096) + "### Stage 26/26: the last one\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write the log: %v", err)
	}

	if got := lastLine(path); got != "### Stage 26/26: the last one" {
		t.Errorf("lastLine = %q, want the end of a log far longer than the tail it reads", got)
	}
	if got := lastLine(filepath.Join(t.TempDir(), "absent.log")); got != "" {
		t.Errorf("lastLine of a log that is not there = %q, want no claim about progress", got)
	}
}

// TestALogFieldThatLeavesTheRegistryIsNotRead is the security boundary of the
// LOG field. Another session's process writes it, and three readers open what
// it names, so a path that escapes tmp/.ze-jobs would put a file this package
// never wrote into a waiting session's transcript.
func TestALogFieldThatLeavesTheRegistryIsNotRead(t *testing.T) {
	for _, test := range []struct {
		name  string
		field string
		want  string
	}{
		{"the shape a holder writes", "tmp/.ze-jobs/lint.42.log", "tmp/.ze-jobs/lint.42.log"},
		{"absent", "", ""},
		{"absolute", "/etc/shadow", ""},
		{"climbing out", "tmp/.ze-jobs/../../../etc/shadow", ""},
		{"a sibling of the registry", "tmp/ze-verify.log", ""},
		{"the registry directory itself", "tmp/.ze-jobs", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := registryLog(test.field); got != test.want {
				t.Errorf("registryLog(%q) = %q, want %q", test.field, got, test.want)
			}
		})
	}
}

// TestTheSlotCountIsDerivedFromTheMachineWhenNobodyStatesIt is what would have
// caught the 2026-09-05 revert: the Makefile that exported ZE_RUN_SLOTS was
// retired, the constant fallback of 1 took over, and a 32-core box ran one
// heavy job at a time for three weeks with nothing red.
//
// The second assertion is the discriminating one. The first would still pass
// against a hardcoded 1 on a single-core machine, so it is the machine's own
// share count that has to be checked against the answer.
func TestTheSlotCountIsDerivedFromTheMachineWhenNobodyStatesIt(t *testing.T) {
	detach(t)
	unset(t, "ZE_RUN_SLOTS")
	env.ResetCache()

	adm, err := NewIn(t.TempDir())
	if err != nil {
		t.Fatalf("the policy was refused: %v", err)
	}

	want := slotsFor(runtime.GOOS, runtime.NumCPU(), gotoolchain.CoresPerJob())
	if adm.Slots != want {
		t.Errorf("admission offered %d slots on %s (%d CPUs, %d cores/job), want %d",
			adm.Slots, runtime.GOOS, runtime.NumCPU(), gotoolchain.CoresPerJob(), want)
	}
	if runtime.NumCPU() >= 4 && adm.Slots < 2 {
		t.Errorf("admission offered %d slot(s) on a %d-core machine: the derived count reverted to a constant",
			adm.Slots, runtime.NumCPU())
	}
}

// TestSlotsForCapsDarwinAtTwoAndPreservesLinuxShares checks the OS-aware
// default slot derivation directly across workstation and server shapes.
//
// VALIDATES: slotsFor caps macOS defaults at darwinSlotsMax (2), preserves
// full core-share parallelism on Linux, and floors at SlotsMin.
// PREVENTS: macOS workstations oversubscribing under default admission or
// Linux servers losing core-share parallelism.
func TestSlotsForCapsDarwinAtTwoAndPreservesLinuxShares(t *testing.T) {
	const (
		goosLinux  = "linux"
		goosDarwin = "darwin"
	)
	tests := []struct {
		name        string
		goos        string
		cpus        int
		coresPerJob int
		want        int
	}{
		{name: "linux-32c-8cpj", goos: goosLinux, cpus: 32, coresPerJob: 8, want: 4},
		{name: "linux-16c-4cpj", goos: goosLinux, cpus: 16, coresPerJob: 4, want: 4},
		{name: "linux-non-four-quotient", goos: goosLinux, cpus: 6, coresPerJob: 2, want: 3},
		{name: "darwin-16c-4cpj", goos: goosDarwin, cpus: 16, coresPerJob: 4, want: 2},
		{name: "darwin-8c-2cpj", goos: goosDarwin, cpus: 8, coresPerJob: 2, want: 2},
		{name: "darwin-1c-1cpj", goos: goosDarwin, cpus: 1, coresPerJob: 1, want: 1},
		{name: "cpus-below-cores-per-job", goos: goosLinux, cpus: 1, coresPerJob: 4, want: SlotsMin},
		{name: "zero-cpus", goos: goosLinux, cpus: 0, coresPerJob: 4, want: SlotsMin},
		{name: "negative-cpus", goos: goosDarwin, cpus: -4, coresPerJob: 2, want: SlotsMin},
		{name: "zero-cores-per-job", goos: goosLinux, cpus: 4, coresPerJob: 0, want: SlotsMin},
		{name: "negative-cores-per-job", goos: goosDarwin, cpus: 16, coresPerJob: -1, want: SlotsMin},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := slotsFor(test.goos, test.cpus, test.coresPerJob); got != test.want {
				t.Errorf("slotsFor(%q, %d, %d) = %d, want %d",
					test.goos, test.cpus, test.coresPerJob, got, test.want)
			}
		})
	}
}

// The cases below are phase 2 of spec-verification-answers-one-agent: sharing
// is decided on the inputs a LABEL reads, not on the whole checkout. Nine
// sessions wrote this checkout on 2026-09-05, so the whole-tree hash almost
// never held still, and sixteen verify processes ran at once because a second
// identical lint could not share the first.
//
// PREVENTS the opposite failure, which is the expensive one: a lint verdict
// shared across a change that could have reddened it. Every input a lint
// verdict can depend on gets a case that asserts the fingerprint moves for it.

// TestLintShareSurvivesAnUnrelatedFile is AC-4. A journal row another session
// wrote while a lint runs is not an input lint reads, so the second lint still
// takes the first's verdict.
//
// Both jobs run the SAME command, so the work key cannot explain the outcome.
// The only thing that changed between the two admissions is the row.
func TestLintShareSurvivesAnUnrelatedFile(t *testing.T) {
	root := lintRepo(t)
	ran := filepath.Join(root, "tmp", "ran")
	argv := []string{"sh", "-c", record(ran, "once") + "; sleep 1; exit 3"}

	first := startHelper(t, root, LintLabel, argv...)
	waitForEntry(t, root, LintLabel)
	write(t, root, filepath.Join("plan", "journal", "a-row.md"), "| a defect another session met |\n")

	out, code := runHelper(t, root, LintLabel, nil, argv...)
	if err := first.Wait(); err == nil {
		t.Fatal("the holder answered 0, and this case needs its own 3 to be visible")
	}

	if code != 3 {
		t.Errorf("the second lint answered %d, want the holder's own 3: it did not share:\n%s", code, out)
	}
	if got := read(t, ran); got != "once\n" {
		t.Errorf("the lint command ran %q, want it to have run once: a journal row voided the share", got)
	}
}

// TestLintShareVoidedByAGoChange is AC-5, and it is the half that keeps AC-4
// honest. Go source IS an input a lint reads, so a tracked Go file that changed
// between the two admissions sends the second lint to the queue to run its own.
//
// Both jobs run the SAME command here too. If the fingerprint stopped seeing Go
// source, the second would attach and the marker file would hold one line.
func TestLintShareVoidedByAGoChange(t *testing.T) {
	root := lintRepo(t)
	ran := filepath.Join(root, "tmp", "ran")
	argv := []string{"sh", "-c", record(ran, "run") + "; sleep 1"}

	first := startHelper(t, root, LintLabel, argv...)
	waitForEntry(t, root, LintLabel)
	write(t, root, filepath.Join("core", "thing.go"), "package core\n\nvar Changed = 1\n")

	out, code := runHelper(t, root, LintLabel, nil, argv...)
	if code != 0 {
		t.Fatalf("the second lint answered %d: %s", code, out)
	}
	if err := first.Wait(); err != nil {
		t.Fatalf("the holder: %v", err)
	}

	if got := read(t, ran); got != "run\nrun\n" {
		t.Errorf("the lint command left %q, want it to have run twice: the second lint took a verdict reached before a Go file changed", got)
	}
}

// TestEveryInputTheLintLabelReadsVoidsItsShare walks each input a lint verdict
// can depend on and asserts the fingerprint moves for it.
//
// A lint loads Go packages, so an input reaches the verdict as Go source a pass
// type-checks, as the configuration that selects the passes, as the module
// definition the loader resolves against, or as a file a package embeds. A
// missing row here is a green that could not have been red.
func TestEveryInputTheLintLabelReadsVoidsItsShare(t *testing.T) {
	root := lintRepo(t)

	steps := []struct {
		name string
		do   func()
	}{
		{"a tracked Go file changes", func() {
			write(t, root, filepath.Join("core", "thing.go"), "package core\n\nvar Live = 1\n")
		}},
		{"an untracked Go file appears", func() {
			write(t, root, filepath.Join("core", "fresh.go"), "package core\n")
		}},
		{"an untracked Go file changes", func() {
			write(t, root, filepath.Join("core", "fresh.go"), "package core\n\nvar Fresh = 2\n")
		}},
		{"the lint configuration changes", func() {
			write(t, root, ".golangci.yml", "linters:\n  enable:\n    - errcheck\n")
		}},
		{"the module definition changes", func() {
			write(t, root, "go.mod", "module fixture\n\ngo 1.25\n")
		}},
		{"the module checksums change", func() {
			write(t, root, "go.sum", "example.com/a v1.0.0 h1:x=\n")
		}},
		{"the vendored module list changes", func() {
			write(t, root, filepath.Join("vendor", "modules.txt"), "# example.com/a v1.0.0\n")
		}},
		{"a file a Go package embeds changes", func() {
			write(t, root, filepath.Join("core", "data", "rows.json"), "[1]\n")
		}},
		{"a tracked Go file is deleted", func() {
			removeFile(t, root, filepath.Join("core", "thing.go"))
		}},
		{"the commit moves", func() {
			runGit(t, root, "add", ".")
			runGit(t, root, "commit", "--quiet", "-m", "a later commit")
		}},
	}

	seen := map[string]bool{fixtureInputHash(t, root, LintLabel): true}
	for _, step := range steps {
		step.do()
		got := fixtureInputHash(t, root, LintLabel)
		if seen[got] {
			t.Errorf("%s: the lint fingerprint did not move, so a second lint would take a verdict reached before it", step.name)
		}
		seen[got] = true
	}
}

// TestTheTreesTheLintLabelIgnoresDoNotVoidItsShare is the declaration itself,
// entry by entry: a file written under any of these trees leaves the
// fingerprint alone.
//
// The last write is what keeps the case from proving nothing. A fingerprint
// that answered a constant would pass every line above it.
func TestTheTreesTheLintLabelIgnoresDoNotVoidItsShare(t *testing.T) {
	root := lintRepo(t)
	before := fixtureInputHash(t, root, LintLabel)

	for _, tree := range lintIgnores {
		write(t, root, filepath.Join(tree, "a-session-wrote-this.md"), "a row\n")
		if got := fixtureInputHash(t, root, LintLabel); got != before {
			t.Errorf("a file under %s voided the lint share, and a lint reads nothing there", tree)
		}
	}

	write(t, root, filepath.Join("core", "a-session-wrote-this.md"), "a row\n")
	if fixtureInputHash(t, root, LintLabel) == before {
		t.Error("a file beside a Go package left the fingerprint alone, so the trees above prove nothing")
	}
}

// TestALabelThatDeclaresNoInputsIsFingerprintedOverTheWholeCheckout pins the
// default, which is the direction that fails closed. A label nobody described
// is measured over everything: it shares the least, and it is never wrong about
// what its work read.
func TestALabelThatDeclaresNoInputsIsFingerprintedOverTheWholeCheckout(t *testing.T) {
	root := lintRepo(t)
	const undeclared = "some-other-job"

	before := fixtureInputHash(t, root, undeclared)
	if want := TreeHash(root); before != want {
		t.Fatalf("InputHash for an undeclared label = %s, want the whole-checkout hash %s", before, want)
	}

	write(t, root, filepath.Join("plan", "journal", "a-row.md"), "a row\n")
	if fixtureInputHash(t, root, undeclared) == before {
		t.Error("an undeclared label held its fingerprint across a change, so it is not measuring the whole checkout")
	}
}

// lintRepo answers a fixture checkout holding one tracked Go file, which is the
// input the lint label's fingerprint is defined over.
func lintRepo(t *testing.T) string {
	t.Helper()
	root := fixtureRepo(t)

	write(t, root, filepath.Join("core", "thing.go"), "package core\n")
	runGit(t, root, "add", filepath.Join("core", "thing.go"))
	runGit(t, root, "commit", "--quiet", "-m", "a tracked Go file")
	return root
}

// removeFile deletes one file from a fixture tree.
func removeFile(t *testing.T, root, rel string) {
	t.Helper()
	if err := os.Remove(filepath.Join(root, rel)); err != nil {
		t.Fatalf("remove %s: %v", rel, err)
	}
}
