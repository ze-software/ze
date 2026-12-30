// Design: docs/architecture/core-design.md -- lock-free agent activity pulses and stall detection

package coord

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/le/job"
)

const (
	// QuietAfterKey configures how long an agent may have no observed hook,
	// heartbeat, slot, or transcript activity before reporting QUIET.
	QuietAfterKey = "ze.coord.quiet.after"
	// StallAfterKey configures how long an agent may have no observed activity
	// before reporting STALLED.
	StallAfterKey = "ze.coord.stall.after"

	// DefaultQuietAfter is the default quiet threshold.
	DefaultQuietAfter = 10 * time.Minute
	// DefaultStallAfter is the default stall threshold.
	DefaultStallAfter = 30 * time.Minute

	activityDirName = "activity"
	activityMaxAge  = 48 * time.Hour
)

// Health classification strings reported by `le coord report` and `le coord check`.
const (
	HealthWorking = "WORKING"
	HealthQueued  = "QUEUED"
	HealthQuiet   = "QUIET"
	HealthStopped = "STOPPED"
	HealthStalled = "STALLED"
	HealthDead    = "DEAD"
	HealthIdle    = "IDLE"
	HealthDone    = "DONE"
)

var (
	quietAfterEntry = env.MustRegister(env.EnvEntry{
		Key:         QuietAfterKey,
		Type:        typeString,
		Default:     "10m",
		Description: "inactivity window before a claimed agent is marked QUIET",
		Private:     true,
	})
	stallAfterEntry = env.MustRegister(env.EnvEntry{
		Key:         StallAfterKey,
		Type:        typeString,
		Default:     "30m",
		Description: "inactivity window before a claimed agent is marked STALLED",
		Private:     true,
	})
)

// QuietAfter returns the configured quiet threshold (default 10m).
func QuietAfter() time.Duration {
	if raw := env.Get(quietAfterEntry.Key); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			return d
		}
	}
	return DefaultQuietAfter
}

// StallAfter returns the configured stall threshold (default 30m).
func StallAfter() time.Duration {
	if raw := env.Get(stallAfterEntry.Key); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			return d
		}
	}
	return DefaultStallAfter
}

// ActivityPulse is a lightweight, lock-free heartbeat written by agent hooks
// or `le coord heartbeat` so `le coord report` knows whether an agent is active.
type ActivityPulse struct {
	Key            string  `json:"key"`
	SessionID      string  `json:"session-id,omitempty"`
	Block          string  `json:"block,omitempty"`
	Agent          string  `json:"agent,omitempty"`
	Harness        string  `json:"harness,omitempty"`
	Event          string  `json:"event"`
	Tool           string  `json:"tool,omitempty"`
	TranscriptPath string  `json:"transcript-path,omitempty"`
	Cwd            string  `json:"cwd,omitempty"`
	PID            int     `json:"pid,omitempty"`
	At             float64 `json:"at"`
}

// HealthStatus describes one agent's live operational state.
type HealthStatus struct {
	Health         string  `json:"health"`
	LastActivityAt float64 `json:"last-activity-at"`
	IdleSeconds    int64   `json:"idle-seconds"`
	Signal         string  `json:"signal"`
	HostSlot       string  `json:"host-slot,omitempty"`
	LocalSlot      string  `json:"local-slot,omitempty"`
	NeedsAttention bool    `json:"needs-attention,omitempty"`
}

// SpecRollup summarizes agent health across one spec stem.
type SpecRollup struct {
	Spec           string   `json:"spec"`
	Agents         []string `json:"agents"`
	Working        int      `json:"working"`
	Queued         int      `json:"queued"`
	Quiet          int      `json:"quiet"`
	Stalled        int      `json:"stalled"`
	NoActiveWorker bool     `json:"no-active-worker,omitempty"`
}

// TouchActivity atomically writes pulse into <dir>/activity/ under every
// populated identifier key (agent, session, block) without locking state.json.
func TouchActivity(dir string, pulse ActivityPulse) error {
	if dir == "" {
		return nil
	}
	actDir := filepath.Join(dir, activityDirName)
	if err := os.MkdirAll(actDir, 0o700); err != nil {
		return fmt.Errorf("create activity dir: %w", err)
	}
	if pulse.At <= 0 {
		pulse.At = roundSeconds(float64(time.Now().UnixNano()) / float64(time.Second))
	}

	keys := make([]string, 0, 3)
	if pulse.Agent != "" {
		keys = append(keys, "agent-"+sanitizePulseKey(pulse.Agent))
	}
	if pulse.SessionID != "" {
		keys = append(keys, "session-"+sanitizePulseKey(pulse.SessionID))
	}
	if pulse.Block != "" {
		keys = append(keys, "block-"+sanitizePulseKey(pulse.Block))
	}
	if len(keys) == 0 && pulse.Key != "" {
		keys = append(keys, "key-"+sanitizePulseKey(pulse.Key))
	}
	if len(keys) == 0 {
		return nil
	}

	for _, k := range keys {
		copyPulse := pulse
		copyPulse.Key = k
		data, err := json.Marshal(copyPulse)
		if err != nil {
			return fmt.Errorf("encode activity pulse: %w", err)
		}
		data = append(data, '\n')
		target := filepath.Join(actDir, k+".json")
		tmp := filepath.Join(actDir, ".tmp-"+k+"-"+strconv.Itoa(os.Getpid()))
		if err := os.WriteFile(tmp, data, 0o600); err != nil {
			return fmt.Errorf("write activity temp: %w", err)
		}
		if err := os.Rename(tmp, target); err != nil {
			_ = os.Remove(tmp)
			return fmt.Errorf("replace activity pulse: %w", err)
		}
	}
	return nil
}

