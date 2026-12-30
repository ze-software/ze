// Design: docs/architecture/core-design.md -- generalized remote build host slot queue

// Package host implements `le coord host`: shared and exclusive slot leasing
// with priority rules, anti-starvation aging, and lease-scoped command execution
// across named remote build hosts.
package host

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/le/coord"
)

const (
	// DefaultTTL is the lease TTL for explicit acquire/grant requests.
	DefaultTTL = 30 * time.Minute
	// DefaultRunTTL is the short lease TTL renewed by `run` heartbeats.
	DefaultRunTTL = 120 * time.Second
	// DefaultWaitTimeout bounds how long `acquire wait` or `run` waits for a slot.
	DefaultWaitTimeout = 30 * time.Minute
	// MinTTL prevents sub-minute leases from expiring before heartbeats run.
	MinTTL = 15 * time.Second
	// PriorityAgingInterval adds +1 effective priority per interval waited
	// to prevent continuous high-priority requests from starving normal work.
	PriorityAgingInterval = 5 * time.Minute

	maxHistoryEntries = 50
	defaultPoll       = 250 * time.Millisecond

	modeShared   = "shared"
	prioAuto     = "auto"
	prioHigh     = "high"
	prioExplicit = "explicit"
)

// PriorityMatch describes how a request's priority was resolved.
type PriorityMatch struct {
	Priority int
	Rule     string
	Mode     string
}

// EffectivePriority computes a waiter's current priority including aging.
func EffectivePriority(base int, requestedAt, now float64) int {
	waited := max(0.0, now-requestedAt)
	return base + int(waited/PriorityAgingInterval.Seconds())
}

