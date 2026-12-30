// Design: docs/architecture/core-design.md -- admission for heavy jobs in a shared checkout
// Detail: registry.go -- the entry that IS the claim, and the scan that reads every one of them
// Detail: attach.go -- what a second asker does instead of running the same job twice
// Detail: treehash.go -- the fingerprint of the tree a job judges
// Detail: jobkey.go -- the fingerprint of the work a job does
// Detail: prune.go -- what removes the receipts and the files of dead jobs
// Detail: central.go -- the unshared hold the dispatcher takes for every heavy le line
//
// Package job determines whether each heavy job runs now.
//
// Several Claude sessions and their subagents use one checkout on one machine.
// Each heavy target uses resources allocated for the WHOLE box. A Go test run
// uses a quarter of the cores. golangci-lint uses one worker per core. If two
// sessions start a heavy job at the same time, they oversubscribe the machine
// until it stops responding. This problem was reported on 2026-08-17 with
// three concurrent sessions and "running the linting by hand can cause the
// machine to freeze".
//
// The command in answer.go and native library callers use this same registry.
//
// Five properties define the design. If one property is removed, the
// 2026-08-17 failure can occur again.
//
//   - A REGISTRY, not a lock. tmp/.ze-jobs/<label>.<pid>.<claim>.job contains
//     one FIELD=VALUE line per field. Its holder removes its entry at release.
//     Waiters ignore demonstrably dead work without deleting its evidence.
//
//   - FAIL CLOSED. An unreadable entry or an unsuccessful process query counts
//     as OCCUPIED regardless of age. Unknown work is never a free slot.
//
//   - ATTACH on identical work. Serialization alone would make eight sessions
//     wait for eight runs of the same work. If a second asker's label, tree,
//     and work key match a running job, it follows that job's log and uses its
//     exit code. One run supplies both answers.
//
//   - Observe foreign holders without changing them. A quiet holder keeps its
//     slot. Its log's modification time supplies a silence diagnostic, never
//     authority to signal a process or remove its files.
//
//   - NESTING. A wrapped job can run wrapped stages. For example, a verify
//     holds a slot and then runs a lint that is also wrapped. If the inner job
//     waited for the slot held by its parent, neither job would release it.
//     Therefore, a job whose parent entry is still present runs INSIDE the
//     parent's slot.
//
// The library is primary, and the command is secondary. `le job run` is one
// caller. Another caller is a launcher that must build a binary before it can
// execute the binary.
//
// The launcher gets a slot and builds the binary. It releases the slot before
// it executes the binary. Two sessions can both find bin/ze missing and start a
// 630-package build. This oversubscription is what the package prevents. A
// fresh checkout or the first command after a clean has this risk.
package job

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/gaterun"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// The registry's paths, all relative to the checkout root. They are relative
// because the shell half writes them relative and a follower has to open what
// a holder wrote, whichever half wrote it.
const (
	// JobsDir holds one entry, one log and one result per job that held a
	// slot, and one waiter record per job that is waiting for one.
	JobsDir = "tmp/.ze-jobs"
	// lockName serializes the scan-and-claim. It is the ONE lock here, and it
	// is held for the length of a directory scan rather than for the length of
	// a job.
	lockName = ".registry.lock"
	// DurationFile records how long each job took and how long it waited for
	// its slot, one tab-separated line per released claim (appendDuration
	// names the columns). A waiting session reads it to say what the previous
	// run of this label cost.
	DurationFile = "tmp/.ze-verify-duration.txt"
)

// These are the bounds and default for the informational quiet window.
// It measures log silence, never permission to stop work or free capacity.
const (
	StallMin     = 60 * time.Second
	StallMax     = 3600 * time.Second
	StallDefault = 1800 * time.Second
)

// SlotsMin is the least useful number of slots. Zero would queue every job for
// ever, so it is refused rather than clamped.
const SlotsMin = 1

// darwinSlotsMax caps the default admitted job count on macOS. A macOS host is
// an interactive workstation running editors, browsers, multiple sessions, and
// out-of-slot post-edit hooks, so capping default admitted jobs at two keeps
// the box responsive while leaving Linux servers (claude) at
// runtime.NumCPU() / gotoolchain.CoresPerJob(). ZE_RUN_SLOTS still overrides
// explicitly on any OS.
const darwinSlotsMax = 2

// slotsFor derives the default admitted job count for a host operating system,
// CPU count, and per-job core share. It always returns at least SlotsMin and
// caps macOS defaults at darwinSlotsMax.
func slotsFor(goos string, cpus, coresPerJob int) int {
	if coresPerJob < 1 {
		return SlotsMin
	}
	slots := cpus / coresPerJob
	if slots < SlotsMin {
		return SlotsMin
	}
	if goos == "darwin" && slots > darwinSlotsMax {
		return darwinSlotsMax
	}
	return slots
}

// defaultSlots answers how many admitted jobs this machine runs at once, and
// never fewer than one.
//
// The number is DERIVED rather than chosen: every heavy job in this repository
// is already capped at one share of the cores (gotoolchain.CoresPerJob, which
// sets GOMAXPROCS for a test run and -j for a lint run), so a Linux server
// holds as many jobs as it holds shares (four on the 32-core development box),
// while macOS caps the default at darwinSlotsMax to keep an interactive
// workstation responsive. ZE_RUN_SLOTS overrides explicitly on any OS.
//
// It was a constant 1 until 2026-09-05, which is what the Makefile left behind
// when ZE_RUN_SLOTS stopped being exported: eight sessions then queued for a
// box running at a quarter of its capacity, and a queue nobody believes in is
// the thing sessions route around. Measured that day: two `./le go lint
// run` invocations waited thirteen minutes behind one holder on an otherwise
// idle machine.
func defaultSlots() int {
	return slotsFor(runtime.GOOS, runtime.NumCPU(), gotoolchain.CoresPerJob())
}

