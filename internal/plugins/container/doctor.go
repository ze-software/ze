// Design: docs/architecture/container/runtime.md -- the doctor codes the container plugin owns and its runtime checks
// Related: register.go -- registerContainerDiagnosticCodes, which publishes the code table
// Related: container.go -- the engine entry, which declares the runtime checks and answers them
// Related: supervise.go -- the problem records the runtime checks read
// Related: kernelcap_linux.go -- the kernel enrolments, each with its pair of codes

package container

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/container/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The doctor codes this plugin owns, one per problem class. Every container
// code starts with doctor-container-. codeFailed follows the failed state,
// which the supervisor sets where a start fails, and codeStopped the stopped
// state after a non-zero exit (the operator-surface child's table D-1 row 3,
// landed with the output capture its finding quotes); the other codes that
// follow a container's state are the operator surface package's.
const (
	codeNotPrivileged          = "doctor-container-not-privileged"
	codeCgroupUnavailable      = "doctor-container-cgroup-unavailable"
	codeSealCopiesBinary       = "doctor-container-seal-copies-binary"
	codeOutOfMemory            = "doctor-container-out-of-memory"
	codeProcessLimit           = "doctor-container-process-limit"
	codeStopKilled             = "doctor-container-stop-killed"
	codeCleanupIncomplete      = "doctor-container-cleanup-incomplete"
	codeFailed                 = "doctor-container-failed"
	codeStopped                = "doctor-container-stopped"
	codeImageAbsent            = "doctor-container-image-absent"
	codeRestarting             = "doctor-container-restarting"
	codeStoreOrphan            = "doctor-container-store-orphan"
	codeSessionProcessSurvived = "doctor-container-session-process-survived"
	codeTerminalRefused        = "doctor-container-terminal-refused"
	codeUnhealthy              = "doctor-container-unhealthy"
)

// restartingDoctorThreshold is the number of restarts since the last 60-second
// stable run at which container-restarting begins reporting a warning.
const restartingDoctorThreshold uint64 = 3

// Orders of the spanning runtime doctor checks (spec-container-4-operator-surface
// table D-1, spec-container-5-shell, and spec-container-6-health-check),
// following the network checks (798 to 805).
const (
	orderImageAbsent            = 806
	orderRestarting             = 807
	orderStoreOrphan            = 808
	orderSessionProcessSurvived = 809
	orderTerminalRefused        = 810
	orderUnhealthy              = 811
)

// issueReporter is the minimal subset of EngineClient used to raise and clear
// spanning container issues on the daemon's report bus.
type issueReporter interface {
	RaiseIssue(ctx context.Context, issue sdk.Issue) error
	ClearIssue(ctx context.Context, code, subject string) error
}

// issueKey identifies one active report-bus issue owned by the supervisor.
type issueKey struct {
	code    string
	subject string
}

// pendingIssue describes one state transition (raise or clear) to log and
// forward to the report bus after releasing supervisor.mu.
type pendingIssue struct {
	code    string
	subject string
	message string
	fix     string
	raise   bool
}

// The pair of codes of each kernel capability this plugin enrolls
// (kernelcap_linux.go). A capability is named container-NAME, and its codes
// are doctor-container-kernel-NAME-unavailable and
// doctor-container-kernel-NAME-unknown. They are declared here, on every
// platform, so the code table is the same wherever the plugin is built.
const (
	codeKernelCPULimitUnavailable = "doctor-container-kernel-cpu-limit-unavailable"
	codeKernelCPULimitUnknown     = "doctor-container-kernel-cpu-limit-unknown"
)

// problemKind names one problem of a container that its state does not show
// and that a runtime doctor check reports. Zero is reserved and names no
// kind, so a record nobody filled never reads as a problem.
type problemKind uint8

const (
	// problemOutOfMemory: the kernel killed inside the container for memory.
	problemOutOfMemory problemKind = iota + 1
	// problemProcessLimit: the kernel refused a fork past the process limit.
	problemProcessLimit
	// problemStopKilled: the container outlived its stop timeout and was
	// killed through its control group.
	problemStopKilled
	// problemCleanupIncomplete: processes, a control group or a mount of the
	// container were left behind.
	problemCleanupIncomplete
	// problemFailed: the container's last start failed and it holds the
	// failed state. Its record carries the cause and the fix of that start,
	// and it lasts only while the state does.
	problemFailed
	// problemStopped: the container's entrypoint ended on its own with a
	// status other than 0 and it holds the stopped state. Its record carries
	// the status and the newest rows of its output, and it lasts only while
	// the state does.
	problemStopped
)

// recordState answers the state a record of kind lasts with, for a kind whose
// record follows a state, and false for a kind whose record outlives it.
func recordState(kind problemKind) (State, bool) {
	switch kind {
	case problemFailed:
		return StateFailed, true
	case problemStopped:
		return StateStopped, true
	case problemOutOfMemory, problemProcessLimit, problemStopKilled, problemCleanupIncomplete:
		return StateUnspecified, false
	}
	return StateUnspecified, false
}