// LoadActivities reads all non-corrupt activity pulse files in <dir>/activity.
func LoadActivities(dir string) map[string]ActivityPulse {
	out := map[string]ActivityPulse{}
	if dir == "" {
		return out
	}
	actDir := filepath.Join(dir, activityDirName)
	entries, err := os.ReadDir(actDir)
	if err != nil {
		return out
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".json") || strings.HasPrefix(name, ".") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(actDir, name)) //nolint:gosec // activity pulse inside coord state dir
		if err != nil {
			continue
		}
		var pulse ActivityPulse
		if err := json.Unmarshal(raw, &pulse); err != nil {
			continue
		}
		key := strings.TrimSuffix(name, ".json")
		out[key] = pulse
	}
	return out
}

// PruneOldActivities removes activity pulse files older than maxAge.
func PruneOldActivities(dir string, now time.Time, maxAge time.Duration) int {
	if dir == "" {
		return 0
	}
	actDir := filepath.Join(dir, activityDirName)
	entries, err := os.ReadDir(actDir)
	if err != nil {
		return 0
	}
	removed := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".json") || strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(actDir, name)
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) > maxAge {
			if err := os.Remove(path); err == nil {
				removed++
			}
		}
	}
	return removed
}

// LocalJobSnapshot reads active and queued local `le job` entries from the
// shared host job registry directory, keyed by AGENT and SESSION.
func LocalJobSnapshot(environ []string) (active, waiting map[string]string) {
	active = map[string]string{}
	waiting = map[string]string{}

	regDir := env.Get(job.RegistryDirKey)
	if regDir == "" {
		var err error
		regDir, err = job.HostRegistryDir(environ)
		if err != nil {
			return active, waiting
		}
	}
	entries, err := os.ReadDir(regDir)
	if err != nil {
		return active, waiting
	}
	for _, entry := range entries {
		name := entry.Name()
		isJob := strings.HasSuffix(name, ".job")
		isWait := strings.HasSuffix(name, ".wait")
		if !isJob && !isWait {
			continue
		}
		path := filepath.Join(regDir, name)
		raw, err := os.ReadFile(path) //nolint:gosec // local job registry file
		if err != nil {
			continue
		}
		if !registryEntryLive(path, raw) {
			continue
		}
		label := parseKVField(raw, "LABEL")
		agent := parseKVField(raw, "AGENT")
		session := parseKVField(raw, "SESSION")
		if isJob {
			if agent != "" {
				active["agent:"+agent] = label
			}
			if session != "" {
				active["session:"+session] = label
			}
		} else {
			if agent != "" {
				waiting["agent:"+agent] = label
			}
			if session != "" {
				waiting["session:"+session] = label
			}
		}
	}
	return active, waiting
}

func registryEntryLive(path string, body []byte) bool {
	if parseKVField(body, "FLOCK") == "1" {
		f, err := os.Open(path) //nolint:gosec // registry entry under job dir
		if err != nil {
			return false
		}
		defer func() { _ = f.Close() }()
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
			return false
		}
		return errors.Is(err, syscall.EWOULDBLOCK)
	}
	pid, err := strconv.Atoi(parseKVField(body, "PID"))
	if err != nil || pid <= 0 {
		return false
	}
	return pidAlive(pid)
}

func parseKVField(body []byte, name string) string {
	prefix := name + "="
	for line := range strings.SplitSeq(string(body), "\n") {
		if val, ok := strings.CutPrefix(line, prefix); ok {
			return strings.TrimRight(val, "\r")
		}
	}
	return ""
}

