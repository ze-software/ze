// Design: docs/architecture/core-design.md -- remote host slot queue CLI

package host

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/coord"
	leaction "github.com/ze-software/ze/internal/le/le/action"
)

const (
	areaName = "coord host"

	verbReport    = "report"
	verbRun       = "run"
	verbAcquire   = "acquire"
	verbRelease   = "release"
	verbCancel    = "cancel"
	verbGrant     = "grant"
	verbConfigure = "configure"

	kwHost      = "host"
	kwAgent     = "agent"
	kwPurpose   = "purpose"
	kwBlock     = "block"
	kwTTL       = "ttl"
	kwTimeout   = "timeout"
	kwWait      = "wait"
	kwExclusive = "exclusive"
	kwPriority  = "priority"
	kwCommand   = "command"
	kwNotes     = "notes"
	kwForce     = "force"
	kwSlots     = "slots"

	helpHostPool = "remote host pool name"
	helpRexBlock = "Rex block or session identifier"
)

// HostStatusReport is the structured answer of `le coord host report`.
type HostStatusReport struct {
	Hosts []HostDetail `json:"hosts"`
}

// HostDetail describes one remote host's slots, rules, waiters, and history.
type HostDetail struct {
	Host          string               `json:"host"`
	MaxSlots      int                  `json:"max-slots"`
	Mode          string               `json:"mode"`
	Holders       []coord.Lease        `json:"holders"`
	Queue         []coord.Waiter       `json:"queue"`
	PriorityRules []coord.PriorityRule `json:"priority-rules"`
	History       []coord.LeaseHistory `json:"history"`
}

// Text renders HostStatusReport for operators.
func (r HostStatusReport) Text() string {
	var tb textbuf.Buffer
	now := nowSec()
	for _, h := range r.Hosts {
		if len(h.Holders) > 0 {
			fmt.Fprintf(&tb, "Host %s: slots %d/%d (mode=%s)\n", h.Host, len(h.Holders), h.MaxSlots, h.Mode)
			for i, holder := range h.Holders {
				elapsed := max(0, int64(now-holder.GrantedAt))
				rem := max(0, int64(holder.ExpiresAt-now))
				hmode := modeShared
				if holder.Exclusive {
					hmode = kwExclusive
				}
				fmt.Fprintf(&tb, "  [%d/%d] %s (mode=%s%s, block=%s, elapsed=%ds, ttl_rem=%ds): %s\n",
					i+1, h.MaxSlots, holder.Agent, hmode, prioTag(holder.Priority, holder.PriorityRule),
					dashIfEmpty(holder.Block), elapsed, rem, dashIfEmpty(holder.Purpose))
			}
		} else {
			fmt.Fprintf(&tb, "Host %s: FREE (slots 0/%d, mode=shared)\n", h.Host, h.MaxSlots)
		}
		if len(h.PriorityRules) > 0 {
			parts := make([]string, 0, len(h.PriorityRules))
			for _, rule := range h.PriorityRules {
				kws := strings.Join(rule.Keywords, "/")
				if kws == "" {
					kws = "-"
				}
				agents := strings.Join(rule.Agents, "/")
				if agents == "" {
					agents = "-"
				}
				parts = append(parts, fmt.Sprintf("%s(p=%d, kw=%s, agents=%s)", rule.Name, rule.Priority, kws, agents))
			}
			fmt.Fprintf(&tb, "  priority rules: %s\n", strings.Join(parts, ", "))
		} else {
			tb.Str("  priority rules: none (FIFO)\n")
		}
		fmt.Fprintf(&tb, "  queue (%d):\n", len(h.Queue))
		for i, w := range h.Queue {
			waitS := max(0, int64(now-w.RequestedAt))
			excl := ""
			if w.Exclusive {
				excl = " [exclusive]"
			}
			eff := EffectivePriority(w.Priority, w.RequestedAt, now)
			effTag := prioTag(eff, w.PriorityRule)
			fmt.Fprintf(&tb, "    #%d %s%s%s (wait=%ds, block=%s) %s\n",
				i+1, w.Agent, excl, effTag, waitS, dashIfEmpty(w.Block), dashIfEmpty(w.Purpose))
		}
		histStart := max(0, len(h.History)-5)
		if histStart < len(h.History) {
			recent := h.History[histStart:]
			fmt.Fprintf(&tb, "  recent (%d):\n", len(recent))
			for _, item := range recent {
				exp := ""
				if item.Expired {
					exp = " [EXPIRED]"
				}
				fmt.Fprintf(&tb, "    %-14s %5.0fs  %s%s\n",
					item.Agent, item.DurationS, dashIfEmpty(item.Purpose), exp)
			}
		}
	}
	return tb.String()
}