// The severities of the runtime findings of this plugin. A warning reports
// something that happened to one container that runs, or ran, while the
// daemon and the other containers kept running. An error reports a container
// the configuration enables and that does not run.
const (
	severityWarning = "warning"
	severityError   = "error"
)

// problemDetail is what one record says beyond its kind, for a kind whose
// finding depends on what happened: the cause in plain words, and the command
// that fixes it. A kind whose finding is the same for every container records
// the zero detail, and its finding takes the check's own text and fix: an
// empty cause or fix is that guard, never a missing answer.
type problemDetail struct {
	cause string
	fix   string
}

// runtimeDoctorCheck is one runtime doctor check the plugin answers from its
// own process, where the supervisor's records live, internal and forked alike.
type runtimeDoctorCheck struct {
	// decl is what the Stage 1 registration declares. It names one code.
	decl rpc.DoctorCheckDecl
	// kind is the recorded problem the check reports.
	kind problemKind
	// severity is severityWarning or severityError.
	severity string
	// problem is the finding's text after "container NAME ": what happened
	// and why it matters. A record that carries a cause adds it after this
	// text.
	problem string
	// fix answers the command that fixes the problem for the named container,
	// for a record that carries no fix of its own.
	fix func(name string) string
}

// runtimeDoctorChecks holds every runtime check the plugin declares at Stage
// 1. Each is declared once, here: the registration's DoctorChecks
// (runtimeDoctorCheckDecls) and the doctor callback (answerDoctorCheck) both
// read this list, so a check that is declared is a check that is answered.
var runtimeDoctorChecks = []runtimeDoctorCheck{
	{
		decl:     rpc.DoctorCheckDecl{Name: "container-out-of-memory", Phase: rpc.DoctorPhaseRuntime, Order: 791, Codes: []string{codeOutOfMemory}},
		kind:     problemOutOfMemory,
		severity: severityWarning,
		problem:  "was killed by the kernel for memory: it allocated past its memory limit, and its restart policy applied",
		fix:      func(name string) string { return setInstanceStatement(name, "memory", "MEBIBYTES") },
	},
	{
		decl:     rpc.DoctorCheckDecl{Name: "container-process-limit", Phase: rpc.DoctorPhaseRuntime, Order: 792, Codes: []string{codeProcessLimit}},
		kind:     problemProcessLimit,
		severity: severityWarning,
		problem:  "reached its process limit: the kernel refused the processes above it, and the container keeps running with the ones it has",
		fix:      func(name string) string { return setInstanceStatement(name, "process-limit", "COUNT") },
	},
	{
		decl:     rpc.DoctorCheckDecl{Name: "container-stop-killed", Phase: rpc.DoctorPhaseRuntime, Order: 793, Codes: []string{codeStopKilled}},
		kind:     problemStopKilled,
		severity: severityWarning,
		problem:  "ignored its stop signal and was killed when its stop timeout ended: work it had not saved is lost",
		fix:      func(name string) string { return setInstanceStatement(name, "stop-timeout", "SECONDS") },
	},
	{
		decl:     rpc.DoctorCheckDecl{Name: "container-cleanup-incomplete", Phase: rpc.DoctorPhaseRuntime, Order: 794, Codes: []string{codeCleanupIncomplete}},
		kind:     problemCleanupIncomplete,
		severity: severityWarning,
		problem:  "left processes, a control group or a mount behind: they hold memory and names its next start needs",
		fix:      restartCommand,
	},
	{
		decl:     rpc.DoctorCheckDecl{Name: "container-failed", Phase: rpc.DoctorPhaseRuntime, Order: 795, Codes: []string{codeFailed}},
		kind:     problemFailed,
		severity: severityError,
		problem:  "cannot run: its last start failed, and Ze starts it again at the next configuration commit or restart command",
		fix:      restartCommand,
	},
	{
		decl:     rpc.DoctorCheckDecl{Name: "container-stopped", Phase: rpc.DoctorPhaseRuntime, Order: 797, Codes: []string{codeStopped}},
		kind:     problemStopped,
		severity: severityWarning,
		problem:  "ended on its own and stays stopped until it is started again",
		fix:      restartCommand,
	},
}

// restartCommand answers the command that restarts the named container.
func restartCommand(name string) string {
	return "ze " + cmdRequestRestart + " " + name
}

// logCommand answers the command that reads the named container's log buffer.
func logCommand(name string) string {
	return "ze " + cmdShowLog + " | " + pipeOpLimit + " " + leafName + " " + name
}

// extensiveListCommand answers the command that shows full detail including
// health-check status for the named container.
func extensiveListCommand(name string) string {
	return "ze " + cmdShowList + " | " + pipeOpLimit + " " + leafName + " " + name + " | " + pipeOpExtensive
}

