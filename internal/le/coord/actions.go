// Design: docs/architecture/core-design.md -- multi-agent coordination board CLI

package coord

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	leaction "github.com/ze-software/ze/internal/le/le/action"
)

const (
	areaName = "coord"

	verbReport    = "report"
	verbClaim     = "claim"
	verbCheck     = "check"
	verbRelease   = "release"
	verbClean     = "clean"
	verbHeartbeat = "heartbeat"

	kwAgent      = "agent"
	kwHarness    = "harness"
	kwBlock      = "block"
	kwSession    = "session"
	kwTranscript = "transcript"
	kwSpec       = "spec"
	kwPaths      = "paths"
	kwStatus     = "status"
	kwNotes      = "notes"
	kwPID        = "pid"
	kwForce      = "force"
	kwStale      = "stale"
	kwStall      = "stall"

	stoppedPruneGrace = 5 * time.Minute
)

var (
	harnessValues = []string{"claude", "codex", "antigravity", harnessOther}
	harnessHelp   = map[string]string{
		"claude":      "Claude Code session",
		"codex":       "OpenAI Codex CLI session",
		"antigravity": "Antigravity agent session",
		harnessOther:  "any other agent or manual operator",
	}
	statusValues = []string{statusActive, statusWaiting, statusIdle, statusDone}
	statusHelp   = map[string]string{
		statusActive:  "actively working on the claimed spec and paths",
		statusWaiting: "paused or waiting while retaining ownership",
		statusIdle:    "not currently claiming any spec or path",
		statusDone:    "completed work",
	}
)

// AgentStatus combines an agent's persisted claim with its evaluated live health.
type AgentStatus struct {
	AgentClaim
	HealthStatus
}

// HostSummary summarizes one remote build host's active leases and waiters.
type HostSummary struct {
	Host     string   `json:"host"`
	MaxSlots int      `json:"max-slots"`
	Active   int      `json:"active"`
	Queued   int      `json:"queued"`
	Holders  []string `json:"holders,omitempty"`
}

// BoardReport is the structured answer of `le coord report`.
type BoardReport struct {
	Agents      []AgentStatus  `json:"agents"`
	Attention   []AgentStatus  `json:"attention,omitempty"`
	SpecRollups []SpecRollup   `json:"spec-rollups,omitempty"`
	Conflicts   []PairConflict `json:"conflicts"`
	Hosts       []HostSummary  `json:"hosts"`
}