// AcquireResult is the structured answer of `acquire` and `grant`.
type AcquireResult struct {
	Host     string      `json:"host"`
	Granted  bool        `json:"granted"`
	Lease    coord.Lease `json:"lease,omitzero"`
	QueuePos int         `json:"queue-pos,omitempty"`
	Active   int         `json:"active"`
	MaxSlots int         `json:"max-slots"`
}

// Text renders AcquireResult for operators.
func (r AcquireResult) Text() string {
	if r.Granted {
		mode := modeShared
		if r.Lease.Exclusive {
			mode = kwExclusive
		}
		return fmt.Sprintf("GRANTED (host=%s, slot %d/%d, %s%s): %s holds lease\n",
			r.Host, r.Active, r.MaxSlots, mode, prioTag(r.Lease.Priority, r.Lease.PriorityRule), r.Lease.Agent)
	}
	return fmt.Sprintf("QUEUED (host=%s, pos=#%d%s): slots %d/%d active\n",
		r.Host, r.QueuePos, prioTag(r.Lease.Priority, r.Lease.PriorityRule), r.Active, r.MaxSlots)
}

// ReleaseResult is the structured answer of `release` and `cancel`.
type ReleaseResult struct {
	Host     string        `json:"host"`
	Released []coord.Lease `json:"released,omitempty"`
	Promoted []coord.Lease `json:"promoted,omitempty"`
	Removed  int           `json:"removed,omitempty"`
	MaxSlots int           `json:"max-slots"`
}

// Text renders ReleaseResult for operators.
func (r ReleaseResult) Text() string {
	if len(r.Released) == 0 && r.Removed > 0 {
		return fmt.Sprintf("canceled %d queued waiter(s) on %s\n", r.Removed, r.Host)
	}
	if len(r.Released) == 0 {
		return fmt.Sprintf("host %s is free\n", r.Host)
	}
	names := make([]string, 0, len(r.Released))
	for _, h := range r.Released {
		names = append(names, h.Agent)
	}
	if len(r.Promoted) > 0 {
		prom := make([]string, 0, len(r.Promoted))
		for _, p := range r.Promoted {
			prom = append(prom, p.Agent)
		}
		return fmt.Sprintf("RELEASED %s on %s; PROMOTED %s\n", strings.Join(names, ", "), r.Host, strings.Join(prom, ", "))
	}
	return fmt.Sprintf("RELEASED %s on %s\n", strings.Join(names, ", "), r.Host)
}

// ConfigureResult is the structured answer of `configure`.
type ConfigureResult struct {
	Host     string        `json:"host"`
	MaxSlots int           `json:"max-slots"`
	Promoted []coord.Lease `json:"promoted,omitempty"`
}

// Text renders ConfigureResult for operators.
func (r ConfigureResult) Text() string {
	if len(r.Promoted) > 0 {
		prom := make([]string, 0, len(r.Promoted))
		for _, p := range r.Promoted {
			prom = append(prom, p.Agent)
		}
		return fmt.Sprintf("CONFIGURED %s max-slots=%d; PROMOTED %s\n", r.Host, r.MaxSlots, strings.Join(prom, ", "))
	}
	return fmt.Sprintf("CONFIGURED %s max-slots=%d\n", r.Host, r.MaxSlots)
}