// clearLayerCommand answers the command that clears the named container's
// writable layer.
func clearLayerCommand(name string) string {
	return "ze " + cmdClearLayer + " " + name
}

// deleteVolumeCommand answers the command that deletes volume of instance.
func deleteVolumeCommand(volume, instance string) string {
	return "ze " + cmdDeleteVolume + " " + volume + " " + instanceKeyword + " " + instance
}

// spanningDoctorCheck is a runtime doctor check that spans the runtime, image
// store, and operator-surface state (table D-1 rows 1, 2, and 5).
type spanningDoctorCheck struct {
	decl   rpc.DoctorCheckDecl
	answer func(s *supervisor) ([]rpc.DoctorCheckDiagnostic, error)
}

// spanningDoctorChecks holds the three spanning runtime doctor checks declared
// beside runtimeDoctorChecks and storeDoctorChecks.
var spanningDoctorChecks = []spanningDoctorCheck{
	{
		decl:   rpc.DoctorCheckDecl{Name: "container-image-absent", Phase: rpc.DoctorPhaseRuntime, Order: orderImageAbsent, Codes: []string{codeImageAbsent}},
		answer: (*supervisor).answerImageAbsent,
	},
	{
		decl:   rpc.DoctorCheckDecl{Name: "container-restarting", Phase: rpc.DoctorPhaseRuntime, Order: orderRestarting, Codes: []string{codeRestarting}},
		answer: (*supervisor).answerRestarting,
	},
	{
		decl:   rpc.DoctorCheckDecl{Name: "container-store-orphan", Phase: rpc.DoctorPhaseRuntime, Order: orderStoreOrphan, Codes: []string{codeStoreOrphan}},
		answer: (*supervisor).answerStoreOrphan,
	},
	{
		decl:   rpc.DoctorCheckDecl{Name: "container-session-process-survived", Phase: rpc.DoctorPhaseRuntime, Order: orderSessionProcessSurvived, Codes: []string{codeSessionProcessSurvived}},
		answer: (*supervisor).answerSessionProcessSurvived,
	},
	{
		decl:   rpc.DoctorCheckDecl{Name: "container-terminal-refused", Phase: rpc.DoctorPhaseRuntime, Order: orderTerminalRefused, Codes: []string{codeTerminalRefused}},
		answer: (*supervisor).answerTerminalRefused,
	},
	{
		decl:   rpc.DoctorCheckDecl{Name: "container-unhealthy", Phase: rpc.DoctorPhaseRuntime, Order: orderUnhealthy, Codes: []string{codeUnhealthy}},
		answer: (*supervisor).answerUnhealthy,
	},
}

// spanningDoctorCheckNamed answers the spanning check named name, or nil when
// none matches.
func spanningDoctorCheckNamed(name string) *spanningDoctorCheck {
	for i := range spanningDoctorChecks {
		if spanningDoctorChecks[i].decl.Name == name {
			return &spanningDoctorChecks[i]
		}
	}
	return nil
}

// imageAbsentMessage formats the doctor-container-image-absent message.
func imageAbsentMessage(name, imageRef string) string {
	var tb textbuf.Buffer
	return tb.Str("container ").Str(name).Str(" is not running: its image ").Str(imageRef).
		Str(" is not in the image store, and Ze fetches an image only on request").String()
}

// restartingMessage formats the doctor-container-restarting message.
func restartingMessage(name string, count uint64, exitStatus *int) string {
	var tb textbuf.Buffer
	tb.Str("container ").Str(name).Str(" keeps exiting: ").Uint(count).
		Str(" restarts, last exit status ")
	if exitStatus != nil {
		tb.Int(int64(*exitStatus))
	} else {
		tb.Str("unknown")
	}
	return tb.String()
}

// orphanLayerMessage formats the doctor-container-store-orphan message for an
// orphaned writable layer.
func orphanLayerMessage(instance string, used uint64) string {
	var tb textbuf.Buffer
	return tb.Str("the image store holds ").Str(formatBytes(used)).Str(" for ").Str(instance).
		Str(", which the configuration no longer declares").String()
}

// orphanVolumeMessage formats the doctor-container-store-orphan message for an
// orphaned volume.
func orphanVolumeMessage(instance, volume string, used uint64) string {
	var tb textbuf.Buffer
	return tb.Str("the image store holds ").Str(formatBytes(used)).Str(" for volume ").Str(volume).
		Str(" of instance ").Str(instance).Str(", which the configuration no longer declares").String()
}

