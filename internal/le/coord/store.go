// Design: docs/architecture/core-design.md -- multi-agent coordination state and overlap checker

// Package coord provides the shared multi-agent coordination board (`le coord`)
// backed by a filelocked JSON state file under $XDG_STATE_HOME/ze/coord.
package coord

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/filelock"
)

const (
	// StateDirKey overrides the coordination state directory (ZE_COORD_STATE_DIR).
	StateDirKey = "ze.coord.state.dir"

	// DefaultHost is the default remote compile host initialized in new state.
	DefaultHost = "claude"
	// DefaultHostSlots is the default shared slot count for a host pool.
	DefaultHostSlots = 4
	// DefaultHighPriority is the default numeric priority for priority rules.
	DefaultHighPriority = 10

	stateVersion  = 2
	stateFileName = "state.json"
	stateLockName = "state.lock"
	lockWait      = 10 * time.Second

	typeString    = "string"
	harnessOther  = "other"
	statusActive  = "active"
	statusWaiting = "waiting"
	statusIdle    = "idle"
	statusDone    = "done"
)

var stateDirEntry = env.MustRegister(env.EnvEntry{
	Key:         StateDirKey,
	Type:        typeString,
	Default:     "",
	Description: "directory holding the multi-agent coordination board state",
	Private:     true,
})

// AgentClaim records one agent's active spec and file/directory claims.
type AgentClaim struct {
	Agent           string   `json:"agent"`
	Harness         string   `json:"harness"`
	Block           string   `json:"block,omitempty"`
	SessionID       string   `json:"session-id,omitempty"`
	TranscriptPath  string   `json:"transcript-path,omitempty"`
	PID             uint64   `json:"pid,omitempty"`
	Status          string   `json:"status"`
	Spec            string   `json:"spec,omitempty"`
	Paths           []string `json:"paths,omitempty"`
	Notes           string   `json:"notes,omitempty"`
	UpdatedAt       float64  `json:"updated-at"`
	LastHeartbeatAt float64  `json:"last-heartbeat-at,omitempty"`
}

// Lease records one active remote compile/test slot held by an agent.
type Lease struct {
	Agent        string  `json:"agent"`
	Block        string  `json:"block,omitempty"`
	Purpose      string  `json:"purpose,omitempty"`
	GrantedAt    float64 `json:"granted-at"`
	ExpiresAt    float64 `json:"expires-at"`
	TTLSeconds   int64   `json:"ttl-seconds"`
	Exclusive    bool    `json:"exclusive"`
	Priority     int     `json:"priority"`
	PriorityRule string  `json:"priority-rule,omitempty"`
	PriorityMode string  `json:"priority-mode,omitempty"`
}

// Waiter records one agent queued for a remote host slot.
type Waiter struct {
	Agent        string  `json:"agent"`
	Block        string  `json:"block,omitempty"`
	Purpose      string  `json:"purpose,omitempty"`
	RequestedAt  float64 `json:"requested-at"`
	TTLSeconds   int64   `json:"ttl-seconds"`
	Exclusive    bool    `json:"exclusive"`
	Priority     int     `json:"priority"`
	PriorityRule string  `json:"priority-rule,omitempty"`
	PriorityMode string  `json:"priority-mode,omitempty"`
}

// PriorityRule boosts queued requests matching keywords or agent names.
type PriorityRule struct {
	Name     string   `json:"name"`
	Keywords []string `json:"keywords,omitempty"`
	Agents   []string `json:"agents,omitempty"`
	Priority int      `json:"priority"`
}

// LeaseHistory records one completed, released, expired, or preempted lease.
type LeaseHistory struct {
	Agent        string  `json:"agent"`
	Block        string  `json:"block,omitempty"`
	Purpose      string  `json:"purpose,omitempty"`
	GrantedAt    float64 `json:"granted-at"`
	ReleasedAt   float64 `json:"released-at"`
	DurationS    float64 `json:"duration-seconds"`
	Exclusive    bool    `json:"exclusive"`
	Expired      bool    `json:"expired"`
	ExitCode     *int    `json:"exit-code,omitempty"`
	Notes        string  `json:"notes,omitempty"`
	Priority     int     `json:"priority"`
	PriorityRule string  `json:"priority-rule,omitempty"`
}

// HostState holds slot configuration, active leases, waiters, rules, and
// recent lease history for one named remote build host.
type HostState struct {
	MaxSlots      int            `json:"max-slots"`
	Holders       []Lease        `json:"holders"`
	Queue         []Waiter       `json:"queue"`
	PriorityRules []PriorityRule `json:"priority-rules"`
	History       []LeaseHistory `json:"history"`
}

// State is the persisted coordination board document.
type State struct {
	Version   int                    `json:"version"`
	UpdatedAt float64                `json:"updated-at"`
	Agents    map[string]*AgentClaim `json:"agents"`
	Hosts     map[string]*HostState  `json:"hosts"`
}