func area() leaction.Area {
	return leaction.New(areaName,
		leaction.Action{
			Verb:    verbReport,
			Default: true,
			Summary: "show remote host compile slots, queue, and history",
			Why:     "show active leases, priority rules, queued waiters, and recent history for remote compile hosts",
			Parameters: []leaction.Parameter{
				{Keyword: kwHost, Kind: leaction.KindLabel, Value: kwHost, Requirement: leaction.Optional,
					Help: "host name to filter (defaults to all hosts)"},
			},
			AnswerArgs: answerReport,
		},
		leaction.Action{
			Verb:    verbRun,
			Summary: "acquire a host slot, run a command with heartbeat, release",
			Why:     "wait for a slot on a remote build host, keep the short-TTL lease renewed while the command runs, and release on exit",
			Parameters: []leaction.Parameter{
				{Keyword: kwHost, Kind: leaction.KindLabel, Value: kwHost, Requirement: leaction.Required,
					Help: "remote host pool name (for example claude)"},
				{Keyword: kwAgent, Kind: leaction.KindLabel, Value: kwAgent, Requirement: leaction.Required,
					Help: "agent requesting the host slot"},
				{Keyword: kwPurpose, Kind: leaction.KindString, Value: kwPurpose, Requirement: leaction.Required,
					Help: "short description of the remote compile/test work"},
				{Keyword: kwBlock, Kind: leaction.KindString, Value: kwBlock, Requirement: leaction.Optional,
					Help: helpRexBlock},
				{Keyword: kwTTL, Kind: leaction.KindDuration, Value: kwTTL, Requirement: leaction.Optional,
					Help: "heartbeat lease TTL (default 120s, minimum 15s)"},
				{Keyword: kwTimeout, Kind: leaction.KindDuration, Value: kwTimeout, Requirement: leaction.Optional,
					Help: "maximum wait for slot acquisition (default 30m)"},
				{Keyword: kwExclusive, Kind: leaction.KindSwitch,
					Help: "require exclusive access to all slots on the host"},
				{Keyword: kwPriority, Kind: leaction.KindString, Value: kwPriority, Requirement: leaction.Optional,
					Help: "queue priority: auto, normal, high, rule, or int"},
				{Keyword: kwCommand, Kind: leaction.KindArgv, Value: "argv", Requirement: leaction.Required,
					Help: "command to run while holding the slot (rest of line)"},
			},
			AnswerArgs: answerRun,
		},
		leaction.Action{
			Verb:    verbAcquire,
			Does:    verbRun,
			Summary: "request or wait for a remote host slot",
			Why:     "acquire a shared or exclusive slot on a remote build host, or enqueue and wait until granted",
			Parameters: []leaction.Parameter{
				{Keyword: kwHost, Kind: leaction.KindLabel, Value: kwHost, Requirement: leaction.Required,
					Help: helpHostPool},
				{Keyword: kwAgent, Kind: leaction.KindLabel, Value: kwAgent, Requirement: leaction.Required,
					Help: "agent requesting the slot"},
				{Keyword: kwPurpose, Kind: leaction.KindString, Value: kwPurpose, Requirement: leaction.Required,
					Help: "short description of the work"},
				{Keyword: kwBlock, Kind: leaction.KindString, Value: kwBlock, Requirement: leaction.Optional,
					Help: helpRexBlock},
				{Keyword: kwTTL, Kind: leaction.KindDuration, Value: kwTTL, Requirement: leaction.Optional,
					Help: "lease TTL (default 30m)"},
				{Keyword: kwTimeout, Kind: leaction.KindDuration, Value: kwTimeout, Requirement: leaction.Optional,
					Help: "maximum wait when wait switch is set (default 30m)"},
				{Keyword: kwWait, Kind: leaction.KindSwitch,
					Help: "block until granted instead of returning exit 2 when queued"},
				{Keyword: kwExclusive, Kind: leaction.KindSwitch,
					Help: "require exclusive access to all slots on the host"},
				{Keyword: kwPriority, Kind: leaction.KindString, Value: kwPriority, Requirement: leaction.Optional,
					Help: "queue priority: auto, normal, high, rule name, or integer"},
			},
			AnswerArgs: answerAcquire,
		},
		leaction.Action{
			Verb:    verbRelease,
			Does:    verbRun,
			Summary: "release a host slot and promote queued waiters",
			Why:     "release the slot held by an agent on a remote host and admit the highest-priority waiter(s)",
			Parameters: []leaction.Parameter{
				{Keyword: kwHost, Kind: leaction.KindLabel, Value: kwHost, Requirement: leaction.Required,
					Help: helpHostPool},
				{Keyword: kwAgent, Kind: leaction.KindLabel, Value: kwAgent, Requirement: leaction.Required,
					Help: "agent releasing its slot (or all with force)"},
				{Keyword: kwNotes, Kind: leaction.KindString, Value: kwNotes, Requirement: leaction.Optional,
					Help: "completion note recorded in lease history"},
				{Keyword: kwForce, Kind: leaction.KindSwitch,
					Help: "force release even if agent is not the recorded holder"},
			},
			AnswerArgs: answerRelease,
		},
		leaction.Action{
			Verb:    verbCancel,
			Does:    verbRun,
			Summary: "remove an agent from a remote host wait queue",
			Why:     "withdraw a queued waiter from a remote host wait queue",
			Parameters: []leaction.Parameter{
				{Keyword: kwHost, Kind: leaction.KindLabel, Value: kwHost, Requirement: leaction.Required,
					Help: helpHostPool},
				{Keyword: kwAgent, Kind: leaction.KindLabel, Value: kwAgent, Requirement: leaction.Required,
					Help: "queued agent to cancel"},
			},
			AnswerArgs: answerCancel,
		},
		leaction.Action{
			Verb:    verbGrant,
			Does:    verbRun,
			Summary: "explicitly grant a remote host slot to an agent",
			Why:     "grant a host slot directly, optionally preempting current holders with force",
			Parameters: []leaction.Parameter{
				{Keyword: kwHost, Kind: leaction.KindLabel, Value: kwHost, Requirement: leaction.Required,
					Help: helpHostPool},
				{Keyword: kwAgent, Kind: leaction.KindLabel, Value: kwAgent, Requirement: leaction.Required,
					Help: "agent granted the slot"},
				{Keyword: kwPurpose, Kind: leaction.KindString, Value: kwPurpose, Requirement: leaction.Required,
					Help: "short description of the work"},
				{Keyword: kwBlock, Kind: leaction.KindString, Value: kwBlock, Requirement: leaction.Optional,
					Help: helpRexBlock},
				{Keyword: kwTTL, Kind: leaction.KindDuration, Value: kwTTL, Requirement: leaction.Optional,
					Help: "lease TTL (default 30m)"},
				{Keyword: kwExclusive, Kind: leaction.KindSwitch,
					Help: "grant exclusive access"},
				{Keyword: kwPriority, Kind: leaction.KindString, Value: kwPriority, Requirement: leaction.Optional,
					Help: "queue priority: auto, normal, high, rule name, or integer"},
				{Keyword: kwForce, Kind: leaction.KindSwitch,
					Help: "preempt existing holder(s) if slots are full"},
			},
			AnswerArgs: answerGrant,
		},
		leaction.Action{
			Verb:    verbConfigure,
			Does:    verbRun,
			Summary: "configure concurrent slot count for a remote host",
			Why:     "set the maximum concurrent shared slots on a remote host and promote queued waiters if capacity increased",
			Parameters: []leaction.Parameter{
				{Keyword: kwHost, Kind: leaction.KindLabel, Value: kwHost, Requirement: leaction.Required,
					Help: helpHostPool},
				{Keyword: kwSlots, Kind: leaction.KindUint, Value: "count", Requirement: leaction.Required,
					Help: "maximum concurrent shared slots (>= 1)"},
			},
			AnswerArgs: answerConfigure,
		},
	)
}