// slotsDefaultText spells defaultSlots for the environment registry, which
// documents every knob as text.
func slotsDefaultText() string {
	var tb textbuf.Buffer
	return tb.Int(int64(defaultSlots())).String()
}

// The intervals a waiting job runs on.
const (
	// PollDefault is how often a waiting job re-checks the registry.
	PollDefault = 2 * time.Second
	// BannerDefault is how often a waiting job repeats its banner. A twenty
	// minute wait at the poll interval would otherwise put 600 identical lines
	// into an agent's context.
	BannerDefault = 30 * time.Second
	// ResultWaitDefault is how long an attacher waits for the result of the
	// job it followed, after that job's output has ended.
	ResultWaitDefault = 10 * time.Second
	// lockWait limits the wait for the registry lock. If the wait expires, the
	// process cannot inspect the registry. Therefore, it does not admit a job.
	lockWait = 10 * time.Second
	// lockRetry is how often the registry lock is re-tried inside that wait.
	lockRetry = 50 * time.Millisecond
)

// The keys the run-time knobs are read under. Two carry the spelling ai/rules
// documents, so a session following it reaches the same value.
const (
	// SlotsKey is how many admitted jobs run at once.
	SlotsKey = "ze.run.slots"
	// StallKey is the informational quiet window, in seconds.
	StallKey = "ze.job.stall.seconds"
	// ParentKey names the entry of the job this one runs inside. A wrapper
	// exports it, and a job that finds it runs in its parent's slot.
	ParentKey = "ze.run.job"
	// AttachKey identifies the caller's opt-out from sharing. It has no ze prefix
	// because ai/rules and plan/journal already instruct a caller to export
	// MAY_ATTACH. A second spelling would cause the documented spelling to have
	// no effect.
	AttachKey = "may.attach"
)

// typeString is the env registry's word for a free-text value.
const typeString = "string"

// typeInt is the env registry's word for a number.
const typeInt = "int"

var slotsEntry = env.MustRegister(env.EnvEntry{
	Key:  SlotsKey,
	Type: typeInt,
	// Derived from this machine rather than written here, because the registry
	// default and the value NewIn falls back to are one fact: a literal would
	// disagree with defaultSlots on every machine whose core count is not the
	// development box's.
	Default:     slotsDefaultText(),
	Description: "how many admitted jobs run at once on this machine",
	// Private keeps the key out of `ze env list`. It is a build-host knob and
	// an operator has nothing to do with it.
	Private: true,
})

var stallEntry = env.MustRegister(env.EnvEntry{
	Key:         StallKey,
	Type:        typeInt,
	Default:     "1800",
	Description: "seconds of log silence before the waiting banner adds a quiet diagnostic; never stops a job",
	// The existing alias selects the same informational window.
	Aliases: []string{"ZE_VERIFY_MAX_LOCK_AGE"},
	Private: true,
})

var parentEntry = env.MustRegister(env.EnvEntry{
	Key:         ParentKey,
	Type:        typeString,
	Default:     "",
	Description: "the registry entry of the job this process runs inside",
	Private:     true,
})

var attachEntry = env.MustRegister(env.EnvEntry{
	Key:         AttachKey,
	Type:        typeString,
	Default:     "1",
	Description: "whether this job may take a running job's verdict instead of running its own",
	Private:     true,
})

// ErrLabel says the label would not be a path component under the registry
// directory. A separator or a dot in a label is how a job escapes it.
var ErrLabel = errors.New("a label is [A-Za-z0-9_-] and nothing else")

// ErrNoCommand says the caller named no command to run.
var ErrNoCommand = errors.New("a job needs a command to run")

// Admission manages the registry and its policy for one checkout.
//
// NOT safe for concurrent use. Each job entry is named for the process that
// holds it. Therefore, two goroutines that request admission at the same time
// would write one entry. This package coordinates PROCESSES, so the registry
// is on disk.
type Admission struct {
	// Root is the checkout the registry lives under.
	Root string
	// Slots specifies the maximum number of jobs that can run at the same time.
	Slots int
	// Stall specifies when the waiting banner diagnoses log silence.
	// A holder remains occupied after this interval.
	Stall time.Duration
	// Poll is how often a waiting job re-checks the registry.
	Poll time.Duration
	// Banner is how often a waiting job repeats what it is waiting for.
	Banner time.Duration
	// ResultWait is how long an attacher waits for the verdict of the job it
	// followed.
	ResultWait time.Duration
	// MayAttach permits this job to use the verdict of a running job. A caller
	// that requires an independent answer sets it to false. This setting causes
	// a duplicate run and does not use a shared verdict.
	MayAttach bool
	// Unshared makes a claim that shares in neither direction, for a caller
	// whose action never agreed that another run's verdict is its own (Hold).
	// It attaches to nothing, whatever MayAttach says. Nothing attaches to it:
	// its entry records the tree as Unknown, which shares matches against
	// nothing, so its inputs are not fingerprinted at all. It writes no
	// progress log and no receipt, because only a follower reads either, and
	// its entry names no log, so a waiter reports no log silence about it.
	//
	// MayAttach alone cannot say this: a caller that sets it to false still
	// fingerprints and logs, so that others can share its run.
	Unshared bool
	// OwnProcessGroup requests noninteractive operation with stdin closed.
	// All streamed commands now have a private group for memory enforcement.
	OwnProcessGroup bool
	watch           memoryWatch
	// FastLane admits lightweight single-package unit tests onto a dedicated
	// 1-slot lane (LANE=fast) so they do not queue behind multi-minute lint or
	// multi-package jobs occupying the general Slots pool.
	FastLane bool
	// RegistryDir overrides the directory holding job entries and waiter
	// records (ZE_JOB_REGISTRY_DIR). Empty uses Root/tmp/.ze-jobs (which
	// EnsureHostRegistry links to the shared per-user host directory).
	RegistryDir string
	// DiskSoftBytes and DiskHardBytes enforce free disk space floors before
	// admission. Zero disables the respective check (default on struct
	// literals in tests; NewIn populates 30 GiB / 20 GiB).
	DiskSoftBytes uint64
	DiskHardBytes uint64
	freeDisk      func(string) (uint64, error)
	diskRelief    DiskReliefFunc
	fifoGrace     time.Duration
	// Out is where the job's output goes, a followed job's replayed log
	// included.
	Out io.Writer
	// Err receives every banner. A command's ANSWER is a payload on stdout, and
	// the caller can pipe it. A progress line on stdout would become part of the
	// document.
	Err io.Writer
	// Color controls whether banners contain ANSI sequences. The shell half
	// always emitted them. This implementation emits them only for a terminal
	// because a follower replays a log that would otherwise contain them.
	Color bool
}

