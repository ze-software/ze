// Design: docs/architecture/container/runtime.md -- container shell session table and runtime doctor checks
// Related: shell.go -- session open, refusal checks, and command handlers
// Related: doctor.go -- registers codeSessionProcessSurvived and codeTerminalRefused
// Related: metrics.go -- updates shell session gauges and counters

package container

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	shellSessionIDMin   uint32 = 1
	shellSessionIDMax   uint32 = 4294967295
	shellEventCap              = 256
	fixShowSessionList         = "ze show container session list"
	fixDeleteSessionCmd        = "ze delete container session id ID"
	keySessions                = "sessions"
)

// shellSessionRecord is one row returned by show container session list using
// lowercase kebab-case JSON keys (spec-container-5-shell AC-12).
type shellSessionRecord struct {
	ID            uint32    `json:"id"`
	Container     string    `json:"container"`
	User          string    `json:"user"`
	Surface       string    `json:"surface"`
	RemoteAddress string    `json:"remote-address"`
	StartedAt     time.Time `json:"started-at"`
	IdleSeconds   uint64    `json:"idle-seconds"`
}

// survivedSessionProcess records a session process that remained alive after
// hang-up and SIGKILL so the runtime doctor check reports it (AC-22).
type survivedSessionProcess struct {
	container  string
	pid        int
	reason     string
	recordedAt time.Time
}

// terminalRefusedEvent records a refused terminal descriptor event observed
// during shell open (AC-21).
type terminalRefusedEvent struct {
	container  string
	detail     string
	recordedAt time.Time
}

type shellSessionEntry struct {
	id            uint32
	container     string
	user          string
	surface       string
	remoteAddress string
	startedAt     time.Time
	lastActivity  time.Time
	pid           int
	closeFn       func(reason string)
	ended         chan struct{}
}

// shellSessionTable tracks open shell sessions across all running containers,
// enforces per-container and daemon-wide session caps, and holds runtime
// findings for surviving session processes and refused terminal descriptors.
// Safe for concurrent use.
type shellSessionTable struct {
	mu              sync.Mutex
	log             *slog.Logger
	now             func() time.Time
	nextID          uint32
	daemonCap       int
	sessions        map[uint32]*shellSessionEntry
	byContainer     map[string]int
	survived        []survivedSessionProcess
	terminalRefused []terminalRefusedEvent
}

func newShellSessionTable(log *slog.Logger, now func() time.Time) *shellSessionTable {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = logger()
	}
	return &shellSessionTable{
		log:         log,
		now:         now,
		daemonCap:   shellDaemonSessionCap,
		sessions:    make(map[uint32]*shellSessionEntry),
		byContainer: make(map[string]int),
	}
}

// nextSessionIDLocked allocates the next unused monotonic uint32 ID in
// [1, 4294967295], wrapping past MaxUint32 and skipping 0 and active IDs.
// Caller MUST hold t.mu.
func (t *shellSessionTable) nextSessionIDLocked() (uint32, error) {
	candidate := t.nextID
	for range 1 + len(t.sessions) {
		if candidate == shellSessionIDMax {
			candidate = shellSessionIDMin
		} else {
			candidate++
		}
		if _, inUse := t.sessions[candidate]; !inUse {
			t.nextID = candidate
			return candidate, nil
		}
	}
	return 0, opererr.New(
		"no free container shell session identifier is available",
		"every session identifier in the active range is in use",
		fixShowSessionList,
	)
}