// Actions answers the command table.
func Actions() leaction.List { return area().Actions() }

// Subs answers the one-line command summary.
func Subs() string { return area().Subs() }

// Answer dispatches `le coord host`.
func Answer(args []string) (any, int) { return area().Answer(args) }

// StateDirOrReport resolves the coordination state directory or reports an
// operator error.
func StateDirOrReport() (string, bool) {
	dir, err := coord.DefaultStateDir(os.Environ())
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"coord host: cannot resolve coordination state directory",
			"host slot leases require a writable coordination state directory",
			"set ZE_COORD_STATE_DIR or HOME and retry"))
		return "", false
	}
	return dir, true
}

func answerReport(args leaction.Arguments) (any, int) {
	dir, ok := StateDirOrReport()
	if !ok {
		return nil, 2
	}
	filterHost := args.One(kwHost)
	var report HostStatusReport
	err := coord.WithState(dir, func(st *coord.State) (bool, error) {
		now := nowSec()
		changed := false
		if filterHost != "" {
			hs := coord.EnsureHost(st, filterHost)
			if ExpireStaleLeases(hs, now) {
				changed = true
			}
			report.Hosts = []HostDetail{buildHostDetail(filterHost, hs)}
			return changed, nil
		}
		names := make([]string, 0, len(st.Hosts))
		for name := range st.Hosts {
			names = append(names, name)
		}
		slices.Sort(names)
		report.Hosts = make([]HostDetail, 0, len(names))
		for _, name := range names {
			hs := st.Hosts[name]
			if ExpireStaleLeases(hs, now) {
				changed = true
			}
			report.Hosts = append(report.Hosts, buildHostDetail(name, hs))
		}
		return changed, nil
	})
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"coord host report: cannot read host state",
			"coordination state could not be locked or parsed",
			"check "+dir+" permissions and retry"))
		return nil, 1
	}
	return report, 0
}