// EvaluateAgentHealth combines claim timestamps, remote host leases/queues,
// local `le job` leases/queues, hook activity pulses, and transcript mtimes
// into a single operational health verdict.
func EvaluateAgentHealth(
	claim *AgentClaim,
	st *State,
	pulses map[string]ActivityPulse,
	localActive map[string]string,
	localWaiting map[string]string,
	now time.Time,
	quietAfter time.Duration,
	stallAfter time.Duration,
) HealthStatus {
	if claim == nil {
		return HealthStatus{Health: HealthIdle, Signal: "unregistered"}
	}
	if !isClaimActive(claim.Status) {
		h := HealthIdle
		if claim.Status == statusDone {
			h = HealthDone
		}
		return HealthStatus{
			Health:         h,
			LastActivityAt: max(claim.UpdatedAt, claim.LastHeartbeatAt),
			Signal:         claim.Status,
		}
	}
	if claim.PID > 0 && !pidAlive(int(claim.PID)) {
		return HealthStatus{
			Health:         HealthDead,
			LastActivityAt: max(claim.UpdatedAt, claim.LastHeartbeatAt),
			Signal:         fmt.Sprintf("pid %d exited", claim.PID),
			NeedsAttention: true,
		}
	}

	nowSec := float64(now.UnixNano()) / float64(time.Second)

	// 1. Check active remote host leases.
	if st != nil {
		hostNames := sortedHostNames(st.Hosts)
		for _, hname := range hostNames {
			hs := st.Hosts[hname]
			if hs == nil {
				continue
			}
			for _, lease := range hs.Holders {
				if lease.Agent == claim.Agent && (lease.ExpiresAt == 0 || nowSec <= lease.ExpiresAt) {
					elapsed := time.Duration(max(0, int64(nowSec-lease.GrantedAt))) * time.Second
					return HealthStatus{
						Health:         HealthWorking,
						LastActivityAt: nowSec,
						IdleSeconds:    0,
						Signal:         fmt.Sprintf("on %s slot (%s)", hname, formatShortAge(elapsed)),
						HostSlot:       hname,
					}
				}
			}
		}
	}

	// 2. Check active local `le job` slots.
	if label := lookupLocalJob(localActive, claim); label != "" {
		return HealthStatus{
			Health:         HealthWorking,
			LastActivityAt: nowSec,
			IdleSeconds:    0,
			Signal:         "local job (" + label + ")",
			LocalSlot:      label,
		}
	}

	// 3. Check remote host queue or local `le job` queue.
	if st != nil {
		hostNames := sortedHostNames(st.Hosts)
		for _, hname := range hostNames {
			hs := st.Hosts[hname]
			if hs == nil {
				continue
			}
			for pos, w := range hs.Queue {
				if w.Agent == claim.Agent {
					return HealthStatus{
						Health:         HealthQueued,
						LastActivityAt: nowSec,
						IdleSeconds:    0,
						Signal:         fmt.Sprintf("queued #%d on %s", pos+1, hname),
					}
				}
			}
		}
	}
	if label := lookupLocalJob(localWaiting, claim); label != "" {
		return HealthStatus{
			Health:         HealthQueued,
			LastActivityAt: nowSec,
			IdleSeconds:    0,
			Signal:         "local job queue (" + label + ")",
		}
	}

	// 4. Compare claim/heartbeat, hook activity pulse, and transcript mtime.
	lastAt := claim.UpdatedAt
	source := "claim"
	if claim.LastHeartbeatAt > lastAt {
		lastAt = claim.LastHeartbeatAt
		source = "heartbeat"
	}
	lastNonPulseAt := lastAt

	pulse, hasPulse := matchingPulse(pulses, claim)
	if hasPulse && pulse.At >= lastAt {
		lastAt = pulse.At
		source = pulseDescription(pulse)
	}

	transcriptPath := claim.TranscriptPath
	if transcriptPath == "" && hasPulse {
		transcriptPath = pulse.TranscriptPath
	}
	if transcriptPath != "" {
		if info, err := os.Stat(transcriptPath); err == nil {
			modAt := float64(info.ModTime().UnixNano()) / float64(time.Second)
			if modAt > lastAt {
				lastAt = modAt
				lastNonPulseAt = modAt
				source = "transcript"
			}
		}
	}

	idle := time.Duration(0)
	if lastAt > 0 {
		idle = max(0, time.Duration((nowSec-lastAt)*float64(time.Second)))
	}
	idleSec := int64(idle / time.Second)

	if hasPulse && (pulse.Event == "Stop" || pulse.Event == "SessionEnd") && pulse.At >= lastNonPulseAt {
		return HealthStatus{
			Health:         HealthStopped,
			LastActivityAt: lastAt,
			IdleSeconds:    idleSec,
			Signal:         fmt.Sprintf("%s %s ago; no slot", pulse.Event, formatShortAge(idle)),
			NeedsAttention: true,
		}
	}

	if lastAt == 0 {
		return HealthStatus{
			Health:         HealthStalled,
			IdleSeconds:    0,
			Signal:         "no activity recorded",
			NeedsAttention: true,
		}
	}
	if idle < quietAfter {
		return HealthStatus{
			Health:         HealthWorking,
			LastActivityAt: lastAt,
			IdleSeconds:    idleSec,
			Signal:         fmt.Sprintf("%s ago (%s)", formatShortAge(idle), source),
		}
	}
	if idle < stallAfter {
		return HealthStatus{
			Health:         HealthQuiet,
			LastActivityAt: lastAt,
			IdleSeconds:    idleSec,
			Signal:         fmt.Sprintf("%s quiet (%s)", formatShortAge(idle), source),
		}
	}
	return HealthStatus{
		Health:         HealthStalled,
		LastActivityAt: lastAt,
		IdleSeconds:    idleSec,
		Signal:         fmt.Sprintf("%s silent (%s); no slot", formatShortAge(idle), source),
		NeedsAttention: true,
	}
}

