// Design: docs/architecture/api/architecture.md -- REST config session delta merge and HTTP 409 conflict tests
// Related: server.go -- handleConfigCommit, writeSessionError

package rest

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const (
	restRouterIDPath   = "bgp router-id"
	restPeerDescPath   = "bgp peer peer1 description"
	restPeerMD5Path    = "bgp peer peer1 connection md5 password"
	restUserBcryptPath = "system authentication user alice password"
)

func restConflictSchema() *config.Schema {
	schema := config.NewSchema()

	md5Pass := config.Leaf(config.TypeString)
	md5Pass.Sensitive = true
	md5 := config.Container(config.Field("password", md5Pass))
	conn := config.Container(config.Field("md5", md5))

	peers := config.List(config.TypeString,
		config.Field("description", config.Leaf(config.TypeString)),
		config.Field("connection", conn),
	)
	peers.KeyName = "name"

	bgp := config.Container(
		config.Field("router-id", config.Leaf(config.TypeString)),
		config.Field("peer", peers),
	)
	schema.Define("bgp", bgp)

	bcryptPass := config.Leaf(config.TypeString)
	bcryptPass.Bcrypt = true
	users := config.List(config.TypeString, config.Field("password", bcryptPass))
	users.KeyName = "name"
	auth := config.Container(config.Field("user", users))
	sys := config.Container(config.Field("authentication", auth))
	schema.Define("system", sys)

	return schema
}

type restDeltaStore struct {
	mu        sync.Mutex
	schema    *config.Schema
	committed map[string]string
}

func newRESTDeltaStore(initial map[string]string) *restDeltaStore {
	return &restDeltaStore{
		schema:    restConflictSchema(),
		committed: maps.Clone(initial),
	}
}

func (s *restDeltaStore) snapshot() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.committed)
}

func (s *restDeltaStore) newEditor() *restDeltaEditor {
	base := s.snapshot()
	return &restDeltaEditor{
		store:   s,
		base:    base,
		working: maps.Clone(base),
		delta:   make(map[string]string),
	}
}

type restDeltaEditor struct {
	store   *restDeltaStore
	base    map[string]string
	working map[string]string
	delta   map[string]string
}

func (e *restDeltaEditor) EnableDeltaTracking() {}

func (e *restDeltaEditor) SetValue(path []string, key, value string) error {
	fullPath := strings.Join(append(slices.Clone(path), key), " ")
	e.working[fullPath] = value
	e.delta[fullPath] = value
	return nil
}

func (e *restDeltaEditor) DeleteByPath(fullPath []string) error {
	key := strings.Join(fullPath, " ")
	delete(e.working, key)
	e.delta[key] = ""
	return nil
}

func (e *restDeltaEditor) Diff() string {
	return serializeRESTMap(e.working)
}

func (e *restDeltaEditor) OriginalContent() string {
	return serializeRESTMap(e.base)
}

func (e *restDeltaEditor) WorkingContent() string {
	return serializeRESTMap(e.working)
}

func (e *restDeltaEditor) prepareCommit(validate func(previous, candidate string) error) (map[string]string, string, error) {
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
			words := strings.Fields(k)
			conflicts = append(conflicts, contract.Conflict{
				Path:          k,
				Type:          contract.ConflictStale,
				PreviousValue: config.DisplayValueAtPath(e.store.schema, words, baseVal),
				OtherValue:    config.DisplayValueAtPath(e.store.schema, words, curVal),
				MyValue:       config.DisplayValueAtPath(e.store.schema, words, e.delta[k]),
			})
		}
	}
	if len(conflicts) > 0 {
		return nil, "", &contract.ConflictError{Conflicts: conflicts}
	}

	merged := maps.Clone(latest)
	maps.Copy(merged, e.delta)
	latestContent := serializeRESTMap(latest)
	mergedContent := serializeRESTMap(merged)
	if validate != nil {
		if err := validate(latestContent, mergedContent); err != nil {
			return nil, "", err
		}
	}
	return merged, mergedContent, nil
}