func buildHostDetail(name string, hs *coord.HostState) HostDetail {
	mode := modeShared
	if hasExclusiveHolder(hs) {
		mode = kwExclusive
	}
	return HostDetail{
		Host:          name,
		MaxSlots:      hs.MaxSlots,
		Mode:          mode,
		Holders:       slices.Clone(hs.Holders),
		Queue:         slices.Clone(hs.Queue),
		PriorityRules: slices.Clone(hs.PriorityRules),
		History:       slices.Clone(hs.History),
	}
}

func parseAcquireRequest(args leaction.Arguments, defaultTTL time.Duration) (acquireRequest, error) {
	if !args.Has(kwHost) {
		return acquireRequest{}, opererr.New("missing host <name>", "a host lease targets a named host pool", "./le coord host report")
	}
	if !args.Has(kwAgent) {
		return acquireRequest{}, opererr.New("missing agent <name>", "each lease belongs to a named agent", "./le coord host report")
	}
	if !args.Has(kwPurpose) {
		return acquireRequest{}, opererr.New("missing purpose <text>", "other agents need to see why the host is held", "./le coord host report")
	}
	ttl := defaultTTL
	if args.Has(kwTTL) {
		parsed, err := time.ParseDuration(args.One(kwTTL))
		if err != nil {
			return acquireRequest{}, err
		}
		ttl = parsed
	}
	timeout := DefaultWaitTimeout
	if args.Has(kwTimeout) {
		parsed, err := time.ParseDuration(args.One(kwTimeout))
		if err != nil {
			return acquireRequest{}, err
		}
		timeout = parsed
	}
	prio := prioAuto
	if args.Has(kwPriority) {
		prio = args.One(kwPriority)
	}
	return acquireRequest{
		Host:      args.One(kwHost),
		Agent:     args.One(kwAgent),
		Purpose:   strings.TrimSpace(args.One(kwPurpose)),
		Block:     args.One(kwBlock),
		TTL:       ttl,
		Exclusive: args.Has(kwExclusive),
		Priority:  prio,
		Wait:      args.Has(kwWait),
		Timeout:   timeout,
		Poll:      defaultPoll,
	}, nil
}

func answerRun(args leaction.Arguments) (any, int) {
	req, err := parseAcquireRequest(args, DefaultRunTTL)
	if err != nil {
		return nil, area().Refuse(verbRun, err)
	}
	if !args.Has(kwCommand) || len(args.Values(kwCommand)) == 0 {
		return nil, area().Refuse(verbRun, opererr.New(
			"coord host run needs command <argv...>",
			"the command runs while holding the host lease",
			"./le coord host run host claude agent a1 purpose \"test\" command echo ok"))
	}
	dir, ok := StateDirOrReport()
	if !ok {
		return nil, 2
	}
	req.Wait = true
	return nil, runUnderLease(context.Background(), dir, req, args.Values(kwCommand), os.Stdout, os.Stderr)
}

