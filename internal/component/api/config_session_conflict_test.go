// Design: docs/architecture/api/architecture.md -- API config session delta merge and conflict tests
// Related: config_session.go -- ConfigSessionManager, ConfigConflictError, mapCommitDeltaError

package api

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const (
	testPeerDescPath  = "bgp peer peer1 description"
	testRouterIDPath  = "bgp router-id"
	testRESTAllowPath = "environment api-server rest allow-from"
	testRESTDenyPath  = "environment api-server rest deny-from"
)

type deltaChange struct {
	value   string
	deleted bool
}

type deltaTestStore struct {
	mu             sync.Mutex
	committed      map[string]string
	staged         map[string]string
	stagedPresent  bool
	stagedCleared  int
	inFlight       atomic.Int32
	maxInFlight    atomic.Int32
	lockoutBuilder func(committed, merged map[string]string) (map[string]any, map[string]any)
}

func newDeltaTestStore(initial map[string]string) *deltaTestStore {
	return &deltaTestStore{committed: maps.Clone(initial)}
}

func (s *deltaTestStore) snapshot() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.committed)
}

func (s *deltaTestStore) promoteStaged() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.stagedPresent {
		return errors.New("no staged candidate to promote")
	}
	s.committed = maps.Clone(s.staged)
	s.staged = nil
	s.stagedPresent = false
	return nil
}

func (s *deltaTestStore) isStaged() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stagedPresent
}

func (s *deltaTestStore) clearedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stagedCleared
}

func (s *deltaTestStore) newEditor() *deltaTestEditor {
	base := s.snapshot()
	return &deltaTestEditor{
		store:   s,
		base:    base,
		working: maps.Clone(base),
		delta:   make(map[string]deltaChange),
	}
}

type deltaTestEditor struct {
	store            *deltaTestStore
	base             map[string]string
	working          map[string]string
	delta            map[string]deltaChange
	deltaTracked     bool
	candidateCleared bool
	markedCommitted  bool
	committedContent string
	lastOrigin       sourceaccess.CommitOrigin
}

func (e *deltaTestEditor) EnableDeltaTracking() {
	e.deltaTracked = true
}

func (e *deltaTestEditor) SetValue(path []string, key, value string) error {
	fullPath := strings.Join(append(slices.Clone(path), key), " ")
	e.working[fullPath] = value
	e.delta[fullPath] = deltaChange{value: value}
	return nil
}

func (e *deltaTestEditor) DeleteByPath(fullPath []string) error {
	key := strings.Join(fullPath, " ")
	delete(e.working, key)
	e.delta[key] = deltaChange{deleted: true}
	return nil
}

func (e *deltaTestEditor) Diff() string {
	return serializeDeltaMap(e.working)
}

func (e *deltaTestEditor) OriginalContent() string {
	return serializeDeltaMap(e.base)
}

func (e *deltaTestEditor) WorkingContent() string {
	return serializeDeltaMap(e.working)
}