// New answers the admission for the checkout this process runs in, with the
// policy the environment states.
func New() (*Admission, error) {
	root, err := lepath.Root()
	if err != nil {
		return nil, err
	}
	return NewIn(root)
}

// NewIn returns the admission manager for one named checkout. Tests use it,
// as do tools that already know their root.
//
// Values outside the permitted range cause an error and are not clamped.
// The quiet window changes diagnostics only, never a holder's capacity.
func NewIn(root string) (*Admission, error) {
	adm := &Admission{
		Root:          root,
		Slots:         env.GetInt(slotsEntry.Key, defaultSlots()),
		Stall:         stallWindow(),
		Poll:          PollDefault,
		Banner:        BannerDefault,
		ResultWait:    ResultWaitDefault,
		MayAttach:     attachAllowed(),
		RegistryDir:   env.Get(registryDirEntry.Key),
		DiskSoftBytes: diskBytesFromGiB(env.GetInt(diskSoftEntry.Key, DefaultDiskSoftGiB)),
		DiskHardBytes: diskBytesFromGiB(env.GetInt(diskHardEntry.Key, DefaultDiskHardGiB)),
		Out:           os.Stdout,
		Err:           os.Stderr,
		Color:         terminal(os.Stderr),
	}
	if err := adm.Validate(); err != nil {
		return nil, err
	}
	return adm, nil
}