// Conflict describes an active spec or path overlap between two agents.
type Conflict struct {
	WithAgent    string      `json:"with-agent"`
	Status       string      `json:"status"`
	Health       string      `json:"health,omitempty"`
	Signal       string      `json:"signal,omitempty"`
	Spec         string      `json:"spec,omitempty"`
	SpecConflict bool        `json:"spec-conflict"`
	PathOverlaps [][2]string `json:"path-overlaps,omitempty"`
	Reason       string      `json:"reason"`
}

// PairConflict describes an overlap between two agents on the board.
type PairConflict struct {
	AgentA       string      `json:"agent-a"`
	AgentB       string      `json:"agent-b"`
	SpecConflict bool        `json:"spec-conflict"`
	PathOverlaps [][2]string `json:"path-overlaps,omitempty"`
}

// DefaultStateDir answers the coordination state directory for environ:
// $ZE_COORD_STATE_DIR, else $XDG_STATE_HOME/ze/coord, else
// $HOME/.local/state/ze/coord.
func DefaultStateDir(environ []string) (string, error) {
	if override := env.Get(stateDirEntry.Key); override != "" {
		return filepath.Abs(override)
	}
	if xdg := envLookup(environ, "XDG_STATE_HOME"); xdg != "" {
		return filepath.Join(xdg, "ze", "coord"), nil
	}
	home := envLookup(environ, "HOME")
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
	}
	return filepath.Join(home, ".local", "state", "ze", "coord"), nil
}

func envLookup(environ []string, key string) string {
	prefix := key + "="
	val := ""
	for _, item := range environ {
		if trimmed, ok := strings.CutPrefix(item, prefix); ok {
			val = trimmed
		}
	}
	return val
}

// NewDefaultHost initializes a HostState with default slots and rules.
func NewDefaultHost(name string) *HostState {
	hs := &HostState{
		MaxSlots:      DefaultHostSlots,
		Holders:       []Lease{},
		Queue:         []Waiter{},
		PriorityRules: []PriorityRule{},
		History:       []LeaseHistory{},
	}
	if name == DefaultHost {
		hs.PriorityRules = []PriorityRule{{
			Name:     "vpp",
			Keywords: []string{"vpp", "dpdk"},
			Priority: DefaultHighPriority,
		}}
	}
	return hs
}

func ensureStateDefaults(st *State) {
	if st.Version == 0 {
		st.Version = stateVersion
	}
	if st.Agents == nil {
		st.Agents = map[string]*AgentClaim{}
	}
	if st.Hosts == nil {
		st.Hosts = map[string]*HostState{}
	}
	if _, ok := st.Hosts[DefaultHost]; !ok {
		st.Hosts[DefaultHost] = NewDefaultHost(DefaultHost)
	}
	for name, hs := range st.Hosts {
		if hs == nil {
			st.Hosts[name] = NewDefaultHost(name)
			continue
		}
		if hs.MaxSlots < 1 {
			hs.MaxSlots = DefaultHostSlots
		}
		if hs.Holders == nil {
			hs.Holders = []Lease{}
		}
		if hs.Queue == nil {
			hs.Queue = []Waiter{}
		}
		if hs.PriorityRules == nil {
			hs.PriorityRules = []PriorityRule{}
		}
		if hs.History == nil {
			hs.History = []LeaseHistory{}
		}
	}
}

// EnsureHost returns an existing HostState or initializes a new one.
func EnsureHost(st *State, name string) *HostState {
	ensureStateDefaults(st)
	hs, ok := st.Hosts[name]
	if !ok || hs == nil {
		hs = NewDefaultHost(name)
		st.Hosts[name] = hs
	}
	return hs
}

// WithState acquires the coordination lock in dir, loads state.json (or
// initializes default state), invokes fn, and atomically writes state.json
// when fn returns changed=true and err=nil.
func WithState(dir string, fn func(*State) (changed bool, err error)) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create coord state directory %s: %w", dir, err)
	}
	lockPath := filepath.Join(dir, stateLockName)
	lock, err := filelock.Open(lockPath, time.Now().Add(lockWait), nil)
	if err != nil {
		return fmt.Errorf("lock coord state %s: %w", lockPath, err)
	}
	defer func() { _ = lock.Close() }()

	statePath := filepath.Join(dir, stateFileName)
	st := &State{Version: stateVersion}
	raw, err := os.ReadFile(statePath) //nolint:gosec // state file inside operator's coord state directory
	switch {
	case err == nil:
		if err := json.Unmarshal(raw, st); err != nil {
			return fmt.Errorf("parse coord state %s: %w", statePath, err)
		}
	case errors.Is(err, fs.ErrNotExist):
	default:
		return fmt.Errorf("read coord state %s: %w", statePath, err)
	}
	ensureStateDefaults(st)

	changed, err := fn(st)
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}
	st.UpdatedAt = roundSeconds(float64(time.Now().UnixNano()) / float64(time.Second))
	return writeStateAtomic(statePath, st)
}