func (e *deltaTestEditor) prepareCommit(
	origin sourceaccess.CommitOrigin,
	validate func(previous, candidate string) error,
) (map[string]string, string, error) {
	e.lastOrigin = origin
	latest := e.store.snapshot()
	keys := make([]string, 0, len(e.delta))
	for k := range e.delta {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	var conflicts []contract.Conflict
	for _, k := range keys {
		change := e.delta[k]
		baseVal, baseHad := e.base[k]
		curVal, curHad := latest[k]
		if baseHad != curHad || baseVal != curVal {
			conflicts = append(conflicts, contract.Conflict{
				Path:          k,
				Type:          contract.ConflictStale,
				PreviousValue: baseVal,
				OtherValue:    curVal,
				MyValue:       change.value,
			})
		}
	}
	if len(conflicts) > 0 {
		return nil, "", &contract.ConflictError{Conflicts: conflicts}
	}

	merged := maps.Clone(latest)
	for _, k := range keys {
		change := e.delta[k]
		if change.deleted {
			delete(merged, k)
		} else {
			merged[k] = change.value
		}
	}

	latestContent := serializeDeltaMap(latest)
	mergedContent := serializeDeltaMap(merged)
	if validate != nil {
		if err := validate(latestContent, mergedContent); err != nil {
			return nil, "", err
		}
	}
	if e.store.lockoutBuilder != nil && !origin.LocalVerified && !origin.Confirmed {
		prevMap, mergedMap := e.store.lockoutBuilder(latest, merged)
		if err := sourceaccess.CheckCommitLockout(origin, prevMap, mergedMap); err != nil {
			return nil, "", err
		}
	}
	return merged, mergedContent, nil
}

func (e *deltaTestEditor) CommitDelta(
	origin sourceaccess.CommitOrigin,
	validate func(previous, candidate string) error,
) ([]string, error) {
	active := e.store.inFlight.Add(1)
	defer e.store.inFlight.Add(-1)
	for {
		prevMax := e.store.maxInFlight.Load()
		if active <= prevMax {
			break
		}
		if e.store.maxInFlight.CompareAndSwap(prevMax, active) {
			break
		}
	}

	merged, mergedContent, err := e.prepareCommit(origin, validate)
	if err != nil {
		return nil, err
	}
	e.store.mu.Lock()
	e.store.committed = maps.Clone(merged)
	e.store.mu.Unlock()
	e.base = maps.Clone(merged)
	e.working = maps.Clone(merged)
	e.delta = make(map[string]deltaChange)
	e.committedContent = mergedContent
	return nil, nil
}

func (e *deltaTestEditor) VerifyDelta(origin sourceaccess.CommitOrigin, validate func(previous, candidate string) error) (previous, candidate string, err error) {
	_, candidate, err = e.prepareCommit(origin, validate)
	if err != nil {
		return "", "", err
	}
	return serializeDeltaMap(e.store.snapshot()), candidate, nil
}

func (e *deltaTestEditor) StageDeltaCandidate(
	_ time.Time,
	origin sourceaccess.CommitOrigin,
	validate func(previous, candidate string) error,
) (string, string, []string, error) {
	merged, mergedContent, err := e.prepareCommit(origin, validate)
	if err != nil {
		return "", "", nil, err
	}
	e.store.mu.Lock()
	e.store.staged = maps.Clone(merged)
	e.store.stagedPresent = true
	e.store.mu.Unlock()
	return mergedContent, "v-merged", nil, nil
}

func (e *deltaTestEditor) ClearCandidate() error {
	e.candidateCleared = true
	e.store.mu.Lock()
	e.store.staged = nil
	e.store.stagedPresent = false
	e.store.stagedCleared++
	e.store.mu.Unlock()
	return nil
}

func (e *deltaTestEditor) MarkCommittedContent(content string) error {
	e.markedCommitted = true
	e.committedContent = content
	return nil
}

func (e *deltaTestEditor) Discard() error {
	e.working = maps.Clone(e.base)
	e.delta = make(map[string]deltaChange)
	return nil
}

func serializeDeltaMap(values map[string]string) string {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteString(" = ")
		b.WriteString(values[k])
		b.WriteByte('\n')
	}
	return b.String()
}

func restAccessLockoutMap(values map[string]string) map[string]any {
	rest := make(map[string]any)
	if allow := strings.TrimSpace(values[testRESTAllowPath]); allow != "" {
		rest["allow-from"] = []any{allow}
	}
	if deny := strings.TrimSpace(values[testRESTDenyPath]); deny != "" {
		rest["deny-from"] = []any{deny}
	}
	return map[string]any{
		"environment": map[string]any{
			"api-server": map[string]any{
				"rest": rest,
			},
		},
	}
}