// Text renders BoardReport as a human-readable summary.
func (r BoardReport) Text() string {
	var tb textbuf.Buffer
	if len(r.Agents) == 0 {
		tb.Str("Coordination board is empty.\n")
	} else {
		tb.Str("AGENT          HARNESS      HEALTH   ACTIVITY                   SPEC                              PATHS / NOTES\n")
		tb.Str("---------------------------------------------------------------------------------------------------------------------------------------\n")
		for i := range r.Agents {
			a := &r.Agents[i]
			spec := a.Spec
			if spec == "" {
				spec = "-"
			}
			paths := strings.Join(a.Paths, ", ")
			if paths == "" {
				paths = "-"
			}
			tail := paths
			if a.Notes != "" {
				tail = paths + "  [" + a.Notes + "]"
			}
			fmt.Fprintf(&tb, "%-14s %-12s %-8s %-26s %-33s %s\n",
				truncateCol(a.Agent, 14),
				truncateCol(a.Harness, 12),
				truncateCol(a.Health, 8),
				truncateCol(a.Signal, 26),
				truncateCol(spec, 33),
				truncateCol(tail, 70))
		}
		if len(r.Attention) > 0 {
			fmt.Fprintf(&tb, "\nATTENTION (%d stalled/stopped/dead):\n", len(r.Attention))
			for i := range r.Attention {
				a := &r.Attention[i]
				fmt.Fprintf(&tb, "  ! %-14s %-8s (%s) — release: ./le coord release agent %s\n",
					a.Agent, a.Health, a.Signal, a.Agent)
			}
		}
		if len(r.SpecRollups) > 0 {
			tb.Str("\nSPECS:\n")
			for _, sr := range r.SpecRollups {
				flag := ""
				if sr.NoActiveWorker {
					flag = "  [NO ACTIVE WORKER]"
				}
				fmt.Fprintf(&tb, "  %-42s working=%d queued=%d quiet=%d stalled=%d%s (%s)\n",
					truncateCol(sr.Spec, 42), sr.Working, sr.Queued, sr.Quiet, sr.Stalled, flag,
					strings.Join(sr.Agents, ", "))
			}
		}
		if len(r.Conflicts) > 0 {
			fmt.Fprintf(&tb, "\nCONFLICTS (%d):\n", len(r.Conflicts))
			for _, c := range r.Conflicts {
				fmt.Fprintf(&tb, "  ! %s <-> %s (spec=%v, overlaps=%v)\n",
					c.AgentA, c.AgentB, c.SpecConflict, c.PathOverlaps)
			}
		} else {
			tb.Str("\nConflicts: none\n")
		}
	}

	for _, h := range r.Hosts {
		if h.Active == 0 {
			fmt.Fprintf(&tb, "Host %s: free (0/%d slots, queue=%d)\n", h.Host, h.MaxSlots, h.Queued)
		} else {
			fmt.Fprintf(&tb, "Host %s: %d/%d slots (queue=%d): %s\n",
				h.Host, h.Active, h.MaxSlots, h.Queued, strings.Join(h.Holders, ", "))
		}
	}
	return tb.String()
}

// CheckReport is the structured answer of `le coord check`.
type CheckReport struct {
	OK        bool       `json:"ok"`
	Conflicts []Conflict `json:"conflicts"`
}

// Text renders CheckReport for operators.
func (r CheckReport) Text() string {
	if r.OK {
		return "OK: no spec or path overlap\n"
	}
	var tb textbuf.Buffer
	for _, c := range r.Conflicts {
		health := ""
		if c.Health != "" {
			health = " [" + c.Health
			if c.Signal != "" {
				health += ": " + c.Signal
			}
			health += "]"
		}
		fmt.Fprintf(&tb, "CONFLICT with %s (%s%s): %s\n", c.WithAgent, c.Status, health, c.Reason)
	}
	return tb.String()
}

// ClaimResult is the structured answer of `claim`, `heartbeat`, and `release`.
type ClaimResult struct {
	Claim     AgentClaim `json:"claim"`
	Conflicts []Conflict `json:"conflicts,omitempty"`
}

// Text renders ClaimResult for operators.
func (r ClaimResult) Text() string {
	var tb textbuf.Buffer
	fmt.Fprintf(&tb, "%s: status=%s spec=%s paths=%d\n",
		r.Claim.Agent, r.Claim.Status, nonEmptyOrDash(r.Claim.Spec), len(r.Claim.Paths))
	for _, c := range r.Conflicts {
		fmt.Fprintf(&tb, "  forced past conflict with %s: %s\n", c.WithAgent, c.Reason)
	}
	return tb.String()
}

// CleanReport is the structured answer of `le coord clean`.
type CleanReport struct {
	Pruned           []string `json:"pruned"`
	ActivitiesPruned int      `json:"activities-pruned,omitempty"`
}

// Text renders CleanReport for operators.
func (r CleanReport) Text() string {
	if len(r.Pruned) == 0 {
		return "coord clean: no stalled, stopped, or dead agent claims\n"
	}
	var tb textbuf.Buffer
	fmt.Fprintf(&tb, "coord clean: marked %d agent claim(s) idle: %s\n", len(r.Pruned), strings.Join(r.Pruned, ", "))
	return tb.String()
}