func writeStateAtomic(path string, st *State) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("encode coord state: %w", err)
	}
	data = append(data, '\n')
	tmp := path + ".tmp." + strconv.Itoa(os.Getpid())
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write temp coord state: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace coord state: %w", err)
	}
	return nil
}

func roundSeconds(v float64) float64 {
	return float64(int64(v*1000)) / 1000.0
}

// NormalizePath normalizes a repo-relative path prefix for overlap checks.
func NormalizePath(path string) string {
	p := strings.TrimSpace(path)
	p = filepath.ToSlash(p)
	for strings.HasPrefix(p, "./") {
		p = p[2:]
	}
	return strings.TrimRight(p, "/")
}

// NormalizePaths normalizes and deduplicates a slice of paths.
func NormalizePaths(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, raw := range paths {
		for item := range strings.SplitSeq(raw, ",") {
			norm := NormalizePath(item)
			if norm != "" && !slices.Contains(out, norm) {
				out = append(out, norm)
			}
		}
	}
	return out
}

// PathsOverlap reports whether a and b name the same path or one is an ancestor.
func PathsOverlap(a, b string) bool {
	na := NormalizePath(a)
	nb := NormalizePath(b)
	if na == "" || nb == "" {
		return false
	}
	return na == nb || strings.HasPrefix(na, nb+"/") || strings.HasPrefix(nb, na+"/")
}

// SpecMatches reports whether two spec strings refer to the same spec.
func SpecMatches(a, b string) bool {
	sa := strings.TrimSpace(a)
	sb := strings.TrimSpace(b)
	if sa == "" || sb == "" {
		return false
	}
	if sa == sb {
		return true
	}
	ba := filepath.Base(sa)
	bb := filepath.Base(sb)
	return ba != "" && bb != "" && ba == bb
}

func isClaimActive(status string) bool {
	return status == statusActive || status == statusWaiting
}

// FindConflicts returns overlaps between (agent, spec, paths) and any other
// active or waiting agent on st.
func FindConflicts(st *State, agent, spec string, paths []string) []Conflict {
	if st == nil || len(st.Agents) == 0 {
		return nil
	}
	normPaths := NormalizePaths(paths)
	names := make([]string, 0, len(st.Agents))
	for name := range st.Agents {
		names = append(names, name)
	}
	slices.Sort(names)

	var conflicts []Conflict
	for _, otherName := range names {
		if agent != "" && otherName == agent {
			continue
		}
		entry := st.Agents[otherName]
		if entry == nil || !isClaimActive(entry.Status) {
			continue
		}
		specHit := SpecMatches(spec, entry.Spec)
		var overlaps [][2]string
		for _, p := range normPaths {
			for _, op := range entry.Paths {
				if PathsOverlap(p, op) {
					overlaps = append(overlaps, [2]string{p, NormalizePath(op)})
				}
			}
		}
		if !specHit && len(overlaps) == 0 {
			continue
		}
		var tb textbuf.Buffer
		if specHit {
			tb.Str("spec=").Str(entry.Spec)
		}
		if len(overlaps) > 0 {
			if tb.Len() > 0 {
				tb.Str("; ")
			}
			tb.Str("paths=[")
			limit := min(len(overlaps), 4)
			for i := range limit {
				if i > 0 {
					tb.Str(", ")
				}
				tb.Str(overlaps[i][0]).Str("<->").Str(overlaps[i][1])
			}
			tb.Byte(']')
		}
		conflicts = append(conflicts, Conflict{
			WithAgent:    otherName,
			Status:       entry.Status,
			Spec:         entry.Spec,
			SpecConflict: specHit,
			PathOverlaps: overlaps,
			Reason:       tb.String(),
		})
	}
	return conflicts
}

// AllConflicts returns all pairwise conflicts among active or waiting agents.
func AllConflicts(st *State) []PairConflict {
	if st == nil || len(st.Agents) < 2 {
		return nil
	}
	names := make([]string, 0, len(st.Agents))
	for name := range st.Agents {
		names = append(names, name)
	}
	slices.Sort(names)

	var found []PairConflict
	for i, nameA := range names {
		a := st.Agents[nameA]
		if a == nil || !isClaimActive(a.Status) {
			continue
		}
		for _, nameB := range names[i+1:] {
			b := st.Agents[nameB]
			if b == nil || !isClaimActive(b.Status) {
				continue
			}
			specHit := SpecMatches(a.Spec, b.Spec)
			var overlaps [][2]string
			for _, pa := range a.Paths {
				for _, pb := range b.Paths {
					if PathsOverlap(pa, pb) {
						overlaps = append(overlaps, [2]string{NormalizePath(pa), NormalizePath(pb)})
					}
				}
			}
			if specHit || len(overlaps) > 0 {
				found = append(found, PairConflict{
					AgentA:       nameA,
					AgentB:       nameB,
					SpecConflict: specHit,
					PathOverlaps: overlaps,
				})
			}
		}
	}
	return found
}
