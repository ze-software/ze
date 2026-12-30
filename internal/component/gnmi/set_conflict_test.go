// Design: docs/architecture/api/architecture.md -- gNMI Set delta merge and Aborted conflict tests
// Related: set.go -- Server.Set

package gnmi

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gpb "github.com/openconfig/gnmi/proto/gnmi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/cli/contract"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const (
	gnmiRouterIDPath = "bgp router-id"
	gnmiPeerDescPath = "bgp peer peer1 description"
)

type gnmiDeltaStore struct {
	mu           sync.Mutex
	committed    map[string]string
	beforeCommit func()
	discarded    atomic.Int32
}

func newGNMIDeltaStore(initial map[string]string) *gnmiDeltaStore {
	return &gnmiDeltaStore{committed: maps.Clone(initial)}
}

func (s *gnmiDeltaStore) snapshot() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.committed)
}

func (s *gnmiDeltaStore) applyConcurrentCommit(path, value string) {
	s.mu.Lock()
	s.committed[path] = value
	s.mu.Unlock()
}

func (s *gnmiDeltaStore) newEditor() *gnmiDeltaEditor {
	base := s.snapshot()
	return &gnmiDeltaEditor{
		store:   s,
		base:    base,
		working: maps.Clone(base),
		delta:   make(map[string]string),
	}
}

type gnmiDeltaEditor struct {
	store      *gnmiDeltaStore
	base       map[string]string
	working    map[string]string
	delta      map[string]string
	lastOrigin sourceaccess.CommitOrigin
}

func (e *gnmiDeltaEditor) EnableDeltaTracking() {}

func (e *gnmiDeltaEditor) SetValue(path []string, key, value string) error {
	fullPath := strings.Join(append(slices.Clone(path), key), " ")
	e.working[fullPath] = value
	e.delta[fullPath] = value
	return nil
}

func (e *gnmiDeltaEditor) DeleteByPath(fullPath []string) error {
	key := strings.Join(fullPath, " ")
	delete(e.working, key)
	e.delta[key] = ""
	return nil
}

func (e *gnmiDeltaEditor) Diff() string {
	return serializeGNMIMap(e.working)
}

func (e *gnmiDeltaEditor) OriginalContent() string {
	return serializeGNMIMap(e.base)
}

func (e *gnmiDeltaEditor) WorkingContent() string {
	return serializeGNMIMap(e.working)
}