func answerAcquire(args leaction.Arguments) (any, int) {
	req, err := parseAcquireRequest(args, DefaultTTL)
	if err != nil {
		return nil, area().Refuse(verbAcquire, err)
	}
	dir, ok := StateDirOrReport()
	if !ok {
		return nil, 2
	}
	var out acquireOutcome
	if req.Wait {
		out, err = waitForAcquire(context.Background(), dir, req)
	} else {
		out, err = tryAcquireOnce(dir, req)
	}
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"coord host acquire failed",
			"could not obtain a lease on host "+req.Host,
			"./le coord host report host "+req.Host))
		return nil, 2
	}
	res := AcquireResult{
		Host:     req.Host,
		Granted:  out.Granted,
		Lease:    out.Lease,
		QueuePos: out.QueuePos,
		Active:   len(out.Holders),
		MaxSlots: out.MaxSlots,
	}
	if !out.Granted {
		res.Lease.Priority = out.Waiter.Priority
		res.Lease.PriorityRule = out.Waiter.PriorityRule
		return res, 2
	}
	return res, 0
}

func answerRelease(args leaction.Arguments) (any, int) {
	if !args.Has(kwHost) || !args.Has(kwAgent) {
		return nil, area().Refuse(verbRelease, opererr.New(
			"coord host release needs host <host> and agent <agent>",
			"release identifies both the host pool and the agent releasing its lease",
			"./le coord host release host claude agent <name>"))
	}
	dir, ok := StateDirOrReport()
	if !ok {
		return nil, 2
	}
	hostName := args.One(kwHost)
	agent := args.One(kwAgent)
	released, promoted, maxSlots, err := releaseLease(dir, hostName, agent, args.One(kwNotes), args.Has(kwForce), nil)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"coord host release refused",
			"the requested agent does not currently hold a lease on "+hostName,
			"./le coord host report host "+hostName))
		return nil, 2
	}
	return ReleaseResult{
		Host:     hostName,
		Released: released,
		Promoted: promoted,
		MaxSlots: maxSlots,
	}, 0
}

func answerCancel(args leaction.Arguments) (any, int) {
	if !args.Has(kwHost) || !args.Has(kwAgent) {
		return nil, area().Refuse(verbCancel, opererr.New(
			"coord host cancel needs host <host> and agent <agent>",
			"cancel removes a queued waiter from the named host",
			"./le coord host cancel host claude agent <name>"))
	}
	dir, ok := StateDirOrReport()
	if !ok {
		return nil, 2
	}
	hostName := args.One(kwHost)
	agent := args.One(kwAgent)
	removed := 0
	err := coord.WithState(dir, func(st *coord.State) (bool, error) {
		hs := coord.EnsureHost(st, hostName)
		before := len(hs.Queue)
		hs.Queue = removeWaiter(hs.Queue, agent)
		removed = before - len(hs.Queue)
		return removed > 0, nil
	})
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"coord host cancel failed",
			"could not update host wait queue",
			"check "+dir+" permissions and retry"))
		return nil, 1
	}
	return ReleaseResult{Host: hostName, Removed: removed}, 0
}