// stallWindow returns the informational quiet window specified by the
// environment, accepting its existing spellings. The alias is read explicitly
// because env.Get on the canonical key does not read the alias.
//
// A value that is not a number produces zero instead of the default. Zero is
// outside the permitted range, so Validate rejects and identifies it. An
// unparseable control is a caller error. A silent default would apply a policy
// that the caller did not specify. This behavior is how a slot count of 1 can
// become 4 without detection.
func stallWindow() time.Duration {
	spelled := env.Get(stallEntry.Key)
	for _, alias := range stallEntry.Aliases {
		if spelled != "" {
			break
		}
		spelled = env.Get(alias)
	}
	if spelled == "" {
		return StallDefault
	}

	seconds, err := strconv.Atoi(spelled)
	if err != nil {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

// attachAllowed reads the caller's opt-out from sharing. An unset value
// shares, and any value other than 1 declines: a typo costs a duplicate run,
// never a borrowed verdict.
func attachAllowed() bool {
	asked := env.Get(attachEntry.Key)
	return asked == "" || asked == "1"
}

// terminal reports whether a file is a terminal, which is the one thing that
// makes an ANSI sequence worth writing.
func terminal(file *os.File) bool {
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// Validate reports what is wrong with this policy, in the words the caller has
// to act on.
func (a *Admission) Validate() error {
	if a.Stall < StallMin || a.Stall > StallMax {
		var tb textbuf.Buffer
		return errors.New(tb.Str("stall window ").Int(int64(a.Stall / time.Second)).
			Str("s is out of range (").Int(int64(StallMin / time.Second)).Str("..").
			Int(int64(StallMax / time.Second)).Str(" seconds); set ZE_JOB_STALL_SECONDS. It diagnoses log silence, ").
			Str("never stops a job or frees its slot").
			String())
	}

	slotsMax := runtime.NumCPU()
	if a.Slots < SlotsMin || a.Slots > slotsMax {
		var tb textbuf.Buffer
		return errors.New(tb.Str("slot count ").Int(int64(a.Slots)).Str(" is out of range (").
			Int(int64(SlotsMin)).Str("..").Int(int64(slotsMax)).
			Str("); set ZE_RUN_SLOTS. It defaults to one slot per core share on Linux and at most ").
			Int(int64(darwinSlotsMax)).
			Str(" on macOS; use ZE_RUN_SLOTS=1 to serialize").
			String())
	}
	return nil
}

// Kind says how a job was admitted. The zero value names no admission at all,
// so a ticket nobody filled in cannot read as a held slot.
type Kind uint8

const (
	// KindUnspecified is the zero value and is never a live admission.
	KindUnspecified Kind = iota
	// KindClaimed is a slot this job holds and MUST release.
	KindClaimed
	// KindAttached is another job's verdict, already observed. Nothing is held
	// and nothing has to be released.
	KindAttached
	// KindInside is a job running in its parent's slot. Nothing is held.
	KindInside
	// KindUnadmitted is a job that skipped admission because it records no
	// verdict and does no work: make's no-execute modes.
	KindUnadmitted
)

// String answers the word a report carries for this admission.
func (k Kind) String() string {
	switch k {
	case KindClaimed:
		return "claimed"
	case KindAttached:
		return "attached"
	case KindInside:
		return "inside"
	case KindUnadmitted:
		return "unadmitted"
	case KindUnspecified:
		return "unspecified"
	default:
		panic("BUG: unknown job admission kind")
	}
}

// ticket contains the answer to "does this job run now".
//
// A ticket with KindClaimed holds a slot. Its holder MUST call Release exactly
// once. All other kinds hold no slot, and Release is a no-op for them. Thus, a
// caller can defer the call unconditionally.
//
// A holder MUST write its actual progress to Log for waiting diagnostics and
// follower replay. Silence does not permit another job to stop it. Run writes
// the progress for a child program; an in-process caller owns that obligation.
type Ticket struct {
	// Label is the job's name, and the first component of its entry.
	Label string
	// Kind says whether this ticket holds a slot.
	Kind Kind
	// Code is the verdict of the job this one attached to. It is meaningful
	// for KindAttached and zero everywhere else.
	Code int
	// Tree fingerprints the inputs the job is judging, measured at admission.
	// The inputs are the ones this LABEL reads (InputHash, treehash.go), which
	// is the whole checkout for a label that declares none of its own.
	Tree string
	// Key fingerprints the work: the command plus the make command-line
	// variables the caller typed.
	Key string
	// Entry is the registry entry this job holds, relative to the root. For
	// KindAttached it is the entry of the holder whose verdict this job took.
	Entry string
	// Log is the file the holder MUST write its progress to, relative to the
	// root. For KindAttached it is the holder's log, so a caller that attached
	// can still name where the evidence behind its verdict was written. It is
	// empty for an unshared claim (Admission.Unshared), which has no log.
	Log string
	// Waited is how long admission took.
	Waited time.Duration

	adm     *Admission
	started time.Time
	// unshared says the claim was made under Admission.Unshared, so nothing
	// follows it and its release writes no receipt.
	unshared bool
	// lockFile is the open entry file holding the exclusive flock for this slot.
	lockFile *os.File
}

// Release drops the slot: it records the job's verdict where a follower can
// find it, appends the run's duration and the ticket's Waited, and removes the
// entry and the log. Only a claim writes that row: an attached ticket and one
// inside a parent's slot held no slot, so they record nothing here.
//
// The receipt stays, because a follower reads it after the entry has gone.
// Prune (prune.go) removes it once it is older than any follower's read. An
// unshared claim (Admission.Unshared) has no follower, so it writes no receipt
// and has no log to remove: its release is the duration row and the entry.
//
// The result is written BEFORE the entry goes, never after. An attacher
// watching the entry disappear must find the code already written rather than
// a race it can lose.
//
// MUST be called exactly once for a ticket whose Kind is KindClaimed, and MUST
// be paired with the admit that answered it. It is a no-op for every other
// kind, and for a second call on one ticket.
func (t *Ticket) Release(code int) {
	if t == nil || t.Kind != KindClaimed || t.adm == nil {
		return
	}
	t.Kind = KindUnspecified

	adm := t.adm
	adm.appendDuration(t.Label, time.Since(t.started), t.Waited)
	if !t.unshared {
		adm.writeResult(t.Entry, code)
	}
	adm.remove(adm.abs(t.Entry))
	if t.Log != "" {
		// An empty Log names no file: abs would answer the checkout root.
		adm.remove(adm.abs(t.Log))
	}
	if t.lockFile != nil {
		if err := t.lockFile.Close(); err != nil {
			adm.note(errorLine(err))
		}
		t.lockFile = nil
	}
}

// Admit waits until this job can run and then returns its admission result.
//
// argv identifies the work that the job will run. Admit reads it to calculate
// the work key but does not execute it. A caller that does its work in-process
// passes the argv that identifies that work.
//
// Admit can return a slot to hold, another job's verdict, or a parent's slot
// to use. Only the first result must be released.
//
// Run is the wrapper for a job that is another program. A caller that does the
// work in-process calls Admit itself, and then owns what Run does for it: it
// writes its output to the ticket's Log, and it calls Release exactly once with
// the code it answers. A KindAttached ticket carries the verdict of the job this
// one followed, and that job's log has already been replayed to Out.
//
// A parent is found through ParentKey, which names an entry file. Two callers
// put it there. Run gives it to the child it starts (ChildEnviron). A caller
// that holds a slot and starts its nested work itself names its own entry in
// its environment for the length of that work, so the processes it starts
// inherit it (NameParent, central.go: Hold does it for a centrally admitted
// action, and a verify run for its stages, which are child le processes).
//
// So a nested Admit sees the holder as its parent only when the holder named
// itself. A holder that names nothing leaves the nested job to claim a slot of
// its own, which deadlocks when the parent holds the last one.
func (a *Admission) Admit(label string, argv []string) (*Ticket, error) {
	return a.admit(context.Background(), label, argv)
}

// AdmitContext is Admit under the caller's cancellation root. A caller holding
// a claimed ticket MUST release it exactly once, after its owned work is joined.
func (a *Admission) AdmitContext(ctx context.Context, label string, argv []string) (*Ticket, error) {
	return a.admit(ctx, label, argv)
}

// admit is Admit under ctx: a done ctx ends the wait for a slot with ctx's
// error, so a verb's signal root is not held up by a queue it cannot see.
func (a *Admission) admit(ctx context.Context, label string, argv []string) (*Ticket, error) {
	if !validLabel(label) {
		return nil, ErrLabel
	}
	if len(argv) == 0 {
		return nil, ErrNoCommand
	}
	if err := a.Validate(); err != nil {
		return nil, err
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	parent, nested, err := a.insideParent()
	if err != nil {
		return nil, err
	}
	if nested {
		if !a.Unshared {
			// An unshared claim is asked for by the dispatcher on behalf of an
			// action that prints its own answer, so it adds no line of its own
			// to every stage of a verify and every suite of a gating run.
			var tb textbuf.Buffer
			a.note(tb.Byte('[').Str(label).Str("] running inside ").Str(parent).String())
		}
		return &Ticket{Label: label, Kind: KindInside, adm: a}, nil
	}

	if err := a.checkDiskBeforeAdmit(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(a.jobsDir(), 0o755); err != nil { //nolint:gosec // the registry is read and written by every session on this machine
		return nil, err
	}

	// An unshared claim records the Unknown sentinel, never an empty or a stale
	// tree: shares matches Unknown against nothing, which is what keeps every
	// asker from attaching to it. Its inputs are therefore not measured.
	tree := Unknown
	if a.Unshared {
		// The queue waits on a registry it cannot inspect (claim fails closed),
		// which suits a caller that chose to queue. An unshared claim is made
		// for a line somebody only typed, so a registry that cannot be listed
		// or locked refuses that line here instead of holding it for ever.
		if err := a.registryReachable(); err != nil {
			return nil, err
		}
	} else {
		measured, err := InputHash(a.Root, label)
		if err != nil {
			return nil, err
		}
		tree = measured
	}
	job := pending{
		label:       label,
		argv:        argv,
		tree:        tree,
		key:         jobKey(argv),
		mayAttach:   a.MayAttach && !a.Unshared,
		unshared:    a.Unshared,
		fastLane:    a.FastLane,
		requestedAt: time.Now(),
		// Resolved here, once and outside the registry lock: reading the
		// session can walk this process's ancestors.
		who: a.caller(label),
	}
	return a.queue(ctx, &job)
}

// queue is the admission loop. It queries the registry and then runs, shares,
// or waits before it queries the registry again.
//
// The loop intentionally has no iteration limit. It waits while capacity is
// occupied, including by a silent or unassessable holder. Only availability or
// the caller's cancellation ends that wait; a waiter never breaks a holder.
//
// The first busy answer writes this job's waiter record (waiter.go), which is
// what lets `le job report` list the queue. The record is withdrawn on every
// way out: a claim, an attach, the caller's cancellation, a refused scan. A
// job that attached and observed nothing writes a new one when it is told
// busy again.
func (a *Admission) queue(ctx context.Context, job *pending) (*Ticket, error) {
	started := time.Now()
	var lastBanner time.Time

	var notice waitNotice
	defer a.withdrawWait(&notice)

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		job.myWaiterPath = notice.path
		touchWait(&notice)
		result := a.claim(ctx, job)
		if result.err != nil {
			return nil, result.err
		}

		switch result.state {
		case stateClaimed:
			return &Ticket{
				Label: job.label, Kind: KindClaimed, Tree: job.tree, Key: job.key,
				Entry: result.entry, Log: result.log, Waited: time.Since(started),
				adm: a, started: result.started, unshared: job.unshared, lockFile: result.lockFile,
			}, nil

		case stateAttach:
			// A job following another's run waits for a verdict, not for a
			// slot, so it stops being listed as a waiter here.
			a.withdrawWait(&notice)
			job.myWaiterPath = ""
			if code, observed := a.attach(ctx, job.label, result); observed {
				return &Ticket{
					Label: job.label, Kind: KindAttached, Code: code, Tree: job.tree,
					Key: job.key, Entry: result.entry, Log: result.log,
					Waited: time.Since(started), adm: a,
				}, nil
			}
			// Sharing is offered once. Repeated attachment to jobs that die with
			// no result would follow one corpse after another. The job would
			// never run. Thus, an attach that observed nothing sends this job
			// back to the ordinary queue for good.
			job.mayAttach = false
			job.treeStale = true

		case stateBusy:
			job.treeStale = true
			a.announceWait(job, started, &notice)
			job.myWaiterPath = notice.path
			if time.Since(lastBanner) >= a.Banner {
				a.reportBusy(job.label, result)
				lastBanner = time.Now()
			}
			pause(ctx, a.Poll)
		default:
			panic("BUG: job registry returned an unknown admission state")
		}
	}
}

// insideParent answers the label of the job this process already runs inside,
// and reports whether there is one.
//
// The function checks the parent's ENTRY, not the variable alone, and the
// entry's holder: a job whose parent has finished is not nested. If that job
// ran without admission, no claim would protect the heavy work. A parent le
// killed by SIGKILL leaves its entry behind, so an entry that exists is not
// proof: the PID it records is asked (parentRunning), and a dead holder means
// a fresh admission.
func (a *Admission) insideParent() (string, bool, error) {
	named := env.Get(parentEntry.Key)
	if named == "" {
		return "", false, nil
	}
	body, err := os.ReadFile(named) //nolint:gosec // The holder exports its own entry to its child.
	if errors.Is(err, os.ErrNotExist) {
		// A demonstrably removed parent no longer grants a slot; admit anew.
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("cannot read parent job identity %q; restore its readability before starting nested work: %w", named, err)
	}
	label := field(body, "LABEL")
	if !validLabel(label) {
		return "", false, fmt.Errorf("parent job identity %q has no valid LABEL; run nested work from its live job holder", named)
	}
	if !parentRunning(named, body) {
		// A parent whose holder has ended no longer grants a slot; admit anew.
		return "", false, nil
	}
	return label, true, nil
}

// parentRunning reports whether the holder a parent entry's body records may
// still run, read the way the registry reads a holder (scanAndClaim): an entry
// with FLOCK=1 is judged by its kernel flock; otherwise a PID the process table
// says is gone, or a zombie, has ended. Every other reading answers true. A
// body with no PID is a stand-in for a slot another machine holds (the entry a
// QEMU guest names, guestJobParentEntry), whose holder no process table here
// can see. A PID that does not parse, or a liveness that cannot be read, fails
// closed as the registry does: the entry counts as an occupied slot there, so
// the child runs inside it here, and nothing runs uncounted.
func parentRunning(path string, body []byte) bool {
	if field(body, flockField) == flockHeld {
		running, err := flockAlive(path)
		// refuse-by-default: guards insideParent -- an unknown flock state fails closed as an occupied slot
		if err != nil {
			return true
		}
		return running
	}
	recorded := field(body, "PID")
	if recorded == "" {
		return true
	}
	pid, err := strconv.Atoi(recorded)
	// refuse-by-default: guards insideParent -- an unreadable PID is an occupied slot in the registry, so the child runs inside it
	if err != nil {
		return true
	}
	running, err := alive(context.Background(), pid)
	// refuse-by-default: guards insideParent -- an unknown liveness is an occupied slot in the registry, so the child runs inside it
	if err != nil {
		return true
	}
	return running
}

// Run is the whole of the wrapper: admission, the child, its log, and the
// release.
//
// The child runs in dir, or in the root when dir is empty. The child gets
// environ, or os.Environ when environ is nil. The function adds this job's
// entry. Thus, a wrapped stage uses this slot and does not queue behind it.
//
// The child's stdout and stderr are merged and teed to the job's log, which
// followers replay and waiting banners observe. The cost, stated
// because it is visible: the child's stdout is a pipe, so a tool that colors
// only for a terminal stops coloring.
func (a *Admission) Run(label string, argv []string, dir string, environ []string) (Report, int) {
	return a.RunContext(context.Background(), label, argv, dir, environ)
}

// RunContext is Run under ctx, for a verb whose root SIGINT or SIGTERM
// cancels. A done ctx ends the wait for a slot and the follow of a shared run,
// refuses to start the child, and sends a running child SIGTERM, the signal
// the forwarding already relays; the release then runs as for any exit. A run
// the done ctx ended or refused notes that an interrupt or SIGTERM stopped it,
// rather than ctx's error or the code it answers.
func (a *Admission) RunContext(ctx context.Context, label string, argv []string, dir string, environ []string) (Report, int) {
	report := Report{Label: label, Command: argv, Admission: KindUnspecified.String()}

	if dryRun() {
		// Admission is SKIPPED rather than refused. This records no verdict.
		// Thus, make prints its recipes and exits. A wrapped recipe gives
		// `$(MAKE) ...` to the shell. GNU make executes a recipe line that
		// contains $(MAKE) even under -n, -t, and -q. This behavior lets
		// recursive make participate in those modes.
		//
		// Without this branch, a dry run could queue behind a real job even
		// though it will execute no heavy work.
		report.Admission = KindUnadmitted.String()
		started := time.Now()
		report.Code = a.stream(ctx, argv, a.runDir(dir), environ, nil)
		report.RanSeconds = time.Since(started).Seconds()
		a.noteStopped(ctx, label, report.Code)
		return report, report.Code
	}

	ticket, err := a.admit(ctx, label, argv)
	if err != nil {
		report.Code = 2
		if ctx.Err() != nil {
			// The root ended the wait for a slot or the follow of a shared
			// run: that is the operator's stop, not a failure to report.
			a.noteStopped(ctx, label, report.Code)
			return report, report.Code
		}
		a.note(errorLine(err))
		return report, report.Code
	}

	report.Admission = ticket.Kind.String()
	report.Tree = ticket.Tree
	report.Key = ticket.Key
	report.WaitedSeconds = int(ticket.Waited / time.Second)

	// The run clock starts once admission has answered, so RanSeconds and
	// WaitedSeconds split the job's time between them. An attached job ran
	// nothing here and leaves RanSeconds at zero, which is how it says so.
	started := time.Now()
	switch ticket.Kind {
	case KindAttached:
		report.Code = ticket.Code
		return report, report.Code
	case KindInside:
		report.Code = a.stream(ctx, argv, a.runDir(dir), environ, nil)
		report.RanSeconds = time.Since(started).Seconds()
		a.noteStopped(ctx, label, report.Code)
		return report, report.Code
	case KindUnspecified, KindUnadmitted, KindClaimed:
		// RunClaimed runs a claimed slot and refuses either nonclaimed sentinel.
	default:
		panic("BUG: job admission returned an unknown ticket kind")
	}

	report.Code = a.runClaimed(ctx, ticket, argv, dir, environ)
	report.RanSeconds = time.Since(started).Seconds()
	a.noteStopped(ctx, label, report.Code)
	return report, report.Code
}

// noteStopped tells the person watching that an interrupt or SIGTERM stopped
// the job, when ctx, the verb's signal root, is done and the job did not
// succeed. The code is left out: 2, 127 or 143 here says only where the stop
// landed, and reads as a failure of the job itself.
func (a *Admission) noteStopped(ctx context.Context, label string, code int) {
	if ctx.Err() == nil {
		return
	}
	if code == 0 {
		return
	}
	var tb textbuf.Buffer
	a.note(tb.Byte('[').Str(label).Str("] stopped by an interrupt or SIGTERM before it finished").String())
}

// RunClaimed runs the child in the slot a KindClaimed ticket holds, tees its
// output to the ticket's log, and releases the slot with the child's code.
//
// It is the half of Run after admission, for a caller that admits with Admit
// itself because it answers KindInside in-process: a command that re-runs
// itself as the child, which finds the entry this function names and runs
// inside it rather than queueing behind its own parent.
//
// The ticket MUST be KindClaimed and MUST NOT be released by the caller: this
// function releases it.
func (a *Admission) RunClaimed(ticket *Ticket, argv []string, dir string, environ []string) int {
	return a.runClaimed(context.Background(), ticket, argv, dir, environ)
}

// RunClaimedContext is RunClaimed under the caller's cancellation root. A done
// context stops admission's child and joins it before releasing the slot.
//
// The caller MUST supply a KindClaimed ticket and MUST NOT release it: this
// function MUST release it after joining the child, including cancellation.
func (a *Admission) RunClaimedContext(ctx context.Context, ticket *Ticket, argv []string, dir string, environ []string) int {
	return a.runClaimed(ctx, ticket, argv, dir, environ)
}

// runClaimed is RunClaimed with the child under ctx (stream).
func (a *Admission) runClaimed(ctx context.Context, ticket *Ticket, argv []string, dir string, environ []string) int {
	if ticket == nil || ticket.Kind != KindClaimed {
		a.note("error: a job ran in a slot it did not claim")
		return gaterun.CannotStart
	}

	logFile, err := os.OpenFile(a.abs(ticket.Log), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644) //nolint:gosec // this job's own registry log, named from a validated label
	if err != nil {
		ticket.Release(gaterun.CannotStart)
		a.note(errorLine(err))
		return gaterun.CannotStart
	}

	a.reportPrevious(ticket.Label)
	code := a.stream(ctx, argv, a.runDir(dir), a.ChildEnviron(environ, ticket), logFile)
	if err := logFile.Close(); err != nil {
		a.note(errorLine(err))
	}
	ticket.Release(code)
	return code
}

// runDir answers where the child runs: what the caller named, or the checkout
// root, which is where every wrapped recipe runs today.
func (a *Admission) runDir(dir string) string {
	if dir != "" {
		return dir
	}
	return a.Root
}

// ChildEnviron gives the child this job's entry. Thus, a wrapped stage in the
// child uses this slot and does not wait behind its parent. Run calls it for
// the child it starts, and a holder that starts its own children from an
// environment it took before its claim (`le go lint run`, whose plan holds
// each pass's environment) calls it on each one, with the ticket it claimed.
//
// The entry path is absolute because a stage can run outside the checkout root.
// Registry paths are relative to the root. If a nested job cannot find its
// parent's entry, it enters the queue. A job behind its own parent cannot start.
//
// Every spelling of ParentKey the caller's environment carries is removed, not
// only ParentVariable. env.Get prefers a dotted spelling to an undotted one, and
// a verify run names its slot as `ze.run.job` (nameJobParent), so a child that
// kept that value beside this entry would read its grandparent instead. When
// the grandparent's entry is gone, the child queues, finds this job running
// over its own inputs, and attaches to it: the parent waits for its child and
// the child follows its parent's log until the budget kills both.
func (a *Admission) ChildEnviron(environ []string, ticket *Ticket) []string {
	if environ == nil {
		environ = os.Environ()
	}

	var tb textbuf.Buffer
	named := tb.Str(ParentVariable).Byte('=').Str(a.abs(ticket.Entry)).String()
	return append(env.Without(environ, ParentKey), named)
}

// ParentVariable is the environment spelling of ParentKey. The child is
// another program rather than a Ze process, so it reads the variable rather
// than the registry key. A caller that hands a child an environment on
// another machine (a QEMU guest) names the parent under this spelling.
const ParentVariable = "ZE_RUN_JOB"

// stream runs the child with its output going to this job's stdout and, when
// there is one, to its log as well.
//
// This function differs from gaterun.Stream because it owns a tee. It also
// forwards a signal to the child, so the job releases its slot. The exit-code
// rule comes from gaterun.
//
// A done ctx starts no child. Each native command has its own process group.
// Direct gomu runs instead go to the registered Docker runner.
func (a *Admission) stream(ctx context.Context, argv []string, dir string, environ []string, logFile io.Writer) int {
	if len(argv) == 0 {
		a.note("error: a job declared no command to run")
		return gaterun.CannotStart
	}
	mutation, err := mutationCommand(argv, dir)
	if err != nil {
		a.note(errorLine(err))
		return gaterun.CannotStart
	}
	if mutation != nil {
		// Prepare the same checkout for both spellings of the vendored tool.
		dir = mutation.dir
		argv = []string{"go", goRunCommand, gomuPath}
	}
	environ, err = commandEnvironment(ctx, argv, dir, environ)
	if err != nil {
		a.note(errorLine(err))
		return gaterun.CannotStart
	}

	out := a.Out
	if logFile != nil {
		out = io.MultiWriter(a.Out, logFile)
	}

	preparation, err := PrepareGoYANG(argv, dir, environ)
	if err != nil {
		a.note(errorLine(err))
		return gaterun.CannotStart
	}
	if preparation != nil {
		code := a.streamCommand(ctx, preparation.Argv, preparation.Dir, preparation.Environ, out)
		if code != 0 {
			return code
		}
	}
	if mutation != nil {
		return a.streamMutation(ctx, mutation, out)
	}
	return a.streamCommand(ctx, argv, dir, environ, out)
}

func (a *Admission) streamCommand(ctx context.Context, argv []string, dir string, environ []string, out io.Writer) int {
	if ctx.Err() != nil {
		return gaterun.CannotStart
	}
	if err := a.watch.check(0); err != nil {
		a.note(memoryFailure(argv[0], err))
		return gaterun.CannotStart
	}
	// The owner receives cancellation below. A second stop from os/exec
	// would race its TERM grace and cleanup of the child's process group.
	//nolint:gosec // le runs the developer's explicit command
	cmd := exec.CommandContext(context.WithoutCancel(ctx), argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = environ
	if !a.OwnProcessGroup {
		cmd.Stdin = os.Stdin
	}
	cmd.Stdout = out
	cmd.Stderr = out
	return a.streamOwned(ctx, cmd)
}

// forwardedSignals are the signals this invocation relays to the child it
// waits for. Left to its default action, each one would end le and leave the
// child running: the registry then reads the entry's dead PID as a free slot,
// and the child runs uncounted. A SIGKILL of le cannot be caught, so it still
// orphans the child (docs/contributing/running-commands.md).
var forwardedSignals = []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT}

func relayedSignals() []os.Signal {
	caught := make([]os.Signal, 0, len(forwardedSignals))
	for _, forwarded := range forwardedSignals {
		if !signal.Ignored(forwarded) {
			caught = append(caught, forwarded)
		}
	}
	return caught
}

// forwardSignals relays every forwarded signal this invocation receives to
// its own child, each time it arrives, until the child has been waited for.
// The job then finishes its wait and releases its own slot, and its code is
// the child's (gaterun.ExitCode: 128 plus the signal for a death by signal),
// so le never re-raises the child's signal on itself. A signal this process
// was started with ignored (SIGHUP under nohup) stays ignored: catching it
// would make le relay what its caller asked it to ignore.
//
// The returned function MUST be called after the child has been waited for.
// The call stops delivery and waits for the relay to end. That is the
// complete life of the relay's goroutine.
func forwardSignals(cmd *exec.Cmd) func() {
	signals := make(chan os.Signal, len(forwardedSignals))
	if caught := relayedSignals(); len(caught) != 0 {
		signal.Notify(signals, caught...)
	}
	done := make(chan struct{})
	ended := make(chan struct{})

	go relaySignals(cmd, signals, done, ended)

	return func() {
		signal.Stop(signals)
		close(done)
		<-ended
	}
}

// relaySignals sends cmd's process every signal that arrives on signals,
// until done is closed, then closes ended. It is forwardSignals' relay and
// MUST be started by it alone.
func relaySignals(cmd *exec.Cmd, signals <-chan os.Signal, done <-chan struct{}, ended chan<- struct{}) {
	defer close(ended)
	for {
		select {
		case got := <-signals:
			if cmd.Process != nil {
				// A signal the child cannot be sent is one it has already
				// answered: the wait is what reports the outcome either way.
				_ = cmd.Process.Signal(got) //nolint:errcheck // the wait reports what happened to the child
			}
		case <-done:
			return
		}
	}
}

// pause sleeps for wait, or until ctx is done, whichever comes first.
func pause(ctx context.Context, wait time.Duration) {
	timer := time.NewTimer(wait)
	defer timer.Stop()

	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

// dryRun reports whether make is in a no-execute mode, where a job records no
// verdict and takes no slot.
//
// The first word of MAKEFLAGS carries the single-letter flags, and a word that
// starts with a dash or holds an `=` is not that word.
func dryRun() bool {
	flags, _, _ := strings.Cut(os.Getenv("MAKEFLAGS"), " ")
	if flags == "" || strings.HasPrefix(flags, "-") || strings.Contains(flags, "=") {
		return false
	}
	return strings.ContainsAny(flags, "ntq")
}

// validLabel reports whether a label is a path component under the registry
// directory. A separator or a dot in a label is how a job escapes it.
func validLabel(label string) bool {
	if label == "" {
		return false
	}
	for i := range len(label) {
		c := label[i]
		switch {
		case c >= 'A' && c <= 'Z':
		case c >= 'a' && c <= 'z':
		case c >= '0' && c <= '9':
		case c == '_' || c == '-':
		default:
			return false
		}
	}
	return true
}

// abs answers the absolute path of one root-relative registry path.
func (a *Admission) abs(rel string) string {
	if filepath.IsAbs(rel) {
		return rel
	}
	return filepath.Join(a.Root, rel)
}

// note writes one line for a person watching the run.
func (a *Admission) note(line string) {
	if a.Err == nil {
		return
	}
	if _, err := io.WriteString(a.Err, line); err != nil {
		return
	}
	if _, err := io.WriteString(a.Err, "\n"); err != nil {
		return
	}
}

// errorLine spells a failure the way every ported le tool spells one.
func errorLine(err error) string {
	var tb textbuf.Buffer
	return tb.Str("error: ").Err(err).String()
}