// admit reserves a session slot for container, enforcing both perContainerLimit
// and the daemon-wide cap of 16 (spec-container-5-shell AC-11).
func (t *shellSessionTable) admit(container, user, surface, remoteAddr string, perContainerLimit int) (uint32, error) {
	if perContainerLimit <= 0 {
		perContainerLimit = int(shellSessionLimitDefault)
	}
	t.mu.Lock()
	if len(t.sessions) >= t.daemonCap {
		t.mu.Unlock()
		return 0, refuseSessionCap("daemon", t.daemonCap, "")
	}
	if t.byContainer[container] >= perContainerLimit {
		t.mu.Unlock()
		return 0, refuseSessionCap("container", perContainerLimit, container)
	}
	id, err := t.nextSessionIDLocked()
	if err != nil {
		t.mu.Unlock()
		return 0, err
	}
	now := t.now().UTC()
	t.sessions[id] = &shellSessionEntry{
		id:            id,
		container:     container,
		user:          user,
		surface:       surface,
		remoteAddress: remoteAddr,
		startedAt:     now,
		lastActivity:  now,
	}
	t.byContainer[container]++
	openCount := t.byContainer[container]
	t.mu.Unlock()

	setShellSessionsOpen(container, openCount)
	incShellSessionsStarted(container)
	return id, nil
}

func refuseSessionCap(scope string, capVal int, container string) *opererr.Error {
	var problem textbuf.Buffer
	if scope == "daemon" {
		problem.Str("daemon shell session limit reached (").Int(int64(capVal)).Str(" open sessions)")
	} else {
		problem.Str("container ").Str(container).Str(" shell session limit reached (").Int(int64(capVal)).Str(" open sessions)")
	}
	return opererr.New(
		problem.String(),
		"open shell sessions are capped per container and across the daemon to bound host resources",
		fixShowSessionList+" (then "+fixDeleteSessionCmd+")",
	)
}

// attach binds the launched process id, idempotent close function, and ended
// notification channel to an admitted session.
func (t *shellSessionTable) attach(id uint32, pid int, closeFn func(reason string), ended chan struct{}) {
	t.mu.Lock()
	entry, ok := t.sessions[id]
	if ok {
		entry.pid = pid
		entry.closeFn = closeFn
		entry.ended = ended
	}
	t.mu.Unlock()
}

// touch records recent input or output activity for session id.
func (t *shellSessionTable) touch(id uint32) {
	t.mu.Lock()
	if entry, ok := t.sessions[id]; ok {
		entry.lastActivity = t.now().UTC()
	}
	t.mu.Unlock()
}

// remove deletes session id if still present, updates open-session gauges, and
// increments the ended-session counter for reason. Safe to call more than once.
func (t *shellSessionTable) remove(id uint32, reason string) {
	t.mu.Lock()
	entry, ok := t.sessions[id]
	if !ok {
		t.mu.Unlock()
		return
	}
	delete(t.sessions, id)
	remaining := t.byContainer[entry.container] - 1
	if remaining <= 0 {
		delete(t.byContainer, entry.container)
		remaining = 0
	} else {
		t.byContainer[entry.container] = remaining
	}
	t.mu.Unlock()

	setShellSessionsOpen(entry.container, remaining)
	if reason == "" {
		reason = shellEndReasonExited
	}
	incShellSessionsEnded(reason)
}