func answerGrant(args leaction.Arguments) (any, int) {
	req, err := parseAcquireRequest(args, DefaultTTL)
	if err != nil {
		return nil, area().Refuse(verbGrant, err)
	}
	dir, ok := StateDirOrReport()
	if !ok {
		return nil, 2
	}
	force := args.Has(kwForce)
	ttl := max(req.TTL, MinTTL)
	ttlSec := int64(ttl / time.Second)

	var res AcquireResult
	err = coord.WithState(dir, func(st *coord.State) (bool, error) {
		now := nowSec()
		hs := coord.EnsureHost(st, req.Host)
		ExpireStaleLeases(hs, now)
		pm, err := ResolvePriority(st, hs, req.Agent, req.Purpose, req.Priority)
		if err != nil {
			return false, err
		}
		block := resolveBlock(st, req.Agent, req.Block)

		existingIdx := -1
		for i := range hs.Holders {
			if hs.Holders[i].Agent == req.Agent {
				existingIdx = i
				break
			}
		}
		if existingIdx >= 0 {
			if req.Exclusive && len(hs.Holders) > 1 {
				if !force {
					return false, fmt.Errorf("other holders active on %s (use force to preempt)", req.Host)
				}
				kept := hs.Holders[existingIdx]
				for i, h := range hs.Holders {
					if i != existingIdx {
						recordHistory(hs, h, now, nil, "preempted by exclusive grant", false)
					}
				}
				hs.Holders = []coord.Lease{kept}
				existingIdx = 0
			}
			hs.Holders[existingIdx].Block = block
			hs.Holders[existingIdx].Purpose = req.Purpose
			hs.Holders[existingIdx].GrantedAt = round3(now)
			hs.Holders[existingIdx].ExpiresAt = round3(now + float64(ttlSec))
			hs.Holders[existingIdx].TTLSeconds = ttlSec
			hs.Holders[existingIdx].Exclusive = req.Exclusive
			hs.Holders[existingIdx].Priority = pm.Priority
			hs.Holders[existingIdx].PriorityRule = pm.Rule
			hs.Holders[existingIdx].PriorityMode = pm.Mode
			hs.Queue = removeWaiter(hs.Queue, req.Agent)
			res = AcquireResult{
				Host: req.Host, Granted: true, Lease: hs.Holders[existingIdx],
				Active: len(hs.Holders), MaxSlots: hs.MaxSlots,
			}
			return true, nil
		}

		if !canAdmit(hs, req.Exclusive) {
			if !force {
				var names []string
				for _, h := range hs.Holders {
					names = append(names, h.Agent)
				}
				return false, fmt.Errorf("held on %s by %s (use force to preempt)", req.Host, strings.Join(names, ", "))
			}
			var preempted []coord.Lease
			if req.Exclusive || hasExclusiveHolder(hs) {
				preempted = slices.Clone(hs.Holders)
				hs.Holders = nil
			} else if len(hs.Holders) > 0 {
				preempted = []coord.Lease{hs.Holders[0]}
				hs.Holders = slices.Clone(hs.Holders[1:])
			}
			for _, h := range preempted {
				recordHistory(hs, h, now, nil, "preempted by grant", false)
			}
		}

		hs.Queue = removeWaiter(hs.Queue, req.Agent)
		lease := coord.Lease{
			Agent:        req.Agent,
			Block:        block,
			Purpose:      req.Purpose,
			GrantedAt:    round3(now),
			ExpiresAt:    round3(now + float64(ttlSec)),
			TTLSeconds:   ttlSec,
			Exclusive:    req.Exclusive,
			Priority:     pm.Priority,
			PriorityRule: pm.Rule,
			PriorityMode: pm.Mode,
		}
		hs.Holders = append(hs.Holders, lease)
		res = AcquireResult{
			Host: req.Host, Granted: true, Lease: lease,
			Active: len(hs.Holders), MaxSlots: hs.MaxSlots,
		}
		return true, nil
	})
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"coord host grant refused",
			"could not grant lease on host "+req.Host,
			"./le coord host report host "+req.Host))
		return nil, 2
	}
	return res, 0
}

func answerConfigure(args leaction.Arguments) (any, int) {
	if !args.Has(kwHost) || !args.Has(kwSlots) {
		return nil, area().Refuse(verbConfigure, opererr.New(
			"coord host configure needs host <host> and slots <count>",
			"configure sets the maximum concurrent shared slots on a remote host",
			"./le coord host configure host claude slots 4"))
	}
	slots, err := strconv.Atoi(args.One(kwSlots))
	if err != nil || slots < 1 {
		return nil, area().Refuse(verbConfigure, opererr.New(
			"slots must be at least 1",
			"zero slots would block every request on the host",
			"./le coord host configure host claude slots 4"))
	}
	dir, ok := StateDirOrReport()
	if !ok {
		return nil, 2
	}
	hostName := args.One(kwHost)
	var res ConfigureResult
	err = coord.WithState(dir, func(st *coord.State) (bool, error) {
		now := nowSec()
		hs := coord.EnsureHost(st, hostName)
		ExpireStaleLeases(hs, now)
		hs.MaxSlots = slots
		promoted := PromoteQueue(hs, now)
		res = ConfigureResult{Host: hostName, MaxSlots: slots, Promoted: promoted}
		return true, nil
	})
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"coord host configure failed",
			"could not update host slot configuration",
			"check "+dir+" permissions and retry"))
		return nil, 1
	}
	return res, 0
}

func prioTag(prio int, rule string) string {
	if prio <= 0 {
		return ""
	}
	if rule == "" {
		rule = prioHigh
	}
	return fmt.Sprintf(" [prio=%s:%d]", rule, prio)
}

func dashIfEmpty(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