func area() leaction.Area {
	return leaction.New(areaName,
		leaction.Action{
			Verb:    verbReport,
			Default: true,
			Summary: "show agent claims, live activity, stalls, and hosts",
			Why:     "show every agent's claims, live hook/slot/transcript activity, stalled or stopped alerts, spec rollups, overlaps, and remote host slots",
			Parameters: []leaction.Parameter{
				{Keyword: kwStall, Kind: leaction.KindDuration, Value: "duration", Requirement: leaction.Optional,
					Help: "inactivity window before reporting STALLED (default 30m)"},
			},
			AnswerArgs: answerReport,
		},
		leaction.Action{
			Verb:    verbClaim,
			Summary: "register or update an agent's spec and path claims",
			Why:     "register an agent on the coordination board and check its spec and paths against other active agents",
			Parameters: []leaction.Parameter{
				{Keyword: kwAgent, Kind: leaction.KindLabel, Value: kwAgent, Requirement: leaction.Required,
					Help: "unique agent identifier (for example win1-codex)"},
				{Keyword: kwHarness, Kind: leaction.KindEnum, Value: kwHarness, Values: harnessValues, ValueHelp: harnessHelp, Requirement: leaction.Optional,
					Help: "agent harness running this session"},
				{Keyword: kwBlock, Kind: leaction.KindString, Value: kwBlock, Requirement: leaction.Optional,
					Help: "Rex block or session identifier (defaults to REX_BLOCK)"},
				{Keyword: kwSession, Kind: leaction.KindString, Value: "id", Requirement: leaction.Optional,
					Help: "harness session ID for automatic hook heartbeats"},
				{Keyword: kwTranscript, Kind: leaction.KindPath, Value: "path", Requirement: leaction.Optional,
					Help: "agent transcript file path for activity mtime tracking"},
				{Keyword: kwSpec, Kind: leaction.KindString, Value: kwSpec, Requirement: leaction.Optional,
					Help: "spec file or stem owned by this agent"},
				{Keyword: kwPaths, Kind: leaction.KindList, Value: kwPaths, Requirement: leaction.Optional,
					Help: "comma-separated repo-relative paths claimed"},
				{Keyword: kwStatus, Kind: leaction.KindEnum, Value: kwStatus, Values: statusValues, ValueHelp: statusHelp, Requirement: leaction.Optional,
					Help: "claim status (defaults to active)"},
				{Keyword: kwNotes, Kind: leaction.KindString, Value: kwNotes, Requirement: leaction.Optional,
					Help: "short status note"},
				{Keyword: kwPID, Kind: leaction.KindUint, Value: kwPID, Requirement: leaction.Optional,
					Help: "process ID for dead-session pruning"},
				{Keyword: kwForce, Kind: leaction.KindSwitch,
					Help: "record the claim even if it overlaps another active agent"},
			},
			AnswerArgs: answerClaim,
		},
		leaction.Action{
			Verb:    verbHeartbeat,
			Does:    "run",
			Summary: "record live progress heartbeat for a claimed agent",
			Why:     "refresh an active agent's heartbeat timestamp and optional progress note without changing its claimed paths",
			Parameters: []leaction.Parameter{
				{Keyword: kwAgent, Kind: leaction.KindLabel, Value: kwAgent, Requirement: leaction.Required,
					Help: "agent identifier"},
				{Keyword: kwNotes, Kind: leaction.KindString, Value: kwNotes, Requirement: leaction.Optional,
					Help: "updated progress note"},
				{Keyword: kwBlock, Kind: leaction.KindString, Value: kwBlock, Requirement: leaction.Optional,
					Help: "Rex block identifier if changed"},
			},
			AnswerArgs: answerHeartbeat,
		},
		leaction.Action{
			Verb:    verbCheck,
			Summary: "check whether a spec or path set overlaps another agent",
			Why:     "check spec and path overlap against active agents without modifying the board",
			Parameters: []leaction.Parameter{
				{Keyword: kwAgent, Kind: leaction.KindLabel, Value: kwAgent, Requirement: leaction.Optional,
					Help: "exclude this agent's own existing claim"},
				{Keyword: kwSpec, Kind: leaction.KindString, Value: kwSpec, Requirement: leaction.Optional,
					Help: "spec file or stem to check"},
				{Keyword: kwPaths, Kind: leaction.KindList, Value: kwPaths, Requirement: leaction.Optional,
					Help: "comma-separated repo-relative paths to check"},
			},
			AnswerArgs: answerCheck,
		},
		leaction.Action{
			Verb:    verbRelease,
			Does:    "run",
			Summary: "mark an agent idle and clear its spec and paths",
			Why:     "clear an agent's active spec and path claims once its work is finished or handed over",
			Parameters: []leaction.Parameter{
				{Keyword: kwAgent, Kind: leaction.KindLabel, Value: kwAgent, Requirement: leaction.Required,
					Help: "agent identifier to mark idle"},
				{Keyword: kwNotes, Kind: leaction.KindString, Value: kwNotes, Requirement: leaction.Optional,
					Help: "closing note"},
			},
			AnswerArgs: answerRelease,
		},
		leaction.Action{
			Verb:    verbClean,
			Summary: "prune dead, stopped, or stalled active agent claims",
			Why:     "mark dead, stopped, or stalled agent claims idle while preserving agents with live hook, slot, or transcript activity",
			Parameters: []leaction.Parameter{
				{Keyword: kwStale, Kind: leaction.KindDuration, Value: "duration", Requirement: leaction.Optional,
					Help: "max inactivity before pruning a claim (default 30m)"},
			},
			AnswerArgs: answerClean,
		},
	)
}