// formatBytes renders a byte count in human-readable binary units.
func formatBytes(n uint64) string {
	const (
		kib = 1 << 10
		mib = 1 << 20
		gib = 1 << 30
	)
	switch {
	case n >= gib:
		return formatScaledBytes(n, gib, "GiB")
	case n >= mib:
		return formatScaledBytes(n, mib, "MiB")
	case n >= kib:
		return formatScaledBytes(n, kib, "KiB")
	case n == 1:
		return "1 byte"
	default:
		var tb textbuf.Buffer
		return tb.Uint(n).Str(" bytes").String()
	}
}

func formatScaledBytes(n, unit uint64, suffix string) string {
	var tb textbuf.Buffer
	whole := n / unit
	rem := n % unit
	if rem == 0 {
		return tb.Uint(whole).Byte(' ').Str(suffix).String()
	}
	tenths := (rem*10 + unit/2) / unit
	if tenths >= 10 {
		return tb.Uint(whole + 1).Byte(' ').Str(suffix).String()
	}
	return tb.Uint(whole).Byte('.').Uint(tenths).Byte(' ').Str(suffix).String()
}

// imageAbsentFix returns the operator command to unblock a container in
// StateWaitingImage: if the image's registry host has no usable configured
// container registry entry, it gives the set command to configure that
// registry; otherwise it gives the fetch command.
func (s *supervisor) imageAbsentFix(imageRef string) string {
	if checker, ok := s.store.(RegistryChecker); ok {
		if ref, err := registry.ParseReference(imageRef); err == nil {
			if !checker.RegistryConfigured(ref.Registry()) {
				return "set container registry " + ref.Registry() + " source-address auto"
			}
		}
	}
	return FixFetch(imageRef)
}

// answerImageAbsent reports every configured container currently in
// StateWaitingImage, sorted by name, naming its image reference and fix.
func (s *supervisor) answerImageAbsent() ([]rpc.DoctorCheckDiagnostic, error) {
	type waitingEntry struct {
		name      string
		absentRef string
		cfgImage  string
	}
	s.mu.Lock()
	entries := make([]waitingEntry, 0, len(s.states))
	for name, state := range s.states {
		if state != StateWaitingImage {
			continue
		}
		inst, configured := s.desired[name]
		if !configured {
			continue
		}
		absent := s.waiting[name]
		entries = append(entries, waitingEntry{
			name:      name,
			absentRef: absent.Reference,
			cfgImage:  inst.image,
		})
	}
	s.mu.Unlock()

	slices.SortFunc(entries, func(a, b waitingEntry) int {
		return strings.Compare(a.name, b.name)
	})
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(entries))
	for _, entry := range entries {
		imageRef := entry.absentRef
		if imageRef == "" {
			if whole, err := wholeReference(entry.cfgImage); err == nil {
				imageRef = whole
			} else {
				imageRef = entry.cfgImage
			}
		}
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeImageAbsent,
			Severity: severityWarning,
			Message:  imageAbsentMessage(entry.name, imageRef),
			Fix:      s.imageAbsentFix(imageRef),
		})
	}
	return findings, nil
}

// answerRestarting reports every configured container that restarted three or
// more times since its last 60-second stable run, sorted by name.
func (s *supervisor) answerRestarting() ([]rpc.DoctorCheckDiagnostic, error) {
	type restartEntry struct {
		name       string
		count      uint64
		exitStatus *int
	}
	now := s.now()
	var (
		entries []restartEntry
		clears  []pendingIssue
	)
	s.mu.Lock()
	for name := range s.desired {
		m, ok := s.meta[name]
		if !ok {
			continue
		}
		if running, isRunning := s.running[name]; isRunning {
			if now.Sub(running.since) >= restartStableRun {
				m.restartsSinceStable = 0
				m.backoffDelay = 0
				if change, changed := s.queueIssueClearLocked(codeRestarting, name); changed {
					clears = append(clears, change)
				}
				continue
			}
		}
		if m.restartsSinceStable < restartingDoctorThreshold {
			continue
		}
		entries = append(entries, restartEntry{
			name:       name,
			count:      m.restartsSinceStable,
			exitStatus: copyExitStatus(m.lastExitStatus),
		})
	}
	s.mu.Unlock()
	s.dispatchIssueChanges(clears)

	slices.SortFunc(entries, func(a, b restartEntry) int {
		return strings.Compare(a.name, b.name)
	})
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(entries))
	for _, entry := range entries {
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeRestarting,
			Severity: severityWarning,
			Message:  restartingMessage(entry.name, entry.count, entry.exitStatus),
			Fix:      logCommand(entry.name),
		})
	}
	return findings, nil
}