// TestConfigSessionManagerDeltaMergeAndConflict verifies delta tracking,
// disjoint auto-merge, stale conflict refusal (ignoring Origin.Force),
// inside-the-lock validation and lockout checks, reload-hook precedence and
// candidate cleanup, shared-secret user commits, and concurrent storeless
// commit serialization.
//
// VALIDATES: AC-1, AC-2, AC-8, AC-9, AC-11, AC-13, AC-14 -- API session manager
// delta merge, stale conflict mapping, merged validation/lockout, cleanup, and
// race-free storeless serialization.
// PREVENTS: silent snapshot overwrites, stale validation/lockout checks outside
// commit serialization, dangling staged candidates after reload failures, or
// concurrent storeless commit races.
func TestConfigSessionManagerDeltaMergeAndConflict(t *testing.T) {
	t.Run("disjoint concurrent edits auto-merge storeless and staged", func(t *testing.T) {
		for _, staged := range []bool{false, true} {
			mode := "storeless"
			if staged {
				mode = "staged"
			}
			t.Run(mode, func(t *testing.T) {
				store := newDeltaTestStore(map[string]string{
					testRouterIDPath: "10.0.0.1",
					testPeerDescPath: "old",
				})
				var editors []*deltaTestEditor
				mgr := NewConfigSessionManager(func() (ConfigEditor, error) {
					ed := store.newEditor()
					editors = append(editors, ed)
					return ed, nil
				})
				if staged {
					mgr.SetCommitHook(store.promoteStaged)
					win := confirm.NewWindow(func([]byte) error { return nil }, nil)
					t.Cleanup(win.Stop)
					mgr.SetConfirmWindow(func() *confirm.Window { return win })
				}

				idA, err := mgr.Enter("alice")
				require.NoError(t, err)
				idB, err := mgr.Enter("bob")
				require.NoError(t, err)
				require.Len(t, editors, 2)
				assert.True(t, editors[0].deltaTracked, "Enter must call EnableDeltaTracking on editor A")
				assert.True(t, editors[1].deltaTracked, "Enter must call EnableDeltaTracking on editor B")

				require.NoError(t, mgr.Set(&ConfigSetRequest{
					Username: "alice", SessionID: idA,
					Path: []string{"bgp", "router-id"}, Value: "10.0.0.2",
				}))
				require.NoError(t, mgr.Set(&ConfigSetRequest{
					Username: "bob", SessionID: idB,
					Path: []string{"bgp", "peer", "peer1", "description"}, Value: "transit",
				}))

				require.NoError(t, mgr.Commit(&ConfigCommitRequest{Username: "alice", SessionID: idA}))
				require.NoError(t, mgr.Commit(&ConfigCommitRequest{Username: "bob", SessionID: idB}))

				got := store.snapshot()
				assert.Equal(t, "10.0.0.2", got[testRouterIDPath], "A's change must survive B's commit")
				assert.Equal(t, "transit", got[testPeerDescPath], "B's change must apply onto A's commit")
				if staged {
					assert.True(t, editors[1].markedCommitted)
					assert.Contains(t, editors[1].committedContent, "10.0.0.2")
					assert.Contains(t, editors[1].committedContent, "transit")
				}
			})
		}
	})

	t.Run("overlapping stale edit returns ConfigConflictError and ignores Origin.Force", func(t *testing.T) {
		for _, staged := range []bool{false, true} {
			mode := "storeless"
			if staged {
				mode = "staged"
			}
			t.Run(mode, func(t *testing.T) {
				store := newDeltaTestStore(map[string]string{
					testPeerDescPath: "old",
				})
				var editors []*deltaTestEditor
				mgr := NewConfigSessionManager(func() (ConfigEditor, error) {
					ed := store.newEditor()
					editors = append(editors, ed)
					return ed, nil
				})
				if staged {
					mgr.SetCommitHook(store.promoteStaged)
				}

				idA, err := mgr.Enter("alice")
				require.NoError(t, err)
				idB, err := mgr.Enter("bob")
				require.NoError(t, err)

				require.NoError(t, mgr.Set(&ConfigSetRequest{
					Username: "alice", SessionID: idA,
					Path: []string{"bgp", "peer", "peer1", "description"}, Value: "from-a",
				}))
				require.NoError(t, mgr.Set(&ConfigSetRequest{
					Username: "bob", SessionID: idB,
					Path: []string{"bgp", "peer", "peer1", "description"}, Value: "from-b",
				}))
				require.NoError(t, mgr.Commit(&ConfigCommitRequest{Username: "alice", SessionID: idA}))

				for _, force := range []bool{false, true} {
					origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceREST, "bob", "198.51.100.7:50000", false, false).
						WithForce(force)
					commitErr := mgr.Commit(&ConfigCommitRequest{
						Username: "bob", SessionID: idB, Origin: origin,
					})
					require.Error(t, commitErr, "force=%v must still refuse stale conflict", force)

					conflictErr, isConflict := errors.AsType[*ConfigConflictError](commitErr)
					require.True(t, isConflict, "expected *ConfigConflictError, got %T: %v", commitErr, commitErr)
					require.Len(t, conflictErr.Conflicts, 1)
					assert.Equal(t, testPeerDescPath, conflictErr.Conflicts[0].Path)
					assert.Equal(t, contract.ConflictStale, conflictErr.Conflicts[0].Type)
					assert.Equal(t, "old", conflictErr.Conflicts[0].PreviousValue)
					assert.Equal(t, "from-a", conflictErr.Conflicts[0].OtherValue)
					assert.Equal(t, "from-b", conflictErr.Conflicts[0].MyValue)

					items := conflictErr.Items()
					require.Len(t, items, 1)
					assert.Equal(t, ConfigConflictItem{
						Path:           testPeerDescPath,
						Type:           "stale",
						PreviousValue:  "old",
						CommittedValue: "from-a",
						YourValue:      "from-b",
					}, items[0])

					refusal, incomplete := opererr.FromRendered(conflictErr.Error())
					require.NoError(t, incomplete, "ConfigConflictError.Error() must be a 3-part opererr: %q", conflictErr.Error())
					assert.Contains(t, refusal.Problem(), testPeerDescPath)
					assert.NotEmpty(t, refusal.Why())
					assert.NotEmpty(t, refusal.Fix())
					assert.Equal(t, force, editors[1].lastOrigin.Force)

					// Session stays open and committed config stays A's value.
					assert.Equal(t, "from-a", store.snapshot()[testPeerDescPath])
					assert.False(t, store.isStaged())
					_, diffErr := mgr.Diff(&ConfigDiffRequest{Username: "bob", SessionID: idB})
					require.NoError(t, diffErr, "session must remain open after conflict refusal")
				}
			})
		}
	})

	t.Run("validation runs inside commit serialization against latest committed and merged candidate", func(t *testing.T) {
		store := newDeltaTestStore(map[string]string{
			testRouterIDPath: "10.0.0.1",
			testPeerDescPath: "old",
		})
		mgr := NewConfigSessionManager(func() (ConfigEditor, error) {
			return store.newEditor(), nil
		})
		mgr.SetCommitHook(store.promoteStaged)

		var seenPrevious, seenCandidate string
		mgr.SetValidationHook(func(previous, candidate string) error {
			seenPrevious = previous
			seenCandidate = candidate
			if strings.Contains(candidate, "10.0.0.2") && strings.Contains(candidate, "invalid-with-r2") {
				return errors.New("merged combination violates cross-field policy")
			}
			return nil
		})

		idA, err := mgr.Enter("alice")
		require.NoError(t, err)
		idB, err := mgr.Enter("bob")
		require.NoError(t, err)

		require.NoError(t, mgr.Set(&ConfigSetRequest{
			Username: "alice", SessionID: idA,
			Path: []string{"bgp", "router-id"}, Value: "10.0.0.2",
		}))
		require.NoError(t, mgr.Commit(&ConfigCommitRequest{Username: "alice", SessionID: idA}))

		require.NoError(t, mgr.Set(&ConfigSetRequest{
			Username: "bob", SessionID: idB,
			Path: []string{"bgp", "peer", "peer1", "description"}, Value: "invalid-with-r2",
		}))
		commitErr := mgr.Commit(&ConfigCommitRequest{Username: "bob", SessionID: idB})
		require.Error(t, commitErr)
		assert.Contains(t, commitErr.Error(), "commit validation:")
		assert.Contains(t, commitErr.Error(), "merged combination violates cross-field policy")
		_, isConflict := errors.AsType[*ConfigConflictError](commitErr)
		assert.False(t, isConflict, "validation refusal must not become ConfigConflictError")
		assert.Contains(t, seenPrevious, "10.0.0.2", "validator must see latest committed R2 as previous")
		assert.Contains(t, seenCandidate, "10.0.0.2", "validator must see A's change in merged candidate")
		assert.Contains(t, seenCandidate, "invalid-with-r2", "validator must see B's change in merged candidate")
		assert.False(t, store.isStaged(), "validation failure must stage nothing")
		assert.Equal(t, "old", store.snapshot()[testPeerDescPath])

		_, diffErr := mgr.Diff(&ConfigDiffRequest{Username: "bob", SessionID: idB})
		require.NoError(t, diffErr, "session must remain open after validation refusal")
	})

	t.Run("management lockout check runs inside commit serialization against merged candidate", func(t *testing.T) {
		// R1 allows 198.51.100.7 via a /32 host allow and denies 10.0.0.0/8.
		// A changes deny-from to 198.51.100.0/24 (R2 still admits 198.51.100.7 because /32 > /24).
		// B (from 198.51.100.7) widens allow-from to 198.51.100.0/24 (safe against R1 alone,
		// but merged with R2 creates an equal-length /24 tie that denies 198.51.100.7).
		store := newDeltaTestStore(map[string]string{
			testRESTAllowPath: "198.51.100.7/32",
			testRESTDenyPath:  "10.0.0.0/8",
		})
		store.lockoutBuilder = func(committed, merged map[string]string) (map[string]any, map[string]any) {
			return restAccessLockoutMap(committed), restAccessLockoutMap(merged)
		}
		mgr := NewConfigSessionManager(func() (ConfigEditor, error) {
			return store.newEditor(), nil
		})
		mgr.SetCommitHook(store.promoteStaged)

		idA, err := mgr.Enter("alice")
		require.NoError(t, err)
		idB, err := mgr.Enter("bob")
		require.NoError(t, err)

		require.NoError(t, mgr.Set(&ConfigSetRequest{
			Username: "alice", SessionID: idA,
			Path: []string{"environment", "api-server", "rest", "deny-from"}, Value: "198.51.100.0/24",
		}))
		require.NoError(t, mgr.Commit(&ConfigCommitRequest{
			Username:  "alice",
			SessionID: idA,
			Origin:    sourceaccess.LocalCommitOrigin(),
		}))

		require.NoError(t, mgr.Set(&ConfigSetRequest{
			Username: "bob", SessionID: idB,
			Path: []string{"environment", "api-server", "rest", "allow-from"}, Value: "198.51.100.0/24",
		}))
		bobOrigin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceREST, "bob", "198.51.100.7:50001", false, false).
			WithForce(true)
		commitErr := mgr.Commit(&ConfigCommitRequest{
			Username: "bob", SessionID: idB, Origin: bobOrigin,
		})
		require.Error(t, commitErr)
		_, isConflict := errors.AsType[*ConfigConflictError](commitErr)
		assert.False(t, isConflict, "lockout refusal must not become ConfigConflictError")
		assert.Contains(t, commitErr.Error(), "198.51.100.7")
		assert.Contains(t, commitErr.Error(), "commit confirmed")
		assert.False(t, store.isStaged(), "lockout refusal must happen before staging")
		assert.Equal(t, "198.51.100.7/32", store.snapshot()[testRESTAllowPath])

		_, diffErr := mgr.Diff(&ConfigDiffRequest{Username: "bob", SessionID: idB})
		require.NoError(t, diffErr, "session must remain open after lockout refusal")
	})

	t.Run("onCommitWithOrigin takes precedence over onCommit and reload failure clears candidate", func(t *testing.T) {
		t.Run("onCommitWithOrigin preferred and clears candidate on error", func(t *testing.T) {
			store := newDeltaTestStore(map[string]string{testRouterIDPath: "10.0.0.1"})
			var ed *deltaTestEditor
			mgr := NewConfigSessionManager(func() (ConfigEditor, error) {
				ed = store.newEditor()
				return ed, nil
			})
			plainCalled := false
			var gotOrigin sourceaccess.CommitOrigin
			mgr.SetCommitHook(func() error {
				plainCalled = true
				return nil
			})
			mgr.SetCommitOriginHook(func(origin sourceaccess.CommitOrigin) error {
				gotOrigin = origin
				return errors.New("origin reload rejected")
			})

			id, err := mgr.Enter("admin")
			require.NoError(t, err)
			require.NoError(t, mgr.Set(&ConfigSetRequest{
				Username: "admin", SessionID: id,
				Path: []string{"bgp", "router-id"}, Value: "10.0.0.2",
			}))

			wantOrigin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceGRPC, "admin", "198.51.100.9:40000", false, false)
			commitErr := mgr.Commit(&ConfigCommitRequest{Username: "admin", SessionID: id, Origin: wantOrigin})
			require.Error(t, commitErr)
			assert.Contains(t, commitErr.Error(), "commit runtime reload failed")
			assert.Contains(t, commitErr.Error(), "origin reload rejected")
			assert.False(t, plainCalled, "onCommit must not run when onCommitWithOrigin is set")
			assert.Equal(t, wantOrigin, gotOrigin)
			require.NotNil(t, ed)
			assert.True(t, ed.candidateCleared, "ClearCandidate must run on onCommitWithOrigin failure")
			assert.False(t, ed.markedCommitted, "MarkCommittedContent must not run on reload failure")
			assert.False(t, store.isStaged())
			assert.Equal(t, 1, store.clearedCount())

			_, diffErr := mgr.Diff(&ConfigDiffRequest{Username: "admin", SessionID: id})
			require.NoError(t, diffErr, "session must stay open after onCommitWithOrigin failure")
		})

		t.Run("onCommit fallback clears candidate on error", func(t *testing.T) {
			store := newDeltaTestStore(map[string]string{testRouterIDPath: "10.0.0.1"})
			var ed *deltaTestEditor
			mgr := NewConfigSessionManager(func() (ConfigEditor, error) {
				ed = store.newEditor()
				return ed, nil
			})
			mgr.SetCommitHook(func() error {
				return errors.New("plain reload rejected")
			})

			id, err := mgr.Enter("admin")
			require.NoError(t, err)
			require.NoError(t, mgr.Set(&ConfigSetRequest{
				Username: "admin", SessionID: id,
				Path: []string{"bgp", "router-id"}, Value: "10.0.0.2",
			}))

			commitErr := mgr.Commit(&ConfigCommitRequest{Username: "admin", SessionID: id})
			require.Error(t, commitErr)
			assert.Contains(t, commitErr.Error(), "commit runtime reload failed")
			assert.Contains(t, commitErr.Error(), "plain reload rejected")
			require.NotNil(t, ed)
			assert.True(t, ed.candidateCleared, "ClearCandidate must run on onCommit failure")
			assert.False(t, ed.markedCommitted, "MarkCommittedContent must not run on reload failure")
			assert.False(t, store.isStaged())
			assert.Equal(t, 1, store.clearedCount())

			_, diffErr := mgr.Diff(&ConfigDiffRequest{Username: "admin", SessionID: id})
			require.NoError(t, diffErr, "session must stay open after onCommit failure")
		})
	})

	t.Run("shared-secret user commits cleanly via delta tracking", func(t *testing.T) {
		store := newDeltaTestStore(map[string]string{testRouterIDPath: "10.0.0.1"})
		var ed *deltaTestEditor
		mgr := NewConfigSessionManager(func() (ConfigEditor, error) {
			ed = store.newEditor()
			return ed, nil
		})

		id, err := mgr.Enter(aaa.ReservedSharedAPIUsername)
		require.NoError(t, err)
		require.NotNil(t, ed)
		assert.True(t, ed.deltaTracked)

		require.NoError(t, mgr.Set(&ConfigSetRequest{
			Username:  aaa.ReservedSharedAPIUsername,
			SessionID: id,
			Path:      []string{"bgp", "router-id"},
			Value:     "10.0.0.9",
		}))
		require.NoError(t, mgr.Commit(&ConfigCommitRequest{
			Username:  aaa.ReservedSharedAPIUsername,
			SessionID: id,
		}))
		assert.Equal(t, "10.0.0.9", store.snapshot()[testRouterIDPath])
	})

	t.Run("concurrent storeless commits serialize cleanly under commitMu", func(t *testing.T) {
		const workers = 12
		store := newDeltaTestStore(map[string]string{testRouterIDPath: "10.0.0.1"})
		mgr := NewConfigSessionManager(func() (ConfigEditor, error) {
			return store.newEditor(), nil
		})

		sessionIDs := make([]string, workers)
		for i := range workers {
			id, err := mgr.Enter("admin")
			require.NoError(t, err)
			require.NoError(t, mgr.Set(&ConfigSetRequest{
				Username:  "admin",
				SessionID: id,
				Path:      []string{"bgp", "peer", fmt.Sprintf("peer-%d", i), "description"},
				Value:     fmt.Sprintf("desc-%d", i),
			}))
			sessionIDs[i] = id
		}

		start := make(chan struct{})
		errCh := make(chan error, workers)
		var wg sync.WaitGroup
		for i := range workers {
			wg.Add(1)
			go func(id string) {
				defer wg.Done()
				<-start
				errCh <- mgr.Commit(&ConfigCommitRequest{Username: "admin", SessionID: id})
			}(sessionIDs[i])
		}
		close(start)
		wg.Wait()
		close(errCh)

		for commitErr := range errCh {
			require.NoError(t, commitErr)
		}
		assert.Equal(t, int32(1), store.maxInFlight.Load(), "commitMu must serialize concurrent storeless commits")

		got := store.snapshot()
		assert.Equal(t, "10.0.0.1", got[testRouterIDPath])
		for i := range workers {
			key := fmt.Sprintf("bgp peer peer-%d description", i)
			assert.Equal(t, fmt.Sprintf("desc-%d", i), got[key], "disjoint update %d must survive concurrent commits", i)
		}
	})
}