// NormalizePriorityRules deduplicates, normalizes, and sorts priority rules.
func NormalizePriorityRules(rules []coord.PriorityRule) []coord.PriorityRule {
	byName := make(map[string]coord.PriorityRule, len(rules))
	for _, r := range rules {
		name := strings.ToLower(strings.TrimSpace(r.Name))
		if name == "" {
			continue
		}
		var kws []string
		for _, k := range r.Keywords {
			kw := strings.ToLower(strings.TrimSpace(k))
			if kw != "" && !slices.Contains(kws, kw) {
				kws = append(kws, kw)
			}
		}
		var agents []string
		for _, a := range r.Agents {
			ag := strings.TrimSpace(a)
			if ag != "" && !slices.Contains(agents, ag) {
				agents = append(agents, ag)
			}
		}
		byName[name] = coord.PriorityRule{
			Name:     name,
			Keywords: kws,
			Agents:   agents,
			Priority: r.Priority,
		}
	}
	out := make([]coord.PriorityRule, 0, len(byName))
	for _, r := range byName {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b coord.PriorityRule) int {
		if a.Priority != b.Priority {
			return b.Priority - a.Priority
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// MatchPriorityRules finds the highest matching priority rule for agent and purpose.
func MatchPriorityRules(st *coord.State, rules []coord.PriorityRule, agent, purpose string) (int, string) {
	var parts []string
	parts = append(parts, strings.ToLower(purpose))
	if st != nil && st.Agents[agent] != nil {
		claim := st.Agents[agent]
		parts = append(parts, strings.ToLower(claim.Spec))
		for _, p := range claim.Paths {
			parts = append(parts, strings.ToLower(p))
		}
	}
	haystack := strings.Join(parts, "\n")

	bestPrio := 0
	bestName := ""
	for _, r := range rules {
		matched := slices.Contains(r.Agents, agent)
		if !matched {
			for _, kw := range r.Keywords {
				if kw != "" && strings.Contains(haystack, kw) {
					matched = true
					break
				}
			}
		}
		if matched && (r.Priority > bestPrio || (r.Priority == bestPrio && bestPrio > 0 && (bestName == "" || r.Name < bestName))) {
			bestPrio = r.Priority
			bestName = r.Name
		}
	}
	return bestPrio, bestName
}

// ResolvePriority parses an explicit priority specifier (auto, normal, high,
// rule name, or integer) or matches active rules when empty/auto.
func ResolvePriority(st *coord.State, hs *coord.HostState, agent, purpose, explicit string) (PriorityMatch, error) {
	val := strings.TrimSpace(explicit)
	low := strings.ToLower(val)
	if val == "" || low == prioAuto {
		prio, rule := MatchPriorityRules(st, hs.PriorityRules, agent, purpose)
		return PriorityMatch{Priority: prio, Rule: rule, Mode: prioAuto}, nil
	}
	if low == "normal" {
		return PriorityMatch{Priority: 0, Rule: "", Mode: prioExplicit}, nil
	}
	if low == prioHigh {
		return PriorityMatch{Priority: coord.DefaultHighPriority, Rule: prioHigh, Mode: prioExplicit}, nil
	}
	for _, r := range hs.PriorityRules {
		if strings.EqualFold(r.Name, low) {
			return PriorityMatch{Priority: r.Priority, Rule: r.Name, Mode: prioExplicit}, nil
		}
	}
	num, err := strconv.Atoi(val)
	if err != nil {
		var known []string
		for _, r := range hs.PriorityRules {
			known = append(known, r.Name)
		}
		return PriorityMatch{}, fmt.Errorf("unknown priority %q (expected auto, normal, high, integer, or rule: %s)",
			explicit, strings.Join(known, ", "))
	}
	rule := ""
	if num > 0 {
		rule = "p" + strconv.Itoa(num)
	}
	return PriorityMatch{Priority: num, Rule: rule, Mode: prioExplicit}, nil
}

// SortQueue orders queued waiters by descending effective priority (including
// anti-starvation aging) and ascending request timestamp.
func SortQueue(queue []coord.Waiter, now float64) {
	slices.SortStableFunc(queue, func(a, b coord.Waiter) int {
		effA := EffectivePriority(a.Priority, a.RequestedAt, now)
		effB := EffectivePriority(b.Priority, b.RequestedAt, now)
		if effA != effB {
			return effB - effA
		}
		if a.RequestedAt < b.RequestedAt {
			return -1
		}
		if a.RequestedAt > b.RequestedAt {
			return 1
		}
		return strings.Compare(a.Agent, b.Agent)
	})
}

// RecomputeQueuePriorities re-evaluates auto-mode waiters against current rules.
func RecomputeQueuePriorities(st *coord.State, hs *coord.HostState, now float64) bool {
	before := slices.Clone(hs.Queue)
	for i := range hs.Queue {
		if hs.Queue[i].PriorityMode == prioExplicit {
			continue
		}
		prio, rule := MatchPriorityRules(st, hs.PriorityRules, hs.Queue[i].Agent, hs.Queue[i].Purpose)
		hs.Queue[i].Priority = prio
		hs.Queue[i].PriorityRule = rule
		hs.Queue[i].PriorityMode = prioAuto
	}
	SortQueue(hs.Queue, now)
	return !slices.Equal(before, hs.Queue)
}

func hasExclusiveHolder(hs *coord.HostState) bool {
	for _, h := range hs.Holders {
		if h.Exclusive {
			return true
		}
	}
	return false
}

func canAdmit(hs *coord.HostState, exclusive bool) bool {
	if hasExclusiveHolder(hs) {
		return false
	}
	if exclusive {
		return len(hs.Holders) == 0
	}
	return len(hs.Holders) < hs.MaxSlots
}

func recordHistory(hs *coord.HostState, holder coord.Lease, now float64, exitCode *int, notes string, expired bool) {
	dur := max(0.0, now-holder.GrantedAt)
	hs.History = append(hs.History, coord.LeaseHistory{
		Agent:        holder.Agent,
		Block:        holder.Block,
		Purpose:      holder.Purpose,
		GrantedAt:    holder.GrantedAt,
		ReleasedAt:   round3(now),
		DurationS:    float64(int64(dur*10)) / 10.0,
		Exclusive:    holder.Exclusive,
		Expired:      expired,
		ExitCode:     exitCode,
		Notes:        notes,
		Priority:     holder.Priority,
		PriorityRule: holder.PriorityRule,
	})
	if len(hs.History) > maxHistoryEntries {
		hs.History = hs.History[len(hs.History)-maxHistoryEntries:]
	}
}

// PromoteQueue admits queued waiters in priority-then-FIFO order while slots allow.
func PromoteQueue(hs *coord.HostState, now float64) []coord.Lease {
	SortQueue(hs.Queue, now)
	var promoted []coord.Lease
	for len(hs.Queue) > 0 {
		nxt := hs.Queue[0]
		if !canAdmit(hs, nxt.Exclusive) {
			break
		}
		hs.Queue = hs.Queue[1:]
		ttl := nxt.TTLSeconds
		if ttl < int64(MinTTL/time.Second) {
			ttl = int64(DefaultTTL / time.Second)
		}
		lease := coord.Lease{
			Agent:        nxt.Agent,
			Block:        nxt.Block,
			Purpose:      nxt.Purpose,
			GrantedAt:    round3(now),
			ExpiresAt:    round3(now + float64(ttl)),
			TTLSeconds:   ttl,
			Exclusive:    nxt.Exclusive,
			Priority:     nxt.Priority,
			PriorityRule: nxt.PriorityRule,
			PriorityMode: nxt.PriorityMode,
		}
		hs.Holders = append(hs.Holders, lease)
		promoted = append(promoted, lease)
	}
	return promoted
}

// ExpireStaleLeases drops any leases past ExpiresAt and promotes queued waiters.
func ExpireStaleLeases(hs *coord.HostState, now float64) bool {
	changed := false
	remaining := hs.Holders[:0]
	for _, h := range hs.Holders {
		if now > h.ExpiresAt {
			recordHistory(hs, h, now, nil, "lease expired", true)
			changed = true
			continue
		}
		remaining = append(remaining, h)
	}
	hs.Holders = remaining
	if len(PromoteQueue(hs, now)) > 0 {
		changed = true
	}
	return changed
}

func resolveBlock(st *coord.State, agent, explicit string) string {
	if explicit != "" {
		return explicit
	}
	if st != nil && st.Agents[agent] != nil {
		return st.Agents[agent].Block
	}
	return ""
}

func nowSec() float64 {
	return float64(time.Now().UnixNano()) / float64(time.Second)
}

func round3(v float64) float64 {
	return float64(int64(v*1000)) / 1000.0
}

type acquireRequest struct {
	Host      string
	Agent     string
	Purpose   string
	Block     string
	TTL       time.Duration
	Exclusive bool
	Priority  string
	Wait      bool
	Timeout   time.Duration
	Poll      time.Duration
}

type acquireOutcome struct {
	Granted  bool
	Lease    coord.Lease
	QueuePos int
	Waiter   coord.Waiter
	Holders  []coord.Lease
	MaxSlots int
}

func tryAcquireOnce(dir string, req acquireRequest) (acquireOutcome, error) {
	var out acquireOutcome
	ttl := max(req.TTL, MinTTL)
	ttlSec := int64(ttl / time.Second)
	err := coord.WithState(dir, func(st *coord.State) (bool, error) {
		now := nowSec()
		hs := coord.EnsureHost(st, req.Host)
		dirty := ExpireStaleLeases(hs, now)
		pm, err := ResolvePriority(st, hs, req.Agent, req.Purpose, req.Priority)
		if err != nil {
			if dirty {
				return true, err
			}
			return false, err
		}
		block := resolveBlock(st, req.Agent, req.Block)
		out.MaxSlots = hs.MaxSlots

		for i := range hs.Holders {
			if hs.Holders[i].Agent != req.Agent {
				continue
			}
			if req.Exclusive && len(hs.Holders) > 1 {
				if dirty {
					return true, fmt.Errorf("cannot upgrade %s to exclusive while %d holders are active", req.Agent, len(hs.Holders))
				}
				return false, fmt.Errorf("cannot upgrade %s to exclusive while %d holders are active", req.Agent, len(hs.Holders))
			}
			hs.Holders[i].ExpiresAt = round3(now + float64(ttlSec))
			hs.Holders[i].TTLSeconds = ttlSec
			hs.Holders[i].Exclusive = req.Exclusive
			hs.Holders[i].Priority = pm.Priority
			hs.Holders[i].PriorityRule = pm.Rule
			hs.Holders[i].PriorityMode = pm.Mode
			if req.Purpose != "" {
				hs.Holders[i].Purpose = req.Purpose
			}
			if block != "" {
				hs.Holders[i].Block = block
			}
			hs.Queue = removeWaiter(hs.Queue, req.Agent)
			out.Granted = true
			out.Lease = hs.Holders[i]
			out.Holders = slices.Clone(hs.Holders)
			return true, nil
		}

		SortQueue(hs.Queue, now)
		headOK := len(hs.Queue) == 0 ||
			hs.Queue[0].Agent == req.Agent ||
			pm.Priority > EffectivePriority(hs.Queue[0].Priority, hs.Queue[0].RequestedAt, now)
		if headOK && canAdmit(hs, req.Exclusive) {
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
			out.Granted = true
			out.Lease = lease
			out.Holders = slices.Clone(hs.Holders)
			return true, nil
		}

		found := false
		for i := range hs.Queue {
			if hs.Queue[i].Agent != req.Agent {
				continue
			}
			found = true
			if req.Purpose != "" && hs.Queue[i].Purpose != req.Purpose {
				hs.Queue[i].Purpose = req.Purpose
				dirty = true
			}
			if block != "" && hs.Queue[i].Block != block {
				hs.Queue[i].Block = block
				dirty = true
			}
			if hs.Queue[i].TTLSeconds != ttlSec {
				hs.Queue[i].TTLSeconds = ttlSec
				dirty = true
			}
			if hs.Queue[i].Exclusive != req.Exclusive {
				hs.Queue[i].Exclusive = req.Exclusive
				dirty = true
			}
			if hs.Queue[i].Priority != pm.Priority || hs.Queue[i].PriorityRule != pm.Rule || hs.Queue[i].PriorityMode != pm.Mode {
				hs.Queue[i].Priority = pm.Priority
				hs.Queue[i].PriorityRule = pm.Rule
				hs.Queue[i].PriorityMode = pm.Mode
				dirty = true
			}
			break
		}
		if !found {
			hs.Queue = append(hs.Queue, coord.Waiter{
				Agent:        req.Agent,
				Block:        block,
				Purpose:      req.Purpose,
				RequestedAt:  round3(now),
				TTLSeconds:   ttlSec,
				Exclusive:    req.Exclusive,
				Priority:     pm.Priority,
				PriorityRule: pm.Rule,
				PriorityMode: pm.Mode,
			})
			dirty = true
		}
		SortQueue(hs.Queue, now)
		for i, w := range hs.Queue {
			if w.Agent == req.Agent {
				out.QueuePos = i + 1
				out.Waiter = w
				break
			}
		}
		out.Holders = slices.Clone(hs.Holders)
		return dirty, nil
	})
	return out, err
}

func waitForAcquire(ctx context.Context, dir string, req acquireRequest) (acquireOutcome, error) {
	poll := req.Poll
	if poll <= 0 {
		poll = defaultPoll
	}
	deadline := time.Now().Add(req.Timeout)
	for {
		out, err := tryAcquireOnce(dir, req)
		if err != nil {
			return out, err
		}
		if out.Granted {
			return out, nil
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			_ = cancelWaiter(dir, req.Host, req.Agent)
			return out, fmt.Errorf("timeout waiting for slot on host %q (agent=%s)", req.Host, req.Agent)
		}
		timer := time.NewTimer(min(poll, rem))
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = cancelWaiter(dir, req.Host, req.Agent)
			return out, ctx.Err()
		case <-timer.C:
		}
	}
}

func renewLease(dir, host, agent string, ttl time.Duration) error {
	ttl = max(ttl, MinTTL)
	ttlSec := int64(ttl / time.Second)
	return coord.WithState(dir, func(st *coord.State) (bool, error) {
		now := nowSec()
		hs := coord.EnsureHost(st, host)
		changed := ExpireStaleLeases(hs, now)
		for i := range hs.Holders {
			if hs.Holders[i].Agent == agent {
				hs.Holders[i].ExpiresAt = round3(now + float64(ttlSec))
				hs.Holders[i].TTLSeconds = ttlSec
				return true, nil
			}
		}
		return changed, nil
	})
}

func releaseLease(dir, host, agent, notes string, force bool, exitCode *int) ([]coord.Lease, []coord.Lease, int, error) {
	var released []coord.Lease
	var promoted []coord.Lease
	var remainingSlots int
	err := coord.WithState(dir, func(st *coord.State) (bool, error) {
		now := nowSec()
		hs := coord.EnsureHost(st, host)
		dirty := ExpireStaleLeases(hs, now)
		remainingSlots = hs.MaxSlots

		if len(hs.Holders) == 0 {
			return dirty, nil
		}

		var keep []coord.Lease
		for _, h := range hs.Holders {
			if h.Agent == agent {
				released = append(released, h)
			} else {
				keep = append(keep, h)
			}
		}
		if len(released) == 0 {
			if !force {
				var names []string
				for _, h := range hs.Holders {
					names = append(names, h.Agent)
				}
				return dirty, fmt.Errorf("%s does not hold a slot on %s (holders: %s)", agent, host, strings.Join(names, ", "))
			}
			if agent == "all" {
				released = slices.Clone(hs.Holders)
				keep = nil
			} else {
				released = []coord.Lease{hs.Holders[0]}
				keep = slices.Clone(hs.Holders[1:])
			}
		}
		hs.Holders = keep
		for _, h := range released {
			recordHistory(hs, h, now, exitCode, notes, false)
		}
		promoted = PromoteQueue(hs, now)
		return true, nil
	})
	return released, promoted, remainingSlots, err
}

func cancelWaiter(dir, host, agent string) error {
	return coord.WithState(dir, func(st *coord.State) (bool, error) {
		hs := coord.EnsureHost(st, host)
		before := len(hs.Queue)
		hs.Queue = removeWaiter(hs.Queue, agent)
		return len(hs.Queue) != before, nil
	})
}

func removeWaiter(queue []coord.Waiter, agent string) []coord.Waiter {
	if len(queue) == 0 {
		return queue
	}
	out := queue[:0]
	for _, w := range queue {
		if w.Agent != agent {
			out = append(out, w)
		}
	}
	return out
}

// runUnderLease acquires a slot on req.Host, keeps it alive with a short-TTL
// heartbeat goroutine while argv runs, forwards SIGINT/SIGTERM to the child
// process group, and releases the slot unconditionally when the child exits.
func runUnderLease(ctx context.Context, dir string, req acquireRequest, argv []string, stdout, stderr io.Writer) int {
	if len(argv) == 0 {
		return 2
	}
	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	out, err := waitForAcquire(sigCtx, dir, req)
	if err != nil {
		if sigCtx.Err() != nil && ctx.Err() == nil {
			fmt.Fprintf(stderr, "[coord-host] interrupted while waiting for %s slot\n", req.Host) //nolint:errcheck // CLI notice
			return 130
		}
		fmt.Fprintf(stderr, "error: %v\n", err) //nolint:errcheck // CLI error
		return 2
	}

	mode := modeShared
	if out.Lease.Exclusive {
		mode = kwExclusive
	}
	_, _ = fmt.Fprintf(stderr, "[coord-host] acquired %s slot (%d/%d, %s) on %s for %s\n",
		mode, len(out.Holders), out.MaxSlots, req.Agent, req.Host, req.Purpose) //nolint:errcheck // CLI status

	var exitCode int
	released := false
	releaseOnce := func(notes string) {
		if released {
			return
		}
		released = true
		code := exitCode
		_, _, _, _ = releaseLease(dir, req.Host, req.Agent, notes, false, &code)
	}
	defer releaseOnce("")

	ttl := max(req.TTL, MinTTL)
	hbInterval := max(ttl/3, 5*time.Second)
	hbDone := make(chan struct{})
	hbEnded := make(chan struct{})
	go func() {
		defer close(hbEnded)
		ticker := time.NewTicker(hbInterval)
		defer ticker.Stop()
		for {
			select {
			case <-hbDone:
				return
			case <-ticker.C:
				_ = renewLease(dir, req.Host, req.Agent, ttl)
			}
		}
	}()

	//nolint:gosec // le coord host run executes the operator's explicit command
	cmd := exec.CommandContext(context.WithoutCancel(sigCtx), argv[0], argv[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := cmd.Start(); err != nil {
		close(hbDone)
		<-hbEnded
		exitCode = 127
		releaseOnce("start failed: " + err.Error())
		fmt.Fprintf(stderr, "error: start %s: %v\n", argv[0], err) //nolint:errcheck // CLI error
		return exitCode
	}

	fwdDone := make(chan struct{})
	go func() {
		select {
		case <-sigCtx.Done():
			if cmd.Process != nil {
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			}
		case <-fwdDone:
		}
	}()

	waitErr := cmd.Wait()
	close(fwdDone)
	close(hbDone)
	<-hbEnded

	if waitErr != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](waitErr); ok {
			if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
				exitCode = 128 + int(status.Signal())
			} else {
				exitCode = exitErr.ExitCode()
			}
		} else {
			exitCode = 1
		}
	}
	releaseOnce("")
	return exitCode
}