// Actions answers the command table.
func Actions() leaction.List { return area().Actions() }

// Subs answers the one-line command summary.
func Subs() string { return area().Subs() }

// Answer dispatches `le coord`.
func Answer(args []string) (any, int) { return area().Answer(args) }

func stateDirOrReport() (string, bool) {
	dir, err := DefaultStateDir(os.Environ())
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"coord: cannot resolve coordination state directory",
			"multi-agent coordination requires a writable state directory",
			"set ZE_COORD_STATE_DIR or HOME and run ./le coord report again"))
		return "", false
	}
	return dir, true
}

func answerReport(args leaction.Arguments) (any, int) {
	stallAfter := StallAfter()
	if args.Has(kwStall) {
		parsed, err := time.ParseDuration(args.One(kwStall))
		if err != nil || parsed <= 0 {
			return nil, area().Refuse(verbReport, opererr.New(
				"coord report stall duration must be positive",
				"stall bounds how long a silent claim without a slot runs before reporting STALLED",
				"./le coord report stall 30m"))
		}
		stallAfter = parsed
	}
	quietAfter := min(QuietAfter(), stallAfter)

	dir, ok := stateDirOrReport()
	if !ok {
		return nil, 2
	}
	pulses := LoadActivities(dir)
	localActive, localWaiting := LocalJobSnapshot(os.Environ())

	var report BoardReport
	err := WithState(dir, func(st *State) (bool, error) {
		nowTime := time.Now()
		now := float64(nowTime.UnixNano()) / float64(time.Second)

		names := make([]string, 0, len(st.Agents))
		for name := range st.Agents {
			names = append(names, name)
		}
		slices.Sort(names)

		report.Agents = make([]AgentStatus, 0, len(names))
		for _, name := range names {
			claim := st.Agents[name]
			if claim == nil {
				continue
			}
			health := EvaluateAgentHealth(claim, st, pulses, localActive, localWaiting, nowTime, quietAfter, stallAfter)
			row := AgentStatus{AgentClaim: *claim, HealthStatus: health}
			report.Agents = append(report.Agents, row)
			if health.NeedsAttention {
				report.Attention = append(report.Attention, row)
			}
		}
		report.SpecRollups = BuildSpecRollups(report.Agents)
		report.Conflicts = AllConflicts(st)
		if report.Conflicts == nil {
			report.Conflicts = []PairConflict{}
		}

		hostNames := sortedHostNames(st.Hosts)
		report.Hosts = make([]HostSummary, 0, len(hostNames))
		for _, hname := range hostNames {
			hs := st.Hosts[hname]
			holders := make([]string, 0, len(hs.Holders))
			for _, h := range hs.Holders {
				if h.ExpiresAt > 0 && now > h.ExpiresAt {
					continue
				}
				elapsed := max(0, int64(now-h.GrantedAt))
				tag := fmt.Sprintf("%s(%ds", h.Agent, elapsed)
				if h.Exclusive {
					tag += ",excl"
				}
				tag += ")"
				holders = append(holders, tag)
			}
			report.Hosts = append(report.Hosts, HostSummary{
				Host:     hname,
				MaxSlots: hs.MaxSlots,
				Active:   len(holders),
				Queued:   len(hs.Queue),
				Holders:  holders,
			})
		}
		return false, nil
	})
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"coord report: cannot read coordination state",
			"board state could not be locked or parsed",
			"check "+dir+" permissions and retry"))
		return nil, 1
	}
	return report, 0
}