func (e *gnmiDeltaEditor) prepareCommit(
	origin sourceaccess.CommitOrigin,
	validate func(previous, candidate string) error,
) (map[string]string, string, error) {
	e.lastOrigin = origin
	if e.store.beforeCommit != nil {
		e.store.beforeCommit()
	}
	latest := e.store.snapshot()
	keys := make([]string, 0, len(e.delta))
	for k := range e.delta {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	var conflicts []contract.Conflict
	for _, k := range keys {
		baseVal, baseHad := e.base[k]
		curVal, curHad := latest[k]
		if baseHad != curHad || baseVal != curVal {
			conflicts = append(conflicts, contract.Conflict{
				Path:          k,
				Type:          contract.ConflictStale,
				PreviousValue: baseVal,
				OtherValue:    curVal,
				MyValue:       e.delta[k],
			})
		}
	}
	if len(conflicts) > 0 {
		return nil, "", &contract.ConflictError{Conflicts: conflicts}
	}

	merged := maps.Clone(latest)
	maps.Copy(merged, e.delta)
	latestContent := serializeGNMIMap(latest)
	mergedContent := serializeGNMIMap(merged)
	if validate != nil {
		if err := validate(latestContent, mergedContent); err != nil {
			return nil, "", err
		}
	}
	return merged, mergedContent, nil
}

func (e *gnmiDeltaEditor) CommitDelta(
	origin sourceaccess.CommitOrigin,
	validate func(previous, candidate string) error,
) ([]string, error) {
	merged, _, err := e.prepareCommit(origin, validate)
	if err != nil {
		return nil, err
	}
	e.store.mu.Lock()
	e.store.committed = maps.Clone(merged)
	e.store.mu.Unlock()
	e.base = maps.Clone(merged)
	e.working = maps.Clone(merged)
	e.delta = make(map[string]string)
	return nil, nil
}

func (e *gnmiDeltaEditor) VerifyDelta(origin sourceaccess.CommitOrigin, validate func(previous, candidate string) error) (previous, candidate string, err error) {
	_, candidate, err = e.prepareCommit(origin, validate)
	if err != nil {
		return "", "", err
	}
	return serializeGNMIMap(e.store.snapshot()), candidate, nil
}

func (e *gnmiDeltaEditor) StageDeltaCandidate(
	_ time.Time,
	origin sourceaccess.CommitOrigin,
	validate func(previous, candidate string) error,
) (string, string, []string, error) {
	merged, mergedContent, err := e.prepareCommit(origin, validate)
	if err != nil {
		return "", "", nil, err
	}
	e.store.mu.Lock()
	e.store.committed = maps.Clone(merged)
	e.store.mu.Unlock()
	return mergedContent, "v-gnmi", nil, nil
}

func (e *gnmiDeltaEditor) ClearCandidate() error             { return nil }
func (e *gnmiDeltaEditor) MarkCommittedContent(string) error { return nil }
func (e *gnmiDeltaEditor) Discard() error {
	e.store.discarded.Add(1)
	e.working = maps.Clone(e.base)
	e.delta = make(map[string]string)
	return nil
}

func serializeGNMIMap(values map[string]string) string {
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

func routerIDSetRequest(routerID string) *gpb.SetRequest {
	return &gpb.SetRequest{
		Update: []*gpb.Update{{
			Path: &gpb.Path{Elem: []*gpb.PathElem{
				{Name: "bgp"},
				{Name: "router-id"},
			}},
			Val: &gpb.TypedValue{Value: &gpb.TypedValue_StringVal{StringVal: routerID}},
		}},
	}
}

// TestGNMISetCommitConflictAndMerge verifies gNMI Set auto-merges disjoint
// concurrent commits, refuses overlapping commits with codes.Aborted and a
// 3-part operator error while discarding the ephemeral session, and refuses
// overlapping commits even when ze-commit-force metadata is true.
//
// VALIDATES: AC-1, AC-4, AC-14 -- gNMI Set delta auto-merge, codes.Aborted
// conflict refusal with session auto-discard, and ze-commit-force non-bypass.
// PREVENTS: gNMI Set silently overwriting concurrent commits, leaking open
// ephemeral sessions on conflict, or letting ze-commit-force bypass conflicts.
func TestGNMISetCommitConflictAndMerge(t *testing.T) {
	t.Run("disjoint concurrent change plus gNMI Set auto-merges", func(t *testing.T) {
		store := newGNMIDeltaStore(map[string]string{
			gnmiRouterIDPath: "10.0.0.1",
			gnmiPeerDescPath: "old",
		})
		store.beforeCommit = func() {
			store.applyConcurrentCommit(gnmiPeerDescPath, "from-other-session")
		}
		sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
			return store.newEditor(), nil
		})
		srv := NewServer(Config{AuthMode: zeconfig.GNMIAuthModeSecret, Secret: "test-secret"}, nil, sessions, nil, nil)

		_, err := srv.Set(testWriteCallerContext(t.Context()), routerIDSetRequest("10.0.0.2"))
		require.NoError(t, err)

		got := store.snapshot()
		assert.Equal(t, "10.0.0.2", got[gnmiRouterIDPath])
		assert.Equal(t, "from-other-session", got[gnmiPeerDescPath])
		assert.Equal(t, int32(0), store.discarded.Load(), "successful Set must not discard its session")
	})

	t.Run("overlapping concurrent change fails gNMI Set with Aborted and discards session", func(t *testing.T) {
		for _, force := range []bool{false, true} {
			name := "force-false"
			if force {
				name = "force-true"
			}
			t.Run(name, func(t *testing.T) {
				store := newGNMIDeltaStore(map[string]string{
					gnmiRouterIDPath: "10.0.0.1",
				})
				store.beforeCommit = func() {
					store.applyConcurrentCommit(gnmiRouterIDPath, "10.0.0.2")
				}
				var lastEditor *gnmiDeltaEditor
				sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
					lastEditor = store.newEditor()
					return lastEditor, nil
				})
				srv := NewServer(Config{AuthMode: zeconfig.GNMIAuthModeSecret, Secret: "test-secret"}, nil, sessions, nil, nil)

				ctx := testWriteCallerContext(t.Context())
				if force {
					ctx = metadata.NewIncomingContext(ctx, metadata.Pairs("ze-commit-force", "true"))
				}
				_, err := srv.Set(ctx, routerIDSetRequest("10.0.0.9"))
				require.Error(t, err, "force=%v must still refuse overlapping gNMI Set", force)
				assert.Equal(t, codes.Aborted, status.Code(err))

				msg := status.Convert(err).Message()
				refusal, incomplete := opererr.FromRendered(msg)
				require.NoError(t, incomplete, "gNMI conflict error must be a 3-part opererr: %q", msg)
				assert.Contains(t, refusal.Problem(), gnmiRouterIDPath)
				assert.Contains(t, refusal.Fix(), "gNMI Get")
				assert.Contains(t, refusal.Fix(), "Set")

				require.NotNil(t, lastEditor)
				assert.Equal(t, force, lastEditor.lastOrigin.Force)
				assert.Equal(t, "10.0.0.2", store.snapshot()[gnmiRouterIDPath], "prior commit must remain intact")
				assert.Equal(t, int32(1), store.discarded.Load(), "ephemeral gNMI session must be discarded on conflict")
			})
		}
	})
}