// answerStoreOrphan inspects the image store for writable layers and volumes
// belonging to instances or volumes the configuration no longer declares.
// Findings are ordered with layers sorted by instance, then volumes sorted by
// instance and volume name.
func (s *supervisor) answerStoreOrphan() ([]rpc.DoctorCheckDiagnostic, error) {
	if s.store == nil {
		// refuse-by-default: guards runContainerEngine -- test supervisors and builds without a store have no store orphans to inspect
		return []rpc.DoctorCheckDiagnostic{}, nil
	}
	ops, ok := s.store.(ImageOperations)
	// refuse-by-default: guards ImageOperations -- fixture stores that do not implement ImageOperations hold no layers or volumes to inspect
	if !ok {
		return []rpc.DoctorCheckDiagnostic{}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), participantCallTimeout)
	defer cancel()

	totals, err := ops.StoreTotals(ctx)
	if err != nil {
		return nil, err
	}
	volumes, err := ops.ListVolumes(ctx)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	configured := make(map[string]struct{}, len(s.desired))
	for name := range s.desired {
		configured[name] = struct{}{}
	}
	s.mu.Unlock()

	orphanLayerBytes := make(map[string]uint64)
	for _, layer := range totals.Layers {
		if _, exists := configured[layer.Instance]; exists {
			continue
		}
		orphanLayerBytes[layer.Instance] += layer.Used
	}
	orphanLayerNames := slices.Sorted(maps.Keys(orphanLayerBytes))

	orphanVols := make([]VolumeRow, 0)
	for _, vol := range volumes {
		if vol.State != VolumeStateOrphan {
			continue
		}
		orphanVols = append(orphanVols, vol)
	}
	slices.SortFunc(orphanVols, func(a, b VolumeRow) int {
		if c := strings.Compare(a.Instance, b.Instance); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})

	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(orphanLayerNames)+len(orphanVols))
	activeSubjects := make(map[string]pendingIssue, len(orphanLayerNames)+len(orphanVols))
	for _, inst := range orphanLayerNames {
		msg := orphanLayerMessage(inst, orphanLayerBytes[inst])
		fix := clearLayerCommand(inst)
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeStoreOrphan,
			Severity: severityWarning,
			Message:  msg,
			Fix:      fix,
		})
		subject := "layer:" + inst
		activeSubjects[subject] = pendingIssue{
			code:    codeStoreOrphan,
			subject: subject,
			message: msg,
			fix:     fix,
			raise:   true,
		}
	}
	for _, vol := range orphanVols {
		msg := orphanVolumeMessage(vol.Instance, vol.Name, vol.Used)
		fix := deleteVolumeCommand(vol.Name, vol.Instance)
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeStoreOrphan,
			Severity: severityWarning,
			Message:  msg,
			Fix:      fix,
		})
		subject := "volume:" + vol.Instance + "/" + vol.Name
		activeSubjects[subject] = pendingIssue{
			code:    codeStoreOrphan,
			subject: subject,
			message: msg,
			fix:     fix,
			raise:   true,
		}
	}
	s.syncOrphanIssues(activeSubjects)
	return findings, nil
}

// syncOrphanIssues updates supervisor.raisedIssues for codeStoreOrphan without
// holding s.mu across report-bus IPC calls.
func (s *supervisor) syncOrphanIssues(active map[string]pendingIssue) {
	var changes []pendingIssue
	s.mu.Lock()
	for subject, issue := range active {
		if change, changed := s.queueIssueRaiseLocked(issue.code, subject, issue.message, issue.fix); changed {
			changes = append(changes, change)
		}
	}
	for key := range s.raisedIssues {
		if key.code != codeStoreOrphan {
			continue
		}
		if _, stillActive := active[key.subject]; stillActive {
			continue
		}
		delete(s.raisedIssues, key)
		changes = append(changes, pendingIssue{code: key.code, subject: key.subject})
	}
	s.mu.Unlock()
	s.dispatchIssueChanges(changes)
}

// answerSessionProcessSurvived reports any shell session process that survived
// kill after its session ended (spec-container-5-shell AC-22).
func (s *supervisor) answerSessionProcessSurvived() ([]rpc.DoctorCheckDiagnostic, error) {
	if s.sessions == nil {
		// refuse-by-default: guards answerDoctorCheck -- supervisors without a session table track no surviving session processes
		return []rpc.DoctorCheckDiagnostic{}, nil
	}
	return s.sessions.survivedFindings(), nil
}

// answerTerminalRefused reports terminal descriptors refused during container
// shell setup (spec-container-5-shell AC-21).
func (s *supervisor) answerTerminalRefused() ([]rpc.DoctorCheckDiagnostic, error) {
	if s.sessions == nil {
		// refuse-by-default: guards answerDoctorCheck -- supervisors without a session table track no refused terminal descriptors
		return []rpc.DoctorCheckDiagnostic{}, nil
	}
	return s.sessions.terminalRefusedFindings(), nil
}

// unhealthyMessage formats the doctor-container-unhealthy finding message.
func unhealthyMessage(name string, failures int, lastError, lastOutput string) string {
	var tb textbuf.Buffer
	tb.Str("container ").Str(name).Str(" is unhealthy: ").Int(int64(failures)).Str(" consecutive failed health checks")
	if lastError != "" {
		tb.Str(": ").Str(lastError)
	}
	if lastOutput != "" {
		tb.Str("; last output: ").Str(lastOutput)
	}
	return tb.String()
}