func answerClaim(args leaction.Arguments) (any, int) {
	if !args.Has(kwAgent) {
		return nil, area().Refuse(verbClaim, opererr.New(
			"coord claim needs agent <name>",
			"every claim belongs to a named agent on the coordination board",
			"./le coord claim agent <name> [spec <spec>] [paths <p1,p2>]"))
	}
	dir, ok := stateDirOrReport()
	if !ok {
		return nil, 2
	}

	agent := args.One(kwAgent)
	spec := strings.TrimSpace(args.One(kwSpec))
	paths := NormalizePaths(args.Values(kwPaths))
	status := statusActive
	if args.Has(kwStatus) {
		status = args.One(kwStatus)
	}
	force := args.Has(kwForce)

	var pid uint64
	if args.Has(kwPID) {
		parsed, err := strconv.ParseUint(args.One(kwPID), 10, 64)
		if err == nil {
			pid = parsed
		}
	}

	var result ClaimResult
	var conflicts []Conflict
	now := roundSeconds(float64(time.Now().UnixNano()) / float64(time.Second))
	err := WithState(dir, func(st *State) (bool, error) {
		if isClaimActive(status) {
			conflicts = FindConflicts(st, agent, spec, paths)
			if len(conflicts) > 0 && !force {
				return false, nil
			}
		}
		prev := st.Agents[agent]
		harness := harnessOther
		block := os.Getenv("REX_BLOCK")
		sessionID := ""
		transcript := ""
		notes := ""
		prevPID := uint64(0)
		if prev != nil {
			if prev.Harness != "" {
				harness = prev.Harness
			}
			if prev.Block != "" {
				block = prev.Block
			}
			sessionID = prev.SessionID
			transcript = prev.TranscriptPath
			notes = prev.Notes
			prevPID = prev.PID
		}
		if args.Has(kwHarness) {
			harness = args.One(kwHarness)
		}
		if args.Has(kwBlock) {
			block = args.One(kwBlock)
		}
		if args.Has(kwSession) {
			sessionID = args.One(kwSession)
		}
		if args.Has(kwTranscript) {
			transcript = args.One(kwTranscript)
		}
		if args.Has(kwNotes) {
			notes = args.One(kwNotes)
		}
		if args.Has(kwPID) {
			prevPID = pid
		}

		claim := &AgentClaim{
			Agent:           agent,
			Harness:         harness,
			Block:           block,
			SessionID:       sessionID,
			TranscriptPath:  transcript,
			PID:             prevPID,
			Status:          status,
			Spec:            spec,
			Paths:           paths,
			Notes:           notes,
			UpdatedAt:       now,
			LastHeartbeatAt: now,
		}
		st.Agents[agent] = claim
		result = ClaimResult{Claim: *claim, Conflicts: conflicts}
		return true, nil
	})
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"coord claim: failed to update coordination board",
			"board state could not be locked or written",
			"check "+dir+" permissions and retry"))
		return nil, 1
	}
	if len(conflicts) > 0 && !force {
		return CheckReport{OK: false, Conflicts: conflicts}, 2
	}
	_ = TouchActivity(dir, ActivityPulse{
		Agent:          result.Claim.Agent,
		SessionID:      result.Claim.SessionID,
		Block:          result.Claim.Block,
		Harness:        result.Claim.Harness,
		Event:          "claim",
		TranscriptPath: result.Claim.TranscriptPath,
		At:             now,
	})
	return result, 0
}