func (e *restDeltaEditor) CommitDelta(_ sourceaccess.CommitOrigin, validate func(previous, candidate string) error) ([]string, error) {
	merged, _, err := e.prepareCommit(validate)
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

func (e *restDeltaEditor) VerifyDelta(_ sourceaccess.CommitOrigin, validate func(previous, candidate string) error) (previous, candidate string, err error) {
	_, candidate, err = e.prepareCommit(validate)
	if err != nil {
		return "", "", err
	}
	return serializeRESTMap(e.store.snapshot()), candidate, nil
}

func (e *restDeltaEditor) StageDeltaCandidate(
	_ time.Time,
	_ sourceaccess.CommitOrigin,
	validate func(previous, candidate string) error,
) (string, string, []string, error) {
	merged, mergedContent, err := e.prepareCommit(validate)
	if err != nil {
		return "", "", nil, err
	}
	e.store.mu.Lock()
	e.store.committed = maps.Clone(merged)
	e.store.mu.Unlock()
	return mergedContent, "v-rest", nil, nil
}

func (e *restDeltaEditor) ClearCandidate() error             { return nil }
func (e *restDeltaEditor) MarkCommittedContent(string) error { return nil }
func (e *restDeltaEditor) Discard() error {
	e.working = maps.Clone(e.base)
	e.delta = make(map[string]string)
	return nil
}

func serializeRESTMap(values map[string]string) string {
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

func newRESTDeltaServer(t *testing.T, store *restDeltaStore) (*RESTServer, *api.ConfigSessionManager) {
	t.Helper()
	engine := testEngine()
	openAPI, err := api.OpenAPISchema(listCommandsForTest(t, engine))
	require.NoError(t, err)
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		return store.newEditor(), nil
	})
	srv, err := NewRESTServer(RESTConfig{
		ListenAddrs:    []string{"127.0.0.1:0"},
		Authentication: testAuthentication(writerToken, nil, nil),
	}, engine, sessions, func() []byte { return openAPI })
	require.NoError(t, err)
	return logIn(srv), sessions
}