// list returns a snapshot of all open sessions ordered by ascending ID.
func (t *shellSessionTable) list() []shellSessionRecord {
	now := t.now().UTC()
	t.mu.Lock()
	rows := make([]shellSessionRecord, 0, len(t.sessions))
	for _, entry := range t.sessions {
		idle := now.Sub(entry.lastActivity)
		var idleSec uint64
		if idle > 0 {
			idleSec = uint64(idle / time.Second)
		}
		rows = append(rows, shellSessionRecord{
			ID:            entry.id,
			Container:     entry.container,
			User:          entry.user,
			Surface:       entry.surface,
			RemoteAddress: entry.remoteAddress,
			StartedAt:     entry.startedAt,
			IdleSeconds:   idleSec,
		})
	}
	t.mu.Unlock()
	slices.SortFunc(rows, func(a, b shellSessionRecord) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return rows
}

// closeByID closes only the session identified by id with reason. Unknown IDs
// return an operator error naming ze show container session list (AC-12).
func (t *shellSessionTable) closeByID(id uint32, reason string) error {
	t.mu.Lock()
	entry, ok := t.sessions[id]
	if !ok {
		t.mu.Unlock()
		var problem textbuf.Buffer
		problem.Str("no open container shell session with id ").Uint32(id)
		return opererr.New(
			problem.String(),
			"the session may already have ended or the id may be incorrect",
			fixShowSessionList,
		)
	}
	closeFn := entry.closeFn
	ended := entry.ended
	t.mu.Unlock()

	if closeFn != nil {
		closeFn(reason)
		if ended != nil {
			// Wait briefly for the waiter goroutine to remove the session from
			// the table so an immediate show container session list reflects
			// the closed session.
			timer := time.NewTimer(shellDrainGrace + time.Second)
			defer timer.Stop()
			select {
			case <-ended:
			case <-timer.C:
			}
		}
	} else {
		t.remove(id, reason)
	}
	return nil
}

// endForContainer signals every open session for container name to close with
// reason without blocking the container's stop or restart path (AC-13).
func (t *shellSessionTable) endForContainer(name, reason string) {
	t.mu.Lock()
	var targets []*shellSessionEntry
	for _, entry := range t.sessions {
		if entry.container == name {
			targets = append(targets, entry)
		}
	}
	t.mu.Unlock()

	for _, entry := range targets {
		if entry.closeFn != nil {
			entry.closeFn(reason)
		} else {
			t.remove(entry.id, reason)
		}
	}
}

// drainAll ends every open session in parallel with shellEndReasonDaemonStopping
// and waits until all sessions end, grace elapses, or ctx cancels (AC-14).
func (t *shellSessionTable) drainAll(ctx context.Context, grace time.Duration) {
	t.mu.Lock()
	targets := make([]*shellSessionEntry, 0, len(t.sessions))
	for _, entry := range t.sessions {
		targets = append(targets, entry)
	}
	t.mu.Unlock()

	if len(targets) == 0 {
		return
	}
	var wg sync.WaitGroup
	for _, entry := range targets {
		if entry.closeFn == nil {
			t.remove(entry.id, shellEndReasonDaemonStopping)
			continue
		}
		wg.Add(1)
		go drainOneSession(ctx, &wg, entry.closeFn, entry.ended, grace)
	}
	wg.Wait()
}

// drainOneSession ends one session during daemon drain and waits up to grace
// or ctx cancellation before returning.
func drainOneSession(ctx context.Context, wg *sync.WaitGroup, closeFn func(reason string), ended <-chan struct{}, grace time.Duration) {
	defer wg.Done()
	closeFn(shellEndReasonDaemonStopping)
	if ended == nil {
		return
	}
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-ended:
	case <-timer.C:
	case <-ctx.Done():
	}
}

// recordSurvived records a session process that remained alive after hang-up
// and SIGKILL so show doctor reports it (AC-22).
func (t *shellSessionTable) recordSurvived(container string, pid int, reason string) {
	t.log.Warn("container: shell session process survived termination",
		"name", container, "pid", pid, "reason", reason,
		"fix", restartCommand(container), "code", codeSessionProcessSurvived)
	t.mu.Lock()
	ev := survivedSessionProcess{
		container:  container,
		pid:        pid,
		reason:     reason,
		recordedAt: t.now().UTC(),
	}
	if len(t.survived) >= shellEventCap {
		copy(t.survived, t.survived[1:])
		t.survived[len(t.survived)-1] = ev
	} else {
		t.survived = append(t.survived, ev)
	}
	t.mu.Unlock()
}

// clearSurvived clears surviving-process records for container when it
// restarts cleanly or leaves the configuration.
func (t *shellSessionTable) clearSurvived(container string) {
	t.mu.Lock()
	t.survived = slices.DeleteFunc(t.survived, func(ev survivedSessionProcess) bool {
		return ev.container == container
	})
	t.mu.Unlock()
}