func answerHeartbeat(args leaction.Arguments) (any, int) {
	if !args.Has(kwAgent) {
		return nil, area().Refuse(verbHeartbeat, opererr.New(
			"coord heartbeat needs agent <name>",
			"heartbeat updates live progress for a registered agent",
			"./le coord heartbeat agent <name> [notes <text>]"))
	}
	dir, ok := stateDirOrReport()
	if !ok {
		return nil, 2
	}
	agent := args.One(kwAgent)
	now := roundSeconds(float64(time.Now().UnixNano()) / float64(time.Second))
	var result ClaimResult
	var missing bool
	err := WithState(dir, func(st *State) (bool, error) {
		entry := st.Agents[agent]
		if entry == nil {
			missing = true
			return false, nil
		}
		if args.Has(kwNotes) {
			entry.Notes = args.One(kwNotes)
		}
		if args.Has(kwBlock) {
			entry.Block = args.One(kwBlock)
		}
		entry.LastHeartbeatAt = now
		result = ClaimResult{Claim: *entry}
		return true, nil
	})
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"coord heartbeat: failed to update coordination board",
			"board state could not be locked or written",
			"check "+dir+" permissions and retry"))
		return nil, 1
	}
	if missing {
		leaction.ReportError(opererr.New(
			"unknown agent "+agent,
			"register or claim the agent before sending heartbeats",
			"./le coord claim agent "+agent))
		return nil, 2
	}
	_ = TouchActivity(dir, ActivityPulse{
		Agent:          result.Claim.Agent,
		SessionID:      result.Claim.SessionID,
		Block:          result.Claim.Block,
		Harness:        result.Claim.Harness,
		Event:          "heartbeat",
		TranscriptPath: result.Claim.TranscriptPath,
		At:             now,
	})
	return result, 0
}

func answerCheck(args leaction.Arguments) (any, int) {
	dir, ok := stateDirOrReport()
	if !ok {
		return nil, 2
	}
	agent := args.One(kwAgent)
	spec := strings.TrimSpace(args.One(kwSpec))
	paths := NormalizePaths(args.Values(kwPaths))
	pulses := LoadActivities(dir)
	localActive, localWaiting := LocalJobSnapshot(os.Environ())
	quietAfter := QuietAfter()
	stallAfter := StallAfter()

	var report CheckReport
	err := WithState(dir, func(st *State) (bool, error) {
		nowTime := time.Now()
		conflicts := FindConflicts(st, agent, spec, paths)
		for i := range conflicts {
			other := st.Agents[conflicts[i].WithAgent]
			hs := EvaluateAgentHealth(other, st, pulses, localActive, localWaiting, nowTime, quietAfter, stallAfter)
			conflicts[i].Health = hs.Health
			conflicts[i].Signal = hs.Signal
		}
		if conflicts == nil {
			conflicts = []Conflict{}
		}
		report = CheckReport{OK: len(conflicts) == 0, Conflicts: conflicts}
		return false, nil
	})
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"coord check: cannot read coordination state",
			"board state could not be locked or parsed",
			"check "+dir+" permissions and retry"))
		return nil, 2
	}
	if !report.OK {
		return report, 1
	}
	return report, 0
}