func openRESTSession(t *testing.T, srv *RESTServer) string {
	t.Helper()
	res := do(t, srv, http.MethodPost, "/api/v1/config/sessions", "")
	require.Equal(t, http.StatusCreated, res.Status)
	var created struct {
		SessionID string `json:"session-id"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Body), &created))
	require.NotEmpty(t, created.SessionID)
	return created.SessionID
}

// TestRESTConfigSessionCommitConflictAndMerge verifies REST config session
// delta auto-merge, HTTP 409 Conflict responses with kebab-case conflict
// items, secret redaction via DisplayValueAtPath, non-bypassability of force,
// and HTTP 400 mapping for merged-candidate validation failures.
//
// VALIDATES: AC-1, AC-2, AC-7, AC-8, AC-14 -- REST delta auto-merge, HTTP 409
// conflict response format, masked secret conflict values, force refusal, and
// HTTP 400 validation errors.
// PREVENTS: REST commits silently overwriting concurrent changes, leaking
// secret values in 409 JSON, allowing force to bypass conflicts, or mapping
// validation errors to 409.
func TestRESTConfigSessionCommitConflictAndMerge(t *testing.T) {
	t.Run("disjoint REST sessions auto-merge with HTTP 200", func(t *testing.T) {
		store := newRESTDeltaStore(map[string]string{
			restRouterIDPath: "10.0.0.1",
			restPeerDescPath: "old",
		})
		srv, _ := newRESTDeltaServer(t, store)

		idA := openRESTSession(t, srv)
		idB := openRESTSession(t, srv)

		setA := do(t, srv, http.MethodPut, "/api/v1/config/sessions/"+idA,
			`{"path":["bgp","router-id"],"value":"10.0.0.2"}`)
		require.Equal(t, http.StatusOK, setA.Status)
		setB := do(t, srv, http.MethodPut, "/api/v1/config/sessions/"+idB,
			`{"path":["bgp","peer","peer1","description"],"value":"transit"}`)
		require.Equal(t, http.StatusOK, setB.Status)

		commitA := do(t, srv, http.MethodPost, "/api/v1/config/sessions/"+idA+"/commit", "")
		require.Equal(t, http.StatusOK, commitA.Status)
		commitB := do(t, srv, http.MethodPost, "/api/v1/config/sessions/"+idB+"/commit", "")
		require.Equal(t, http.StatusOK, commitB.Status)

		got := store.snapshot()
		assert.Equal(t, "10.0.0.2", got[restRouterIDPath])
		assert.Equal(t, "transit", got[restPeerDescPath])
	})

	t.Run("overlapping REST commit returns HTTP 409 Conflict and ignores force", func(t *testing.T) {
		store := newRESTDeltaStore(map[string]string{
			restPeerDescPath: "old",
		})
		srv, _ := newRESTDeltaServer(t, store)

		idA := openRESTSession(t, srv)
		idB := openRESTSession(t, srv)

		require.Equal(t, http.StatusOK, do(t, srv, http.MethodPut, "/api/v1/config/sessions/"+idA,
			`{"path":["bgp","peer","peer1","description"],"value":"from-a"}`).Status)
		require.Equal(t, http.StatusOK, do(t, srv, http.MethodPut, "/api/v1/config/sessions/"+idB,
			`{"path":["bgp","peer","peer1","description"],"value":"from-b"}`).Status)
		require.Equal(t, http.StatusOK, do(t, srv, http.MethodPost, "/api/v1/config/sessions/"+idA+"/commit", "").Status)

		for _, body := range []string{"", `{"force":true}`} {
			res := do(t, srv, http.MethodPost, "/api/v1/config/sessions/"+idB+"/commit", body)
			require.Equal(t, http.StatusConflict, res.Status, "commit body %q must return 409", body)

			var payload struct {
				Status    string                   `json:"status"`
				Error     string                   `json:"error"`
				Conflicts []api.ConfigConflictItem `json:"conflicts"`
			}
			require.NoError(t, json.Unmarshal([]byte(res.Body), &payload))
			assert.Equal(t, api.StatusError, payload.Status)

			refusal, incomplete := opererr.FromRendered(payload.Error)
			require.NoError(t, incomplete, "REST 409 error must be a 3-part opererr: %q", payload.Error)
			assert.Contains(t, refusal.Problem(), restPeerDescPath)
			assert.Contains(t, refusal.Fix(), "DELETE /api/v1/config/sessions/")
			assert.Contains(t, refusal.Fix(), "GET /api/v1/config/running")
			assert.Contains(t, refusal.Fix(), "POST /api/v1/config/sessions")

			require.Len(t, payload.Conflicts, 1)
			assert.Equal(t, api.ConfigConflictItem{
				Path:           restPeerDescPath,
				Type:           "stale",
				PreviousValue:  "old",
				CommittedValue: "from-a",
				YourValue:      "from-b",
			}, payload.Conflicts[0])

			// Committed state stays A's value and session B stays open.
			assert.Equal(t, "from-a", store.snapshot()[restPeerDescPath])
			diffRes := do(t, srv, http.MethodGet, "/api/v1/config/sessions/"+idB+"/diff", "")
			require.Equal(t, http.StatusOK, diffRes.Status, "session B must remain open after 409")
		}

		// Caller can discard the open session cleanly after 409.
		discardRes := do(t, srv, http.MethodDelete, "/api/v1/config/sessions/"+idB, "")
		require.Equal(t, http.StatusOK, discardRes.Status)
	})

	t.Run("secret leaf conflict masks sensitive and bcrypt values", func(t *testing.T) {
		const (
			bcryptOld = "$2a$10$aaaaaaaaaaaaaaaaaaaaaaBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
			bcryptA   = "$2a$10$ccccccccccccccccccccccDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDD"
			bcryptB   = "$2a$10$eeeeeeeeeeeeeeeeeeeeeeFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF"
		)
		cases := []struct {
			name     string
			path     string
			pathJSON string
			oldVal   string
			valA     string
			valB     string
		}{
			{
				name:     "ze:sensitive md5 password",
				path:     restPeerMD5Path,
				pathJSON: `["bgp","peer","peer1","connection","md5","password"]`,
				oldVal:   "old-md5-secret",
				valA:     "commit-a-md5-secret",
				valB:     "commit-b-md5-secret",
			},
			{
				name:     "ze:bcrypt user password",
				path:     restUserBcryptPath,
				pathJSON: `["system","authentication","user","alice","password"]`,
				oldVal:   bcryptOld,
				valA:     bcryptA,
				valB:     bcryptB,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				store := newRESTDeltaStore(map[string]string{tc.path: tc.oldVal})
				srv, _ := newRESTDeltaServer(t, store)

				idA := openRESTSession(t, srv)
				idB := openRESTSession(t, srv)

				require.Equal(t, http.StatusOK, do(t, srv, http.MethodPut, "/api/v1/config/sessions/"+idA,
					`{"path":`+tc.pathJSON+`,"value":"`+tc.valA+`"}`).Status)
				require.Equal(t, http.StatusOK, do(t, srv, http.MethodPut, "/api/v1/config/sessions/"+idB,
					`{"path":`+tc.pathJSON+`,"value":"`+tc.valB+`"}`).Status)
				require.Equal(t, http.StatusOK, do(t, srv, http.MethodPost, "/api/v1/config/sessions/"+idA+"/commit", "").Status)

				res := do(t, srv, http.MethodPost, "/api/v1/config/sessions/"+idB+"/commit", "")
				require.Equal(t, http.StatusConflict, res.Status)

				assert.NotContains(t, res.Body, tc.oldVal, "previous secret must never appear in 409 response")
				assert.NotContains(t, res.Body, tc.valA, "committed secret must never appear in 409 response")
				assert.NotContains(t, res.Body, tc.valB, "requested secret must never appear in 409 response")

				var payload struct {
					Conflicts []api.ConfigConflictItem `json:"conflicts"`
				}
				require.NoError(t, json.Unmarshal([]byte(res.Body), &payload))
				require.Len(t, payload.Conflicts, 1)
				assert.Equal(t, config.SecretDataPlaceholder, payload.Conflicts[0].PreviousValue)
				assert.Equal(t, config.SecretDataPlaceholder, payload.Conflicts[0].CommittedValue)
				assert.Equal(t, config.SecretDataPlaceholder, payload.Conflicts[0].YourValue)
			})
		}
	})

	t.Run("validation failure on merged candidate returns HTTP 400 not 409", func(t *testing.T) {
		store := newRESTDeltaStore(map[string]string{
			restRouterIDPath: "10.0.0.1",
			restPeerDescPath: "old",
		})
		srv, sessions := newRESTDeltaServer(t, store)
		sessions.SetValidationHook(func(_, candidate string) error {
			if strings.Contains(candidate, "10.0.0.2") && strings.Contains(candidate, "invalid-merged") {
				return errors.New("merged config failed validation")
			}
			return nil
		})

		idA := openRESTSession(t, srv)
		idB := openRESTSession(t, srv)

		require.Equal(t, http.StatusOK, do(t, srv, http.MethodPut, "/api/v1/config/sessions/"+idA,
			`{"path":["bgp","router-id"],"value":"10.0.0.2"}`).Status)
		require.Equal(t, http.StatusOK, do(t, srv, http.MethodPost, "/api/v1/config/sessions/"+idA+"/commit", "").Status)

		require.Equal(t, http.StatusOK, do(t, srv, http.MethodPut, "/api/v1/config/sessions/"+idB,
			`{"path":["bgp","peer","peer1","description"],"value":"invalid-merged"}`).Status)
		res := do(t, srv, http.MethodPost, "/api/v1/config/sessions/"+idB+"/commit", "")
		require.Equal(t, http.StatusBadRequest, res.Status, "validation refusal must return 400, not 409")
		assert.Contains(t, res.Body, "commit validation")
		assert.Equal(t, "old", store.snapshot()[restPeerDescPath])
	})
}