// answerUnhealthy reports every currently running container with a configured
// health check whose status is unhealthy, sorted by name.
func (s *supervisor) answerUnhealthy() ([]rpc.DoctorCheckDiagnostic, error) {
	type unhealthyEntry struct {
		name       string
		failures   int
		lastError  string
		lastOutput string
	}
	s.mu.Lock()
	entries := make([]unhealthyEntry, 0, len(s.health))
	for name, h := range s.health {
		if h.status != healthStatusUnhealthy {
			continue
		}
		if s.states[name] != StateRunning {
			continue
		}
		cfg, configured := s.desired[name]
		if !configured {
			continue
		}
		if cfg.healthCheck == nil {
			continue
		}
		entries = append(entries, unhealthyEntry{
			name:       name,
			failures:   h.consecutiveFailures,
			lastError:  h.lastError,
			lastOutput: h.lastOutput,
		})
	}
	s.mu.Unlock()

	slices.SortFunc(entries, func(a, b unhealthyEntry) int {
		return strings.Compare(a.name, b.name)
	})
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(entries))
	for _, entry := range entries {
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeUnhealthy,
			Severity: severityWarning,
			Message:  unhealthyMessage(entry.name, entry.failures, entry.lastError, entry.lastOutput),
			Fix:      extensiveListCommand(entry.name),
		})
	}
	return findings, nil
}

// registerSpanningEventCodes declares the spanning doctor codes raised on the
// report bus so recent-events and doctor-coverage see them.
func registerSpanningEventCodes() error {
	return errors.Join(
		diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeImageAbsent}),
		diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeRestarting}),
		diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeStoreOrphan}),
		diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeSessionProcessSurvived}),
		diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeTerminalRefused}),
		diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeUnhealthy}),
	)
}

// setInstanceStatement answers the config statement that sets leaf of the
// named container. value is the upper-case word that stands for the larger
// value the operator chooses.
func setInstanceStatement(name, leaf, value string) string {
	return "set " + configRoot + " " + listInstance + " " + name + " " + leaf + " " + value
}

// runtimeDoctorCheckDecls answers the declarations the plugin sends at Stage
// 1: the checks over the supervisor's records, then the checks over the
// image store (storeDoctorChecks), then the spanning checks
// (spanningDoctorChecks), then each sibling's (sibling.go).
func runtimeDoctorCheckDecls() []rpc.DoctorCheckDecl {
	decls := make([]rpc.DoctorCheckDecl, 0, len(runtimeDoctorChecks)+len(storeDoctorChecks)+len(spanningDoctorChecks))
	for i := range runtimeDoctorChecks {
		decls = append(decls, runtimeDoctorChecks[i].decl)
	}
	for i := range storeDoctorChecks {
		decls = append(decls, storeDoctorChecks[i].decl)
	}
	for i := range spanningDoctorChecks {
		decls = append(decls, spanningDoctorChecks[i].decl)
	}
	// The siblings' checks are read here, at the engine entry, after every
	// sibling registered (sibling.go).
	return append(decls, registeredSiblings.doctorCheckDecls()...)
}

// answerDoctorCheck answers show doctor's request for the check named name:
// one finding, with its fix, for each container that holds a recorded problem
// of the check's kind. A record that carries a cause adds it to the message,
// and one that carries a fix answers it in place of the check's. A check over
// the image store (storeDoctorChecks) is answered by the store, and a
// sibling's check (sibling.go) by the sibling. Note that answerRestarting
// resets restartsSinceStable and clears codeRestarting after a 60s stable run,
// and answerStoreOrphan syncs report-bus issues for orphan layers and volumes.
// A name the plugin did not declare is refused: the daemon asks only
// for declared checks, so only a Ze defect reaches that branch, and an empty
// answer would read as a healthy box.
func (s *supervisor) answerDoctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	for i := range runtimeDoctorChecks {
		check := &runtimeDoctorChecks[i]
		if check.decl.Name != name {
			continue
		}
		if check.kind == problemOutOfMemory {
			s.sampleAllRunningEvents()
		}
		if check.kind == problemProcessLimit {
			s.sampleAllRunningEvents()
		}
		records := s.problemsOf(check.kind)
		findings := make([]rpc.DoctorCheckDiagnostic, 0, len(records))
		for _, record := range records {
			message := "container " + record.name + " " + check.problem
			if record.detail.cause != "" {
				message += ": " + record.detail.cause
			}
			fix := record.detail.fix
			if fix == "" {
				fix = check.fix(record.name)
			}
			findings = append(findings, rpc.DoctorCheckDiagnostic{
				Code:     check.decl.Codes[0],
				Severity: check.severity,
				Message:  message,
				Fix:      fix,
			})
		}
		return findings, nil
	}
	if check := storeDoctorCheckNamed(name); check != nil {
		return check.answer(s.store)
	}
	if check := spanningDoctorCheckNamed(name); check != nil {
		return check.answer(s)
	}
	if check, ok := s.siblings.doctorCheck(name); ok {
		return check.Answer()
	}
	return nil, errors.New("container: the plugin declares no doctor check named " + strconv.Quote(name) +
		", so it cannot answer it; this is a Ze defect")
}