func answerRelease(args leaction.Arguments) (any, int) {
	if !args.Has(kwAgent) {
		return nil, area().Refuse(verbRelease, opererr.New(
			"coord release needs agent <name>",
			"release clears the named agent's active spec and path claims",
			"./le coord release agent <name>"))
	}
	dir, ok := stateDirOrReport()
	if !ok {
		return nil, 2
	}
	agent := args.One(kwAgent)
	var result ClaimResult
	var missing bool
	err := WithState(dir, func(st *State) (bool, error) {
		entry := st.Agents[agent]
		if entry == nil {
			missing = true
			return false, nil
		}
		entry.Status = statusIdle
		entry.Spec = ""
		entry.Paths = nil
		if args.Has(kwNotes) {
			entry.Notes = args.One(kwNotes)
		}
		entry.UpdatedAt = roundSeconds(float64(time.Now().UnixNano()) / float64(time.Second))
		result = ClaimResult{Claim: *entry}
		return true, nil
	})
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"coord release: failed to update coordination board",
			"board state could not be locked or written",
			"check "+dir+" permissions and retry"))
		return nil, 1
	}
	if missing {
		leaction.ReportError(opererr.New(
			"unknown agent "+agent,
			"only registered agents can be released",
			"./le coord report"))
		return nil, 2
	}
	return result, 0
}

func answerClean(args leaction.Arguments) (any, int) {
	staleAge := StallAfter()
	explicitStale := false
	if args.Has(kwStale) {
		parsed, err := time.ParseDuration(args.One(kwStale))
		if err != nil || parsed <= 0 {
			return nil, area().Refuse(verbClean, opererr.New(
				"coord clean stale duration must be positive",
				"stale bounds how old a silent claim may be before pruning",
				"./le coord clean stale 30m"))
		}
		staleAge = parsed
		explicitStale = true
	}
	quietAfter := min(QuietAfter(), staleAge)

	dir, ok := stateDirOrReport()
	if !ok {
		return nil, 2
	}
	pulses := LoadActivities(dir)
	localActive, localWaiting := LocalJobSnapshot(os.Environ())

	now := time.Now()
	var report CleanReport
	err := WithState(dir, func(st *State) (bool, error) {
		names := make([]string, 0, len(st.Agents))
		for name := range st.Agents {
			names = append(names, name)
		}
		slices.Sort(names)

		for _, name := range names {
			entry := st.Agents[name]
			if entry == nil || !isClaimActive(entry.Status) {
				continue
			}
			hs := EvaluateAgentHealth(entry, st, pulses, localActive, localWaiting, now, quietAfter, staleAge)
			pruneReason := ""
			switch hs.Health {
			case HealthDead:
				pruneReason = "pruned (pid exited)"
			case HealthStalled:
				pruneReason = "pruned (stalled: " + hs.Signal + ")"
			case HealthStopped:
				if explicitStale || time.Duration(hs.IdleSeconds)*time.Second >= stoppedPruneGrace {
					pruneReason = "pruned (" + hs.Signal + ")"
				}
			}
			if pruneReason == "" {
				continue
			}
			entry.Status = statusIdle
			entry.Spec = ""
			entry.Paths = nil
			entry.Notes = pruneReason
			entry.UpdatedAt = roundSeconds(float64(now.UnixNano()) / float64(time.Second))
			report.Pruned = append(report.Pruned, name)
		}
		if report.Pruned == nil {
			report.Pruned = []string{}
		}
		return len(report.Pruned) > 0, nil
	})
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"coord clean: failed to update coordination board",
			"board state could not be locked or written",
			"check "+dir+" permissions and retry"))
		return nil, 1
	}
	report.ActivitiesPruned = PruneOldActivities(dir, now, activityMaxAge)
	return report, 0
}

func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func truncateCol(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	if maxLen <= 3 {
		return s[:maxLen]
	}
	return s[:maxLen-3] + "..."
}

func nonEmptyOrDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