func matchingPulse(pulses map[string]ActivityPulse, claim *AgentClaim) (ActivityPulse, bool) {
	if len(pulses) == 0 || claim == nil {
		return ActivityPulse{}, false
	}
	candidates := []string{}
	if claim.Agent != "" {
		candidates = append(candidates, "agent-"+sanitizePulseKey(claim.Agent))
	}
	if claim.SessionID != "" {
		candidates = append(candidates, "session-"+sanitizePulseKey(claim.SessionID))
	}
	if claim.Block != "" {
		candidates = append(candidates, "block-"+sanitizePulseKey(claim.Block))
	}
	var best ActivityPulse
	found := false
	for _, k := range candidates {
		p, ok := pulses[k]
		if !ok {
			continue
		}
		if p.Agent != "" && claim.Agent != "" && p.Agent != claim.Agent {
			continue
		}
		if !found || p.At > best.At {
			best = p
			found = true
		}
	}
	return best, found
}

func pulseDescription(p ActivityPulse) string {
	if p.Tool != "" {
		return p.Event + ":" + p.Tool
	}
	if p.Event != "" {
		return p.Event
	}
	return "hook"
}

func lookupLocalJob(m map[string]string, claim *AgentClaim) string {
	if len(m) == 0 || claim == nil {
		return ""
	}
	if claim.Agent != "" {
		if label, ok := m["agent:"+claim.Agent]; ok {
			return label
		}
	}
	if claim.SessionID != "" {
		if label, ok := m["session:"+claim.SessionID]; ok {
			return label
		}
	}
	return ""
}

func sortedHostNames(hosts map[string]*HostState) []string {
	names := make([]string, 0, len(hosts))
	for name := range hosts {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// BuildSpecRollups aggregates active agent health per spec stem.
func BuildSpecRollups(agents []AgentStatus) []SpecRollup {
	bySpec := map[string]*SpecRollup{}
	for i := range agents {
		a := &agents[i]
		if !isClaimActive(a.Status) {
			continue
		}
		stem := SpecStem(a.Spec)
		if stem == "" {
			continue
		}
		r, ok := bySpec[stem]
		if !ok {
			r = &SpecRollup{Spec: stem}
			bySpec[stem] = r
		}
		r.Agents = append(r.Agents, fmt.Sprintf("%s(%s)", a.Agent, a.Health))
		switch a.Health {
		case HealthWorking:
			r.Working++
		case HealthQueued:
			r.Queued++
		case HealthQuiet:
			r.Quiet++
		case HealthStalled, HealthStopped, HealthDead:
			r.Stalled++
		}
	}
	keys := make([]string, 0, len(bySpec))
	for k := range bySpec {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]SpecRollup, 0, len(keys))
	for _, k := range keys {
		r := bySpec[k]
		r.NoActiveWorker = r.Working == 0 && r.Queued == 0
		out = append(out, *r)
	}
	return out
}

// SpecStem normalizes a spec reference (stripping :subscope and directory prefix).
func SpecStem(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	base, _, _ := strings.Cut(s, ":")
	return filepath.Base(base)
}

func sanitizePulseKey(raw string) string {
	var b strings.Builder
	for i := range len(raw) {
		c := raw[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_', c == '.':
			b.WriteByte(c)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "._-")
	if len(out) > 80 {
		out = out[:80]
	}
	if out == "" {
		return "unknown"
	}
	return out
}

func formatShortAge(d time.Duration) string {
	if d < time.Minute {
		return strconv.Itoa(int(d/time.Second)) + "s"
	}
	if d < time.Hour {
		return strconv.Itoa(int(d/time.Minute)) + "m"
	}
	h := int(d / time.Hour)
	m := int((d % time.Hour) / time.Minute)
	if m == 0 {
		return strconv.Itoa(h) + "h"
	}
	return fmt.Sprintf("%dh%dm", h, m)
}