// exampleShowDoctor is the daemon's doctor answer, where a finding under one
// of these codes is read.
const exampleShowDoctor = "ze show doctor"

// exampleShowContainerStore is the image store listing command cited by store
// and orphan diagnostic examples.
const exampleShowContainerStore = "ze show container store"

// containerDiagnosticCodes is the explanation of each code. It is registered
// from register.go, so a build without the plugin holds none of them.
var containerDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeNotPrivileged,
		Title:       "Containers need a daemon that runs as root",
		Description: "The configuration holds a container, and the process that judged it does not run as root. Ze creates a container's namespaces, control group and mounts as root, so it refuses the configuration. Containers run on the appliance and under a root daemon. Run the daemon as root, or remove the container block.",
		Examples:    []string{exampleShowDoctor, "ze show diagnostic " + codeNotPrivileged},
		HostVerdict: true,
	},
	{
		Code:        codeCgroupUnavailable,
		Title:       "The control group hierarchy cannot hold containers",
		Description: "The cgroup v2 hierarchy is not mounted at /sys/fs/cgroup, or a controller a container's limits need cannot be enabled there. The runtime library accepts that mount point only, so no container can be limited and none is started. Mount the unified hierarchy at /sys/fs/cgroup and delegate its memory, pids and cpu controllers to the daemon.",
		Examples:    []string{exampleShowDoctor, "ze show diagnostic " + codeCgroupUnavailable},
		HostVerdict: true,
	},
	{
		Code:        codeSealCopiesBinary,
		Title:       "Each container start copies the ze binary into memory",
		Description: "A container's first process runs from a sealed copy of the ze binary, so the container cannot overwrite the binary on disk. The host refuses the sealed overlay mount, so the runtime library copies the whole binary into memory at each start instead. Containers run, and each start costs the size of the binary in memory. Allow the overlay mount on this host.",
		Examples:    []string{exampleShowDoctor, "ze show diagnostic " + codeSealCopiesBinary},
		HostVerdict: true,
	},
	{
		Code:        codeOutOfMemory,
		Title:       "A container was killed for memory",
		Description: "A container allocated past its memory limit and the kernel killed inside it. The daemon and every other container kept running, and the container's restart policy applied. The finding names the container and its limit. Raise the limit with the container's memory statement, or reduce what the workload uses.",
		Examples:    []string{exampleShowDoctor, "ze show diagnostic " + codeOutOfMemory},
	},
	{
		Code:        codeProcessLimit,
		Title:       "A container reached its process limit",
		Description: "A container tried to create more processes and threads than its process limit allows, and the kernel refused the excess. The container keeps running with the processes it has. The finding names the container and its limit. Raise the limit with the container's process-limit statement.",
		Examples:    []string{exampleShowDoctor, "ze show diagnostic " + codeProcessLimit},
	},
	{
		Code:        codeStopKilled,
		Title:       "A container ignored its stop signal and was killed",
		Description: "Ze sent a container its stop signal, the container was still running when its stop timeout ended, and Ze killed every process of it through its control group. Work the container had not saved is lost. The finding names the container. Raise its stop-timeout statement, or set the stop-signal the workload obeys.",
		Examples:    []string{exampleShowDoctor, "ze show diagnostic " + codeStopKilled},
	},
	{
		Code:        codeCleanupIncomplete,
		Title:       "A container left processes, a control group or a mount behind",
		Description: "A previous run of the daemon left a container's processes, control group or root mount in place, or the cleanup of a container could not finish. Ze removes what it finds before it starts a container again, and reports what the kernel refused to remove. The finding names the container. Restart the container, or reboot when the kernel refuses the removal.",
		Examples:    []string{exampleShowDoctor, "ze show diagnostic " + codeCleanupIncomplete},
	},
	{
		Code:        codeFailed,
		Title:       "A container the configuration enables does not run",
		Description: "The last start of a container failed, so the container holds the failed state and runs nothing. A start fails when the image store cannot answer, when a participant such as the network refuses the container, when the runtime library cannot create it, or when its entrypoint cannot be released; a failed start leaves nothing behind. Ze starts the container again at the next configuration commit and at a restart command. The finding names the container, the step that failed and its cause, and the command that fixes that cause. Fix the cause, then run ze request container restart name NAME.",
		Examples:    []string{exampleShowDoctor, "ze show diagnostic " + codeFailed},
	},
	{
		Code:        codeStopped,
		Title:       "A container ended on its own with a failure",
		Description: "The entrypoint of a container exited by itself with a status other than 0, so the container holds the stopped state and runs nothing; Ze does not start it again by itself. The finding names the container, its exit status and the last lines it wrote to its standard output and standard error, which usually say why it ended. Fix what those lines name, then run ze request container restart name NAME.",
		Examples:    []string{exampleShowDoctor, "ze show diagnostic " + codeStopped},
	},
	{
		Code:        codeImageAbsent,
		Title:       "A container is waiting for an image that is not in the store",
		Description: "The image a configured container names is not in the local image store, so the container holds the waiting-image state and does not run. Ze fetches images only on explicit request. Fetch the image with ze create container image reference REFERENCE; waiting containers start automatically once the fetch finishes.",
		Examples:    []string{exampleShowDoctor, exampleFetchImage, "ze show diagnostic " + codeImageAbsent},
	},
	{
		Code:        codeRestarting,
		Title:       "A container keeps exiting and restarting",
		Description: "A container restarted three or more times since it last ran continuously for 60 seconds. Ze applies exponential backoff between restarts up to 30 seconds and resets the count after a 60-second stable run, a clean stop, disabling, or removing the container. Inspect the container output with ze show container log | limit name NAME.",
		Examples:    []string{exampleShowDoctor, "ze show container log | limit name NAME", "ze show diagnostic " + codeRestarting},
	},
	{
		Code:        codeStoreOrphan,
		Title:       "The image store holds layers or volumes no longer in the configuration",
		Description: "The container image store retains a writable layer or persistent volume belonging to a container or volume that the configuration no longer declares. Clear unused layers with ze clear container layer name NAME, or delete unused volumes with ze delete container volume name VOLUME instance NAME.",
		Examples:    []string{exampleShowDoctor, exampleShowContainerStore, "ze show container volume list", "ze show diagnostic " + codeStoreOrphan},
	},
	{
		Code:        codeSessionProcessSurvived,
		Title:       "A container shell session process survived termination",
		Description: "A shell session ended and Ze sent a hang-up followed by SIGKILL to the session process, yet the process remained alive inside the container. Restart the container to kill all remaining processes through its control group.",
		Examples:    []string{exampleShowDoctor, "ze request container restart name NAME", "ze show diagnostic " + codeSessionProcessSurvived},
	},
	{
		Code:        codeTerminalRefused,
		Title:       "A container sent an invalid terminal descriptor",
		Description: "While opening an interactive shell session, the process inside the container sent a descriptor over the console socket that was not a verified PTY master device. Ze closed the descriptor, killed the entering process, and refused the session. Inspect the container image and logs before retrying.",
		Examples:    []string{exampleShowDoctor, "ze show container log | limit name NAME", "ze show diagnostic " + codeTerminalRefused},
	},
	{
		Code:        codeUnhealthy,
		Title:       "A running container failed its health check",
		Description: "A running container configured with health-check failed the configured number of consecutive probes after its start period. Ze keeps the container running and reports the failure without restarting it. Inspect the latest probe result with ze show container list | limit name NAME | extensive.",
		Examples:    []string{exampleShowDoctor, "ze show container list | limit name NAME | extensive", "ze show diagnostic " + codeUnhealthy},
	},
	{
		Code:         codeKernelCPULimitUnavailable,
		Title:        "The kernel cannot limit a container's CPU time",
		Description:  "The configuration holds a container to run, and the kernel was built without CPU bandwidth control (CONFIG_CFS_BANDWIDTH). Every container has a hard CPU limit, which Ze writes to the cpu.max file of the container's control group, and that file exists only with this option. This is an error: the daemon refuses to start, a reload is refused and ze config validate fails. Run a kernel built with CONFIG_CFS_BANDWIDTH, such as Ze's own runtime kernel, or disable the container.",
		Examples:     []string{exampleShowDoctor, "ze show diagnostic " + codeKernelCPULimitUnavailable},
		RelatedCodes: []string{codeKernelCPULimitUnknown},
	},
	{
		Code:         codeKernelCPULimitUnknown,
		Title:        "Cannot determine whether the kernel can limit a container's CPU time",
		Description:  "The configuration holds a container to run, and Ze could not read the kernel setting that shows CPU bandwidth control (CONFIG_CFS_BANDWIDTH): /proc/sys/kernel could not be read. This is a warning: the daemon starts, and a container fails to start if the kernel has no hard CPU limit. Make /proc readable to the process that judged the configuration, then read the doctor answer again.",
		Examples:     []string{exampleShowDoctor, "ze show diagnostic " + codeKernelCPULimitUnknown},
		RelatedCodes: []string{codeKernelCPULimitUnavailable},
	},
}