// recordTerminalRefused logs a warning naming codeTerminalRefused and stores
// the refusal for the container-terminal-refused doctor check (AC-21).
func (t *shellSessionTable) recordTerminalRefused(container, detail string) {
	t.log.Warn("container: refused invalid terminal descriptor from container",
		"name", container, "detail", detail,
		"fix", logCommand(container), "code", codeTerminalRefused)
	t.mu.Lock()
	ev := terminalRefusedEvent{
		container:  container,
		detail:     detail,
		recordedAt: t.now().UTC(),
	}
	if len(t.terminalRefused) >= shellEventCap {
		copy(t.terminalRefused, t.terminalRefused[1:])
		t.terminalRefused[len(t.terminalRefused)-1] = ev
	} else {
		t.terminalRefused = append(t.terminalRefused, ev)
	}
	t.mu.Unlock()
}

// clearContainer drops all survived-process and terminal-refused records for a
// container removed from configuration.
func (t *shellSessionTable) clearContainer(container string) {
	t.mu.Lock()
	t.survived = slices.DeleteFunc(t.survived, func(ev survivedSessionProcess) bool {
		return ev.container == container
	})
	t.terminalRefused = slices.DeleteFunc(t.terminalRefused, func(ev terminalRefusedEvent) bool {
		return ev.container == container
	})
	t.mu.Unlock()
}

// survivedFindings returns doctor diagnostics for all recorded surviving
// session processes (AC-22).
func (t *shellSessionTable) survivedFindings() []rpc.DoctorCheckDiagnostic {
	t.mu.Lock()
	events := slices.Clone(t.survived)
	t.mu.Unlock()

	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(events))
	for _, ev := range events {
		var msg textbuf.Buffer
		msg.Str("container ").Str(ev.container).Str(" shell session process ").
			Int(int64(ev.pid)).Str(" survived termination")
		if ev.reason != "" {
			msg.Str(" (").Str(ev.reason).Byte(')')
		}
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeSessionProcessSurvived,
			Severity: severityWarning,
			Message:  msg.String(),
			Fix:      restartCommand(ev.container),
		})
	}
	return findings
}

// terminalRefusedFindings returns doctor diagnostics for all refused terminal
// descriptor events (AC-21).
func (t *shellSessionTable) terminalRefusedFindings() []rpc.DoctorCheckDiagnostic {
	t.mu.Lock()
	events := slices.Clone(t.terminalRefused)
	t.mu.Unlock()

	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(events))
	for _, ev := range events {
		var msg textbuf.Buffer
		msg.Str("container ").Str(ev.container).Str(" sent an invalid terminal descriptor")
		if ev.detail != "" {
			msg.Str(": ").Str(ev.detail)
		}
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeTerminalRefused,
			Severity: severityWarning,
			Message:  msg.String(),
			Fix:      logCommand(ev.container),
		})
	}
	return findings
}

// answerSessionList handles show container session list (AC-12).
func answerSessionList(sup *supervisor) (string, any, error) {
	rows := sup.sessions.list()
	return rpc.StatusDone, map[string]any{keySessions: rows}, nil
}

// answerDeleteSession handles delete container session id <id> (AC-12).
func answerDeleteSession(sup *supervisor, args []string) (string, any, error) {
	rawID, err := forwardedValue(cmdDeleteSession, "ze "+cmdDeleteSession+" ID", args)
	if err != nil {
		return rpc.StatusError, nil, err
	}
	parsed, parseErr := strconv.ParseUint(rawID, 10, 32)
	if parseErr != nil {
		return rpc.StatusError, nil, refuseSessionID(rawID)
	}
	if parsed < uint64(shellSessionIDMin) {
		return rpc.StatusError, nil, refuseSessionID(rawID)
	}
	if err := sup.sessions.closeByID(uint32(parsed), shellEndReasonOperatorClosed); err != nil {
		return rpc.StatusError, nil, err
	}
	return rpc.StatusDone, map[string]any{leafID: uint32(parsed), "closed": true}, nil
}

func refuseSessionID(raw string) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("delete container session id: ").Quoted(raw).Str(" is not a session id from 1 to 4294967295")
	return opererr.New(
		problem.String(),
		"session ids are positive 32-bit integers listed by show container session list",
		fixShowSessionList,
	)
}
